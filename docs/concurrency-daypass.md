# 天卡并发限制（上线与运维说明）

本文对应系统设计 `docs/system_design.md`（天卡 + 并发限制）。它只覆盖**运维与配置**视角：
开关、依赖、套餐怎么建、口径清单、排障命令、已知限制。

---

## 1. 一句话模型

天卡（`subscription_plans.max_concurrency >= 1` 的套餐）卖的不是额度，而是**同时运行的推理数**：

```
用户当前并发上限 = Σ 该用户所有「有效期内」天卡套餐的 max_concurrency
一个占位 = 1 个在途 HTTP 推理请求  或  1 个运行中的生成任务
```

- 没有天卡（或所有天卡都已过期）→ 上限 0 → **不限并发**，行为与上线前完全一致，且不产生任何 Redis 访问。
- 同一个用户的 HTTP 请求与生成任务**共用一个池**：正在跑的 2 个视频任务会占满 `limit=2` 的额度，此时新的 chat 请求也会被拒。

---

## 2. 环境变量（全部有默认值，缺失不影响启动）

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `CONCURRENCY_GUARD_ENABLED` | `true` | 总开关。`false` 时完全不占位、不计数，是**回滚逃生开关**。 |
| `CONCURRENCY_HTTP_SLOT_TTL` | `1800` | 单个 HTTP 占位的兜底寿命（秒）。SSE 长连接上限，超时后额度自动归还。 |
| `CONCURRENCY_TASK_SLOT_TTL` | `7200` | 单个任务占位的兜底寿命（秒）。上游卡死、进程崩溃时额度最迟在此时归还。 |
| `CONCURRENCY_LIMIT_CACHE_TTL` | `15` | 用户并发上限的缓存秒数（Redis / 进程内）。写路径会主动失效，TTL 只是兜底。 |
| `CONCURRENCY_LIMIT_CACHE_CAP` | `10000` | 无 Redis 部署时进程内缓存容量。 |

> 调整 `CONCURRENCY_TASK_SLOT_TTL` 会同时改变「卡死任务多久归还额度」和 Redis key 的 TTL
> （key TTL = `max(HTTP_SLOT_TTL, TASK_SLOT_TTL) × 2`）。验证兜底能力时可以临时调到 `5`。

---

## 3. Redis 依赖与 fail-open

并发计数**只存在 Redis 里**（ZSET），数据库不存占位。

- `RedisEnabled=false` 或 `RDB == nil`（纯单机、未配 Redis）：
  **天卡并发限制完全不生效**，所有天卡用户都不限并发。这是设计决策（fail-open），不是 bug。
- Redis 连接异常 / 命令报错：当次请求**放行**，并且打一条告警日志，日志前缀固定便于抓取：

```
concurrency slot acquire failed (fail-open) user=<id> kind=http err=<...>
concurrency slot count failed (fail-open) ...
concurrency slot transfer failed (fail-open) ...
concurrency limit cache invalidate failed user=<id> err=<...>
```

监控建议：对 `fail-open` 与 `concurrency_limit_exceeded` 两条日志分别做告警与计数，
前者代表「额度实际没在生效」，后者代表「真的在拦人」。

---

## 4. 后台怎么建套餐

后台「订阅套餐」页（`/subscriptions`）新建/编辑套餐时，新增字段 **Concurrency Limit / 并发上限**：

| 字段 | 含义 |
| --- | --- |
| `max_concurrency = 0` | **不是**并发套餐。按「总额度 + 有效期」卖，行为与老套餐完全一致。 |
| `max_concurrency = N (N≥1)` | 天卡。有效期内最多 N 个并发请求/任务。`total_amount` 可填 0（不限量）。 |

两种典型配置：

**天卡（3 天，2 并发，不限量）**

```
Title 可选：天卡 · 2 并发 / 3 天
Quota (总额度) = 0            → 不限量
Duration = 3 day
Max Concurrency = 2
Max Purchase Per User = 0     → 不限购买次数（每买一次叠加 2 个并发）
```

**加购包（24 小时，+1 并发）**

```
Title 可选：加购 1 并发 · 24 小时
Quota (总额度) = 0
Duration = 24 hour            → 用 Duration 的 hour/自定义 86400 秒
Max Concurrency = 1
Max Purchase Per User = 1     → 最多同时持有 1 个（见下）
```

**购买上限口径**（重要）：

- `max_concurrency >= 1` 的套餐，`Max Purchase Per User` 按「**当前仍然有效**（`status=active` 且 `end_time > now`）的本套餐实例数」判定。
  过期的天卡不再占用名额，所以用户可以在上一张到期后再买。
- `max_concurrency = 0` 的普通套餐仍是**历史累计**语义（买过 1 次就永久算 1 次），与上线前一致。

**改档位的影响面**：并发上限是实时 join 套餐表算出来的（不在 `user_subscriptions` 存快照），
把某个套餐的 `max_concurrency` 从 2 改成 3，**所有已售出的该套餐用户立即变成 3**。
同样，改成 0 会让这批用户立刻回到「不限并发」。改完立即生效，无需重启。

---

## 5. 并发口径：算 / 不算

### 计入（占 1 个额度）

| 入口 | 说明 |
| --- | --- |
| `POST /v1/chat/completions`、`/v1/completions`、`/v1/messages`、`/v1/embeddings`、`/v1/audio/*`、`/v1/rerank`、`/v1/responses/compact` 等 `/v1` 下的 HTTP 推理路由 | 整组挂载；流式（SSE）在连接关闭时释放 |
| `GET /v1/realtime`（WebSocket） | 会话结束时释放 |
| `POST /v1/images/generations`、`/v1/images/edits`（含插件 endpoint 形式） | 协议链路上挂载 |
| `POST /v1/video/generations`、`POST /v1/videos/:video_id/remix` | 逐路由挂载 |
| `POST /v1/responses`（Responses create 协议入口）、`POST /v1/tasks/:key` | 任务提交入口 |
| 插件平台声明的 `submit` / `dynamic` 路由 | 按 `Route.Type` 挂载 |

任务提交做的是**占位转移**而不是二次占用：提交请求先占 1 个（`r:<requestId>`），任务落库后把它
转成任务占位（`t:<taskId>`），**总数不变**。所以 `limit=1` 的用户提交 1 个视频任务不会把自己顶掉。
任务进入终态（SUCCESS / FAILURE）时释放；上游卡死时最迟 `TASK_SLOT_TTL` 后由 score 兜底归还。

立即终态的任务（如 OpenAI Images 内联返回）不转移，也不占额度——请求结束即归还。

### 不计入（明确豁免）

| 入口 | 原因 |
| --- | --- |
| `GET /v1/responses`（Realtime WebSocket 会话） | 长连接会话，计费与额度模型不同，后续单独立项 |
| `GET /v1/tasks/:key`、`GET /v1/tasks/:key/artifacts`、`GET /v1/video/generations/:task_id`、`.../content` | 轮询/查询不是推理 |
| 插件 `query` 类型路由 | 同上 |
| `GET /v1/models`、`/v1beta/models` | 元数据 |
| `/v1/canvas/assets`、`/v1/studio/assets` | 上传到对象存储，不走上游推理 |
| `/pg`（Playground）、`/v1beta` 原生 Gemini relay | 本次未挂载 |
| `/mj/*/submit/*`（Midjourney 遗留链路） | 本次未挂载；若需要，给 submit 路由加一行 `middleware.ConcurrencyGuard()` 即可，任务转移逻辑天然生效 |

---

## 6. HTTP 契约

### 6.1 超限响应（429）

```json
{
  "error": {
    "message": "Concurrency limit reached: 2 of 2 slots are in use. Wait for a running task or request to finish. (request id: 20260101xxxx)",
    "type": "new_api_error",
    "code": "concurrency_limit_exceeded",
    "limit": 2,
    "in_use": 2,
    "expire_at": 1767225600
  }
}
```

- `code` 固定 `concurrency_limit_exceeded`，前端据此弹「并发额度已用满」弹窗（同一账号 60 秒内只弹一次）。
- `expire_at` = 该用户**最近一次额度变化**的时间（`MIN(end_time)`，Unix 秒），用于提示「额度什么时候降/失效」。

### 6.2 额度查询

`GET /api/subscription/self` 的 `data` 里新增：

```json
"concurrency": { "limit": 2, "in_use": 1, "expire_at": 1767225600, "enforced": true }
```

`enforced=false` 表示 Redis 不可用或开关已关（此时 `in_use` 恒为 0，前端不要显示占用）。

---

## 7. 排障

### 7.1 Key 结构

```
new-api:concurrency:v1:u:<userId>     ZSET  占位池：member = r:<requestId> | t:<taskId>，score = 到期时间(unix 秒)
new-api:concurrency_quota:v1:<userId> STR    并发上限缓存（15s），JSON {"limit":N,"expire_at":T}
```

### 7.2 常用命令

```bash
# 某用户当前占用几个
redis-cli ZCARD new-api:concurrency:v1:u:123

# 谁占着、什么时候到期（score 是 unix 秒）
redis-cli ZRANGE new-api:concurrency:v1:u:123 0 -1 WITHSCORES

# 单个占位是否还活着
redis-cli ZSCORE new-api:concurrency:v1:u:123 t:task_abc

# key 的整体寿命（应 >= max(HTTP_SLOT_TTL, TASK_SLOT_TTL)*2）
redis-cli TTL new-api:concurrency:v1:u:123

# 上限缓存（改套餐后应该 15s 内消失，或购买后立刻消失）
redis-cli GET new-api:concurrency_quota:v1:123

# 全量排查：哪些用户的池子还有占位
redis-cli --scan --pattern 'new-api:concurrency:v1:u:*'
```

### 7.3 常见现象对照

| 现象 | 判断 | 处置 |
| --- | --- | --- |
| 用户说「我明明没跑东西，还是 429」 | `ZRANGE ... WITHSCORES` 查看 score；若已过期，下一次 acquire 会自动清掉（`ZREMRANGEBYSCORE -inf now`）；若未过期说明确实有占位（可能是上游卡死的任务） | 等 `TASK_SLOT_TTL`，或 `ZREM` 指定 member 手工归还（可安全操作，释放是幂等的） |
| 用户买了天卡但还是不限并发 | `GET new-api:concurrency_quota:v1:<id>` 为空 → 查 `user_subscriptions`（`status='active' AND end_time>now`）与该套餐的 `max_concurrency` | 若套餐写错，改正后上限 15s 内自动生效；也可重启/等 TTL |
| 用户买了天卡但 429 立刻出现 | 该用户可能真的在跑满额度的任务 | `ZRANGE` 看 member 前缀：`r:` 是在途请求，`t:` 是任务 |
| 429 数量异常高，且日志有大量 `fail-open` | Redis 不稳定 | 先确认 Redis 健康；必要时 `CONCURRENCY_GUARD_ENABLED=false` 止血 |
| 无 Redis 部署想启用该功能 | 不生效 | 必须先接入 Redis |

### 7.4 手工归还额度（谨慎）

```bash
# 归还某个请求的占位（幂等，重复执行无副作用）
redis-cli ZREM new-api:concurrency:v1:u:123 r:20260101abcdef
# 或者直接删掉该用户整个池子（会同时放宽所有正在跑的占位）
redis-cli DEL new-api:concurrency:v1:u:123
```

### 7.5 MySQL / PostgreSQL 建表确认（上线后第一件事）

本次只在 SQLite 上实测过；MySQL/PG 走 `AutoMigrate` 自动加列，部署后请执行一次确认（期望 `int/integer`、`NOT NULL`、默认 `0`）：

```sql
-- MySQL
SHOW COLUMNS FROM subscription_plans LIKE 'max_concurrency';
SELECT COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT
  FROM information_schema.COLUMNS
 WHERE TABLE_NAME = 'subscription_plans' AND COLUMN_NAME = 'max_concurrency';

-- PostgreSQL
SELECT column_name, data_type, is_nullable, column_default
  FROM information_schema.columns
 WHERE table_name = 'subscription_plans' AND column_name = 'max_concurrency';
```

老数据全为 0（非并发套餐），若列出现但默认值不是 0，需要手工补：

```sql
-- MySQL
ALTER TABLE subscription_plans MODIFY max_concurrency INT NOT NULL DEFAULT 0;
-- PostgreSQL
ALTER TABLE subscription_plans ALTER COLUMN max_concurrency SET DEFAULT 0;
UPDATE subscription_plans SET max_concurrency = 0 WHERE max_concurrency IS NULL;
```

---

## 8. 回滚

1. 设置 `CONCURRENCY_GUARD_ENABLED=false` 并重启（或灰度重启）：不再占位、不再拦截，所有天卡用户恢复为不限并发。
2. 已存在的占位不会被主动清理，但**最迟在 `TASK_SLOT_TTL` 后由 score 过期**，key 本身最迟在
   `max(HTTP_SLOT_TTL, TASK_SLOT_TTL) × 2` 后过期，不会留垃圾。
3. 数据库层回滚不需要：`subscription_plans.max_concurrency` 默认 0，等于「非并发套餐」，
   老代码读不到该字段也不影响任何现有逻辑。

---

## 9. 已知限制

1. **无 Redis = 功能不生效**：见第 3 节，这是 fail-open 的直接后果。
2. **Realtime WebSocket（`GET /v1/responses`）不计并发**：长连接会话会「免费」占用上游资源。
3. **Midjourney 提交流程不计并发**：遗留链路未纳入口径清单。
4. **`/v1beta` 原生 Gemini relay、Playground 未挂载**：如需计入，给对应路由加 `middleware.ConcurrencyGuard()`。
5. **并发上限是实时 join 套餐表**：改档位会立刻影响已售出天卡（无快照）。运营改价/改档位前需知会。
6. **兜底依赖 score 过期**：进程 OOM 崩溃、上游永久卡死时，额度不会立刻归还，最长 `TASK_SLOT_TTL`。
7. **`in_use` 是池子的瞬时值**：跨节点共享，但不是一个强一致的快照；用于提示足够，不用于计费。
