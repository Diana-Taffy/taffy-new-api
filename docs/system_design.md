# 天卡（不限量 + 并发上限）系统设计

> 目标仓库：`new-api`（Go + Gin / React + TS + Tailwind + shadcn）
> 输入：已评审的增量 PRD（天卡 + 并发限制），含 7 条已拍板决策，本设计不推翻任何一条。

---

## Part A：系统设计

### 1. 实现方案与关键取舍

#### 1.1 技术难点

| 难点 | 说明 |
| --- | --- |
| **并发口径统一** | HTTP 在途推理请求与运行中生成任务共用同一个额度池，"1 个在途请求"和"1 个运行中任务"是同一枚硬币。计数必须是**跨进程、跨节点**的（多实例部署）。 |
| **提交请求 vs 任务占位不重复计数** | 提交任务的那一次 HTTP 请求先在中间件里占到 1 个额度，任务落到 DB 后又要占 1 个额度。若不处理，`limit=1` 的用户提交一次就会把自己顶掉（先 `-1` 后 `+1` 的窗口内或直接双计）。 |
| **异常路径不漏释放** | SSE 流式关闭、客户端断连、panic、上游卡死、进程 OOM。HTTP 侧靠 `defer`，任务侧靠 Redis 分数字段兜底。 |
| **存量零影响** | 无并发套餐的用户必须"不限并发"，且不能为此在热路径上增加一次 DB 查询。 |
| **购买上限语义分叉** | 并发类套餐的天卡/加购包要能"重复购买叠加"，按当前有效实例数判定；普通总额套餐保持历史累计语义。 |

#### 1.2 关键取舍（Decision Log）

**D1 — 计数载体：Redis ZSET，member=占位者，score=占位到期时间**

```
KEY   new-api:concurrency:v1:u:<userId>     type=ZSET
MEMBER  r:<requestId>   ← HTTP 在途请求（1 请求 1 member）
        t:<taskId>      ← 运行中生成任务
SCORE   deadline(unix 秒)  = now + slotTTL（该类占位的最大占用时长）
```

- 为什么不是 `INCR/DECR` 计数器：计数器无法处理"进程崩溃后 `-1` 丢失"，会永久泄漏额度；且 `common.RedisIncr` 不返回新值（`common/redis.go:242`），无法在 INCR 后判定是否超限。
- 为什么不是 Hash：ZSET 的 `ZREMRANGEBYSCORE key -inf now` 一条命令就能清掉所有过期占位 → **崩溃恢复与最大占用时长兜底是同一条语句**，无需额外清扫任务。
- 计数规模是个位数到几十（并发上限），ZSET 操作都在 Lua 里 O(log N)，成本可忽略。
- 不用 `SETNX` 单 key 方案：无法枚举/批量释放，无法实现"占位转移"。

**D2 — 原子性：单个 Lua 脚本完成"清过期 + 判定 + 占位"**

`common.RedisIncr` 不返回新值、`TTL` 与 `INCR` 分两次往返也不是原子的，所以不动它，直接在 `pkg/concurrency` 里用 `common.RDB.Eval`（与 `middleware/rate-limit.go:80` 同样的用法）。四个脚本：`acquire` / `release` / `transfer` / `count`，全部在 `pkg/concurrency/limit.go` 里以常量字符串形式内联（与该文件已有的 `redisFixedWindowScript` 风格一致）。

**D3 — 提交请求与任务占位：占位「转移」，不是「豁免」**

```
HTTP 中间件             : ZADD u  r:<requestId>  (score=now+HTTP_TTL)
task.InsertWithContext  : Lua transfer:
                            if ZSCORE(u, r:<requestId>) == nil → 返回 false（没占位，不新增）
                            else ZADD u t:<taskId>; ZREM u r:<requestId>   ← 总数不变
HTTP 中间件 defer       : ZREM u r:<requestId>  → 已是空操作（member 已被移走）
```

选"转移"而不是"提交请求豁免"的理由：
- 豁免需要在路由层识别"这条路由会创建任务"，而 `/v1/images/generations`、`/v1/videos`、`POST /v1/tasks/:key` 是插件动态注册的（`router/plugin-router.go:108` `productionPluginRouteHandlers`），无法在中间件里完整枚举，漏一个就双计。
- 转移天然幂等：`transfer` 的源不存在时**绝不新增 member**，所以无天卡用户、Redis 关闭、非任务路由全部自动退化为"只占 HTTP 那一个"。
- 立即终态（`immediate SUCCESS/FAILURE`，如 OpenAI Images inline）**不做转移**：任务已经结束，不占额度，HTTP 占位随响应写完释放。

**D4 — 释放点：只放两处闸口，不散落**

- `model.Task.UpdateWithStatus(fromStatus)` 是全部 CAS 式状态推进的唯一闸口（轮询成功、轮询失败、超时清扫 `sweepTimedOutTasks`、`failTaskFromPoll`、`recordPollFailure` 全走它）。CAS 成功且「新状态终态、旧状态非终态」时释放。
- `service/task_polling.go` 里 3 处 `model.TaskBulkUpdateByID(ids, {"status": ...})`（批量失败）没有 CAS 语义，无法在 model 层感知 userId/taskId，因此在调用点用已知的 `[]*model.Task` 显式释放。

`Release` 是 `ZREM`，**幂等**，多点调用不会重复扣减，因此无需精确去重。

**D5 — 并发上限的取值：实时 join `subscription_plans`，不做快照**

```
SELECT COALESCE(SUM(p.max_concurrency),0) AS limit, MIN(s.end_time) AS expire_at
FROM user_subscriptions s JOIN subscription_plans p ON p.id = s.plan_id
WHERE s.user_id=? AND s.status='active' AND s.end_time > ? AND p.max_concurrency > 0
```

- 不依赖 `ExpireDueSubscriptions` 定时任务（`model/subscription.go:1157`），`end_time > now` 实时判定，到期立即回到"不限并发"。
- 不加 `user_subscriptions.max_concurrency` 快照列：并发数是**销售档位属性**，运营定价写错时需要一次改全量生效；快照会让纠错变成不可能。代价是"改档位会影响已售天卡"，已在第 5 节「待明确」记录。
- 走已有索引 `idx_user_sub_active(user_id, status, end_time)`，无需新增索引。

**D6 — 上限值的缓存：`cachex.HybridCache`，15s，写路径主动失效**

- 每个 relay 请求都要知道 `limit`，直接查库不可接受。
- 复用仓库已有的 `pkg/cachex.HybridCache`（`model/subscription.go` 的套餐缓存同款）：Redis 开启时 `Get` 直连 Redis（无本地层），`DeleteMany` **跨节点立即失效**；Redis 关闭时退化为进程内 hot cache。
- 失效点：余额购卡（`PurchaseSubscriptionWithBalance`）、支付回调完成（`CompleteSubscriptionOrder`）、管理员绑定/作废/删除订阅、订阅到期扫描（`ExpireDueSubscriptions` 按 userId）、套餐 CRUD（`InvalidateSubscriptionPlanCache` 顺带 `Purge` 全量）。
- 15s TTL 的用途只是"兜底 + 兜住极端路径漏失效"，正常购买是同步失效的。

**D7 — fail-open（Redis 故障放行 + 告警）**

`common.RedisEnabled == false || common.RDB == nil` → **不占位、不放行也不拒绝**（返回 `Allowed=true, Limit=0`），只打一次 debug 日志。Redis 命令报错 → 记 `common.SysError` 告警并放行。**注意：无 Redis 部署下天卡并发限制完全不生效**，这是已拍板决策 5 的直接后果，必须写进上线说明。

**D8 — 不引入新依赖、不改现有订阅/余额语义**

全部能力用 `github.com/go-redis/redis/v8`（已在 go.mod）与仓库已有工具实现；购买流程仍走 `POST /api/subscription/balance/pay` → `PurchaseSubscriptionWithBalance`，只是把 `max_concurrency >= 1` 的套餐的 `MaxPurchasePerUser` 判定口径改为"当前有效实例数"。

#### 1.3 架构分层

```
router/*            ── 挂载点位（按路由组决定"算不算一次推理"）
middleware/concurrency.go ── HTTP 占位 + 429（唯一出/入口）
service/concurrency.go    ── 组合层：limit(model) + 占位(pkg)，fail-open 决策
model/subscription_concurrency.go ── limit 查询 + 缓存 + 失效（DB 层）
pkg/concurrency/limit.go  ── 纯 Redis 原语（不 import model，供 model/service/middleware 共用）
model/task.go (hook)      ── 任务终态释放
```

`pkg/concurrency` 是叶子包（只依赖 `common` + `logger`），因此 `model` 可以安全地 import 它（`model` 已 import `pkg/cachex`），避免 `model → service` 的循环依赖。

---

### 2. 文件清单

#### 新增

| 文件 | 职责 |
| --- | --- |
| `pkg/concurrency/limit.go` | Redis 原语：4 个 Lua 脚本、key 构造、env 配置读取、`Acquire/Release/Transfer/InUse/Enabled`、fail-open 日志 |
| `pkg/concurrency/limit_test.go` | 用 `miniredis`（已在 go.mod 测试依赖）覆盖 5 个场景 |
| `model/subscription_concurrency.go` | `UserConcurrencyQuota` 结构、`GetUserConcurrencyQuota`（join 查询 + HybridCache）、`InvalidateUserConcurrencyQuota`、`PurgeUserConcurrencyQuotaCache`、`CountActiveUserSubscriptionsByPlan` |
| `service/concurrency.go` | `AcquireConcurrencySlot` / `ReleaseConcurrencySlot` / `AttachTaskConcurrencySlot` / `ReleaseTaskConcurrencySlot` / `GetConcurrencyStatus` |
| `middleware/concurrency.go` | `ConcurrencyGuard()` 中间件 + `abortWithConcurrencyLimit()`（429 body 带 limit/in_use/expire_at） |
| `web/src/features/subscriptions/lib/concurrency.ts` | 429 载荷解析（`parseConcurrencyLimitError`）、`ConcurrencyLimitError`、轻量 zustand store、幂等展示判定 |
| `web/src/features/subscriptions/components/concurrency-limit-dialog.tsx` | 并发超限弹窗；`ConcurrencyNoticeDialog`（登录后/进创作台的信息弹窗）|
| `web/src/features/subscriptions/components/__tests__/concurrency-dialog.test.tsx` | 弹窗与解析单测 |
| `docs/concurrency-daypass.md` | 上线与运维说明（env 变量、Redis 依赖、逃生口径、监控日志） |

#### 修改

| 文件 | 改动 |
| --- | --- |
| `model/subscription.go` | `SubscriptionPlan` 增加 `MaxConcurrency`；`CreateUserSubscriptionFromPlanTx` 购买上限口径分叉；购买/回调/绑定/作废/删除/到期处调用 `InvalidateUserConcurrencyQuota`；`InvalidateSubscriptionPlanCache` 内 `PurgeUserConcurrencyQuotaCache` |
| `model/main.go` | SQLite 手工建表 `createSQL` 与增量列 `required` 列表补 `max_concurrency` |
| `model/task.go` | `UpdateWithStatus` 终态释放 hook |
| `service/task_polling.go` | 3 处 `TaskBulkUpdateByID` 成功后释放对应任务占位 |
| `service/task_billing.go` | 不需要改（仅确认终态路径不绕过 `UpdateWithStatus`） |
| `controller/relay.go` | `executeTaskSubmissionWith` 在 `task.InsertWithContext` 成功后（`durable=true` 附近）做占位转移；立即终态不转移 |
| `controller/subscription.go` | `GetSubscriptionSelf` 增加 `concurrency` 字段 |
| `router/relay-router.go` | `/v1` relay 组挂 `ConcurrencyGuard()`（`ModelRequestRateLimit()` 之后、`Distribute()` 之前） |
| `router/task-plugin-protocol-router.go` | `openai_responses.create` / `openai_image.generate|edit` / `openai_video.create` 链补 `ConcurrencyGuard()` |
| `router/plugin-router.go` | `productionPluginRouteHandlers`（`:108`）在 `middleware.TokenAuth()`（`:151`）之后插入 `ConcurrencyGuard()`，按 `binding.Route.Type` 决定插不插（`submit`/`dynamic` 计，`query` 不计） |
| `router/task-router.go` | `POST /v1/tasks/:key` 挂 `ConcurrencyGuard()` |
| `router/video-router.go` | `POST /v1/video/generations`、`POST /v1/videos/:video_id/remix` **逐路由**挂 `ConcurrencyGuard()`；`GET /v1/video/generations/:task_id` 不挂（**禁止挂到 group 上**，否则轮询会被计数） |
| `web/src/features/subscriptions/types.ts` | plan schema 加 `max_concurrency`；`SelfSubscriptionData` 加 `concurrency` |
| `web/src/features/subscriptions/api.ts` | self 响应透出 concurrency（类型） |
| `web/src/features/subscriptions/lib/plan-form.ts` | 后台表单 schema 加 `max_concurrency`（≥0 整数） |
| `web/src/features/subscriptions/components/subscriptions-mutate-drawer.tsx` | 后台套餐表单加「并发上限」输入 |
| `web/src/features/wallet/components/subscription-plans-card.tsx` | 套餐卡显示并发上限；并发类套餐的购买数改按"有效实例"统计 |
| `web/src/lib/server-error-message.ts` | `serverErrorMessageKeys` 加 `concurrency_limit_exceeded` |
| `web/src/components/layout/components/authenticated-layout.tsx` | 挂载 `ConcurrencyNoticeDialog`（登录后一次）+ `ConcurrencyLimitDialog`（超限） |
| `web/src/features/video-studio/index.tsx` | 挂载两个弹窗；首次进创作台一次提示 |
| `web/src/features/video-studio/api.ts` | `relayFailure` 识别 429 + `concurrency_limit_exceeded` → 触发弹窗 store |
| `web/src/i18n/locales/{en,zh,zh-TW,fr,ja,ru,vi}.json` | 新增 i18n 键（见第 7 节） |

> 仓库现有大量未提交改动：以上都是"局部插入"，不改动无关区域；`model/subscription.go` 会在两个任务里各改一处不同区域（字段声明 / 购买逻辑），避免同文件冲突请按任务顺序提交。

---

### 3. 数据结构与接口

#### 3.1 GORM / 迁移

```go
// model/subscription.go —— SubscriptionPlan 内新增（紧跟 MaxPurchasePerUser）
// Max concurrent inference slots this plan grants (0 = not a concurrency plan / unlimited)
MaxConcurrency int `json:"max_concurrency" gorm:"type:int;not null;default:0"`
```

迁移方式（零 DDL 脚本）：
- 非 SQLite：`model/main.go:401` 的 `DB.AutoMigrate(&SubscriptionPlan{})` 自动加列（`int NOT NULL DEFAULT 0`）。
- SQLite：`ensureSubscriptionPlanTableSQLite()`（`model/main.go:512`）的 `createSQL` 与 `required []sqliteColumnDef` 各加一行
  ``{Name:"max_concurrency", DDL:"`max_concurrency` integer NOT NULL DEFAULT 0"}``。
- 存量行默认 0 → 非并发套餐，行为不变。

`UserSubscription` **不加字段**（见 D5）。

#### 3.2 查询与缓存接口

```go
// model/subscription_concurrency.go
type UserConcurrencyQuota struct {
    Limit    int   `json:"limit"`     // Σ 有效并发套餐的 max_concurrency；0 = 不限
    ExpireAt int64 `json:"expire_at"` // 最近一次额度变化时间 = MIN(end_time)；0 = 无
}

const concurrencyQuotaCacheNamespace = "new-api:concurrency_quota:v1"

func GetUserConcurrencyQuota(userId int) (UserConcurrencyQuota, error) // 缓存 15s（CONCURRENCY_LIMIT_CACHE_TTL）
func InvalidateUserConcurrencyQuota(userId int)                       // 写路径调用，跨节点立即生效
func PurgeUserConcurrencyQuotaCache() error                           // 套餐 CRUD 时全量清
func CountActiveUserSubscriptionsByPlan(userId, planId int, now int64) (int64, error)
```

```go
// pkg/concurrency/limit.go
type SlotKind string
const (
    SlotKindHTTP SlotKind = "http"
    SlotKindTask SlotKind = "task"
)

type AcquireResult struct {
    Allowed bool
    InUse   int
}

func Enabled() bool
func MemberRequestSuffix(requestId string) string // "r:" + requestId
func MemberTaskSuffix(taskId string) string       // "t:" + taskId
func Acquire(userId, limit int, kind SlotKind, member string) (AcquireResult, error)
func Release(userId int, member string) error
func Transfer(userId int, fromMember, toMember string, kind SlotKind) (bool, error)
func InUse(userId int) (int, error)
```

Lua 语义（4 个脚本，全部幂等）：

```lua
-- acquire: KEYS[1]=key  ARGV: 1=limit 2=now 3=deadline 4=member 5=keyTTL
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[2])
if redis.call('ZSCORE', KEYS[1], ARGV[4]) then          -- 同一 member 重试：只续期，不增计
  redis.call('ZADD', KEYS[1], ARGV[3], ARGV[4]); redis.call('EXPIRE', KEYS[1], ARGV[5])
  return {1, redis.call('ZCARD', KEYS[1])}
end
local n = redis.call('ZCARD', KEYS[1])
if n >= tonumber(ARGV[1]) then redis.call('EXPIRE', KEYS[1], ARGV[5]); return {0, n} end
redis.call('ZADD', KEYS[1], ARGV[3], ARGV[4]); redis.call('EXPIRE', KEYS[1], ARGV[5])
return {1, n + 1}

-- release: KEYS[1]=key  ARGV: 1=member 2=keyTTL
return redis.call('ZREM', KEYS[1], ARGV[1])              -- 幂等

-- transfer: KEYS[1]=key  ARGV: 1=from 2=to 3=deadline 4=keyTTL
if not redis.call('ZSCORE', KEYS[1], ARGV[1]) then return -1 end   -- 源不存在 → 绝不新增
redis.call('ZADD', KEYS[1], ARGV[3], ARGV[2])
redis.call('ZREM', KEYS[1], ARGV[1])
redis.call('EXPIRE', KEYS[1], ARGV[4])
return redis.call('ZCARD', KEYS[1])

-- count: KEYS[1]=key  ARGV: 1=now
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
return redis.call('ZCARD', KEYS[1])
```

TTL 约定：`keyTTL = max(HTTP_SLOT_TTL, TASK_SLOT_TTL) * 2`（固定值，保证 key 生命周期恒大于任一 member 的 deadline；member 自身的过期由 score 清理，不靠 key TTL）。key 提前过期只会让计数偏低（fail-open 方向），是安全侧。

#### 3.3 组合层与中间件接口

```go
// service/concurrency.go
type ConcurrencyStatus struct {
    Limit    int   `json:"limit"`
    InUse    int   `json:"in_use"`
    ExpireAt int64 `json:"expire_at"`
    Enforced bool  `json:"enforced"` // Redis 可用 && 开关打开；false 时 in_use 恒为 0
}

func AcquireConcurrencySlot(c *gin.Context) (*ConcurrencySlot, *ConcurrencyLimitError)
func ReleaseConcurrencySlot(slot *ConcurrencySlot)                  // defer 调用，必须可重入
func AttachTaskConcurrencySlot(userId int, requestId, taskId string) // 任务落库后调用（转移）
func ReleaseTaskConcurrencySlot(task *model.Task)                    // 终态调用，幂等
func AttachTaskConcurrencySlots(tasks []*model.Task)                 // 批量失败路径
func GetConcurrencyStatus(userId int) ConcurrencyStatus

type ConcurrencyLimitError struct {
    Limit, InUse int
    ExpireAt     int64
}

// middleware/concurrency.go
func ConcurrencyGuard() gin.HandlerFunc
func abortWithConcurrencyLimit(c *gin.Context, e *service.ConcurrencyLimitError)
```

中间件骨架（异常安全的关键）：

```go
func ConcurrencyGuard() gin.HandlerFunc {
    return func(c *gin.Context) {
        slot, limitErr := service.AcquireConcurrencySlot(c)
        if limitErr != nil {                    // 只有"确定超限"才拒绝
            abortWithConcurrencyLimit(c, limitErr)
            return
        }
        if slot != nil {                        // slot == nil 表示未占位（无天卡/Redis 关）
            defer service.ReleaseConcurrencySlot(slot) // panic / 断连 / SSE 关闭都会执行
        }
        c.Next()
    }
}
```

- `defer` 注册在 `c.Next()` 之前：panic 沿栈展开时会执行；gin 的 `Recovery` 在外层兜底。
- 只要 `limit == 0`，`AcquireConcurrencySlot` 直接返回 `slot=nil`（**不碰 Redis**），存量用户零开销。

#### 3.4 HTTP 契约

**(a) 超限响应 `HTTP 429`（relay 形态，与 `middleware/utils.go:14` 一致并追加字段）**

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

- `code` 固定为 `concurrency_limit_exceeded`；`limit`/`in_use`/`expire_at` 放在 `error` 对象内（与前端 `server-error-message.ts` 的 `source.code` 读取路径一致，`getServerErrorSources` 会遍历 `error.response.data`）。
- 前端另需能拿到数值，解析函数从 `error.response.data.error`（回退 `error.response.data`）取 `limit/in_use/expire_at`。
- 不透传 upstream 地址（`new_api_error` 类型，不调用 `ToOpenAIError`）。

**(b) `GET /api/subscription/self` 追加字段**

```json
{
  "success": true,
  "data": {
    "billing_preference": "subscription_first",
    "subscriptions": [...],
    "all_subscriptions": [...],
    "concurrency": { "limit": 2, "in_use": 1, "expire_at": 1767225600, "enforced": true }
  }
}
```

**(c) 后台套餐 CRUD**：`max_concurrency` 随 `plan` 对象自然透传（`AdminUpsertSubscriptionPlanRequest.Plan` 是一个完整 `model.SubscriptionPlan`）。后端校验：`< 0` → 400 `"Concurrency limit cannot be negative"`；`AdminUpdateSubscriptionPlan` 的 `updateMap` 补 `"max_concurrency": req.Plan.MaxConcurrency`（必须用 map，`Updates(struct)` 会跳过 0 值）。

**(d) 错误码表**

| code | HTTP | 含义 | 前端处理 |
| --- | --- | --- | --- |
| `concurrency_limit_exceeded` | 429 | 并发额度用尽 | 弹「并发超限」弹窗 + 保留原文案 |
| —（仅日志） | — | `concurrency_slot_acquire_failed`：Redis 故障放行 | 无（运维告警） |

---

### 4. 关键调用时序

#### 4.1 HTTP 推理请求（含 SSE / 断连 / panic）

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant G as ConcurrencyGuard
    participant S as service.Concurrency
    participant M as model (limit cache)
    participant R as Redis ZSET
    participant H as controller.Relay

    C->>G: POST /v1/chat/completions (sk-...)
    G->>S: AcquireConcurrencySlot(c)
    S->>M: GetUserConcurrencyQuota(userId)
    M-->>S: {Limit:2, ExpireAt}
    alt Limit == 0（无天卡）
        S-->>G: slot = nil（不碰 Redis）
    else Limit > 0
        S->>R: EVAL acquire(key, limit, now, deadline, r:<reqId>)
        alt n >= limit
            R-->>S: {0, n}
            S-->>G: ConcurrencyLimitError{limit,in_use,expire_at}
            G-->>C: 429 {code:concurrency_limit_exceeded, limit, in_use, expire_at}
        else 占位成功
            R-->>S: {1, n+1}
            S-->>G: slot{r:<reqId>}
        end
    end
    G->>H: c.Next() → Relay / 上游 / SSE 写出
    Note over G,H: SSE 关闭 / 客户端断连 / panic 均回到 G 的 defer
    G->>S: defer ReleaseConcurrencySlot(slot)
    S->>R: EVAL release(key, r:<reqId>)  （ZREM，幂等）
```

#### 4.2 任务提交：占位「转移」（不重复计数）

```mermaid
sequenceDiagram
    autonumber
    participant G as ConcurrencyGuard
    participant T as controller.RelayTask
    participant P as relay.RelayTaskSubmit
    participant S as service.Concurrency
    participant R as Redis ZSET
    participant DB as 任务表

    G->>R: acquire → r:<reqId>（占 1 个额度）
    G->>T: c.Next()
    T->>P: RelayTaskSubmit（计价 / 预扣费 / 上游提交）
    T->>DB: task.InsertWithContext()
    alt 插入失败
        T-->>G: 返回错误（占位随 HTTP 响应结束释放）
    else 插入成功且立即终态
        T->>T: 不转移（任务已结束，不占额度）
    else 插入成功且非终态
        T->>S: AttachTaskConcurrencySlot(userId, requestId, taskId)
        S->>R: EVAL transfer(key, r:<reqId>, t:<taskId>, deadline_task)
        Note over R: 源存在 → ZADD t:… + ZREM r:… ⇒ 总数不变<br/>源不存在 → 返回 -1，绝不新增
        R-->>S: 新总数
    end
    T-->>C: 200/201 任务响应
    G->>R: defer release(r:<reqId>) → ZREM 返回 0（空操作）
```

#### 4.3 任务终态释放（轮询 / 超时 / 批量失败）

```mermaid
sequenceDiagram
    autonumber
    participant W as task_polling worker
    participant MT as model.Task
    participant S as service.Concurrency
    participant R as Redis ZSET

    W->>MT: task.UpdateWithStatus(fromStatus)   // CAS 唯一闸口
    MT->>MT: rowsAffected>0 && 新状态∈{SUCCESS,FAILURE} && 旧状态非终态
    MT->>S: concurrency.Release(userId, t:<taskId>)
    S->>R: EVAL release → ZREM（幂等）

    W->>MT: TaskBulkUpdateByID(ids, {"status":"FAILURE"})  // 无 CAS 的批量失败 3 处
    W->>S: AttachTaskConcurrencySlots(tasks)
    S->>R: EVAL release（逐个，幂等）

    Note over R: 兜底：任何一次 acquire/count 的<br/>ZREMRANGEBYSCORE -inf now 清掉过期占位<br/>（进程崩溃 / 上游卡死 → slotTTL 后自动归还）
```

#### 4.4 前端：登录/进创作台提示 + 超限弹窗

```mermaid
sequenceDiagram
    autonumber
    participant L as AuthenticatedLayout
    participant V as VideoStudio
    participant API as /api/subscription/self
    participant W as submitVideo
    participant D as ConcurrencyLimitDialog

    L->>API: GET self（每次页面加载都查，无天卡用户不看 localStorage）
    API-->>L: {concurrency:{limit,in_use,expire_at,enforced}}
    alt 登录提示且 limit == 0（无天卡 → 卖卡）
        L->>L: 显示 ConcurrencyNoticeDialog（带最便宜的并发套餐）；**不写 localStorage，刷新后继续弹**
    end
    Note over L: limit > 0 的账号不打断（已有天卡，登录不弹）
    V->>API: GET self（/create 由创作台接管提示；有天卡走 localStorage 只弹一次）
    Note over V: 无天卡 → 每次加载都弹；有天卡 → 每账号一次（video-studio:concurrency-notice:v1）
    Note over L,V: 同一次页面加载里只弹一个：模块级 noticeShownThisLoad 去重，且 /create 上 layout 主动让位
    W->>W: POST /v1/videos
    alt 429 concurrency_limit_exceeded
        W->>D: setStore({limit, in_use, expire_at})
        D-->>W: 弹窗：额度已满 + 去掉一个在跑的任务/等待
    end
```

---

## Part B：任务分解

### 6. 依赖包

**零新增。** 全部使用仓库现有依赖：

```
- github.com/go-redis/redis/v8（已有，common.RDB / Eval）
- github.com/gin-gonic/gin（已有）
- github.com/samber/hot + pkg/cachex（已有，limit 缓存）
- gorm.io/gorm + decimal（已有）
- github.com/alicebob/miniredis/v2（已有测试依赖，选装但推荐用于 pkg/concurrency 单测）
- 前端：react / zustand / zod / axios / i18next / vitest（全部已有）
```

### 7. 任务列表（按依赖顺序执行，共 5 个）

#### T01 — 契约与底座：Redis 原语 + 上限查询 + 字段与迁移
- **Source Files**：
  - `pkg/concurrency/limit.go`（新）
  - `model/subscription_concurrency.go`（新）
  - `model/subscription.go`（`SubscriptionPlan.MaxConcurrency`；`InvalidateSubscriptionPlanCache` 内 `PurgeUserConcurrencyQuotaCache`）
  - `model/main.go`（SQLite `createSQL` + `required` 补列）
- **依赖**：无
- **Priority**：P0
- **验收**：`GetUserConcurrencyQuota` 在 3 种 DB（sqlite/mysql/pg）都能跑；limit=0 时不做任何 Redis 操作；SQLite 老库升级后 `subscription_plans` 出现 `max_concurrency` 且默认 0。

#### T02 — 执行层与入口：中间件 + 路由挂载 + self 状态接口
- **Source Files**：
  - `service/concurrency.go`（新）
  - `middleware/concurrency.go`（新）
  - `router/relay-router.go`（`relayV1Router.Use(middleware.ConcurrencyGuard())`，位置在 `ModelRequestRateLimit()` 之后、`Distribute()` 之前）
  - `router/task-plugin-protocol-router.go` / `router/plugin-router.go` / `router/task-router.go` / `router/video-router.go`（按第 2 节表格挂载）
  - `controller/subscription.go`（`GetSubscriptionSelf` 追加 `concurrency`）
- **依赖**：T01
- **Priority**：P0
- **验收**：无天卡用户请求 `/v1/chat/completions` 行为完全不变（Redis 无任何 new-api:concurrency key）；天卡用户超限返回 429 且 body 带三字段；`/v1/models`、`/api/*`、任务轮询 `GET /v1/tasks/:key`、`GET /v1/video/generations/:task_id`、`openai_*retrieve/content` **不计数**；SSE 客户端中途断开后 `ZCARD` 归零。
- **挂载禁令**：只挂"真正发起推理"的那几条路由；**不要**把 `ConcurrencyGuard()` 挂到含轮询/查询路由的 `group` 上（`videoV1Router`、`taskReadRouter`、`canvasV1Router`、`studioV1Router`、`modelsRouter`、`/pg` 均不挂）。

#### T03 — 任务占位生命周期 + 购买上限口径修正
- **Source Files**：
  - `controller/relay.go`（`executeTaskSubmissionWith`：insert 成功后 `AttachTaskConcurrencySlot`；立即终态跳过）
  - `model/task.go`（`UpdateWithStatus` 终态释放 hook）
  - `service/task_polling.go`（3 处 `TaskBulkUpdateByID` 后批量释放）
  - `model/subscription.go`（`CreateUserSubscriptionFromPlanTx`：`max_concurrency > 0` 用 `CountActiveUserSubscriptionsByPlan`；余额购买 / 支付回调 / 管理员绑定 / 作废 / 删除 / `ExpireDueSubscriptions` 加 `InvalidateUserConcurrencyQuota`）
- **依赖**：T01、T02
- **Priority**：P0
- **验收**：`limit=1` 用户连续提交 2 个视频任务 → 第 1 个成功、第 2 个 429（提交请求不会把自己顶掉）；任务 SUCCESS/FAILURE 后额度立即归还；把 `CONCURRENCY_TASK_SLOT_TTL` 调成 5s 后，卡死任务的额度 5s 内自动归还；加购包可重复购买（有效实例计数），总额套餐仍按历史累计拦截。

#### T04 — 前端：套餐展示 / 后台字段 / 两处提示弹窗 / 429 超限弹窗
- **Source Files**：
  - `web/src/features/subscriptions/types.ts`、`api.ts`、`lib/plan-form.ts`
  - `web/src/features/subscriptions/lib/concurrency.ts`（新）、`components/concurrency-limit-dialog.tsx`（新）
  - `web/src/features/wallet/components/subscription-plans-card.tsx`、`web/src/features/subscriptions/components/subscriptions-mutate-drawer.tsx`
  - `web/src/components/layout/components/authenticated-layout.tsx`、`web/src/features/video-studio/index.tsx`、`web/src/features/video-studio/api.ts`
  - `web/src/lib/server-error-message.ts`、`web/src/i18n/locales/*.json`（7 个）
- **依赖**：T02（依赖 self 接口字段与 429 形状）
- **Priority**：P0
- **验收**：后台能创建「不限量 + 并发 2 / 3 天」与「并发 1 / 24h」两个套餐；钱包页套餐卡显示 `并发上限: 2`；点「立即订阅」走余额支付成功；**无天卡账号每次刷新页面都弹卖卡提示（不写 localStorage）**，已有天卡的账号登录不弹、进创作台提示每账号一次（`video-studio:concurrency-notice:v1`，按 userId 隔离）；同一次页面加载最多一个提示弹窗；超限提交视频 → 弹窗 + 关闭后可重试。`ConcurrencyLimitDialog` 只在 `AuthenticatedLayout` 挂一次（创作台不再重复挂载，否则同页会叠两份）。

#### T05 — 测试、回归与运维文档
- **Source Files**：
  - `pkg/concurrency/limit_test.go`（新，miniredis：占位/超限/释放/转移/过期兜底）
  - `service/concurrency_test.go`（新，fail-open / limit=0 短路）
  - `middleware/concurrency_test.go`（新，429 body 字段 + defer 释放）
  - `web/src/features/subscriptions/components/__tests__/concurrency-dialog.test.tsx`（新）
  - `docs/concurrency-daypass.md`（新，env / Redis 依赖 / 监控 / 回滚开关）
- **依赖**：T03、T04
- **Priority**：P1
- **验收**：`go test ./pkg/concurrency/... ./service/... ./middleware/...` 通过；`pnpm test` 相关用例通过；关掉 `CONCURRENCY_GUARD_ENABLED` 全部退化为不限并发。

### 8. 共享知识（跨文件约定）

**Redis key 规范**

```
new-api:concurrency:v1:u:<userId>              ZSET  占位池（member=r:/t:，score=deadline）
new-api:concurrency_quota:v1:<userId>          STR   limit 缓存（HybridCache，15s）
```

- key 一律带版本号 `v1`，将来改语义时换版本即天然隔离。
- 禁止在业务代码里手拼这些 key，统一走 `pkg/concurrency` 与 `model/subscription_concurrency.go` 的构造器。

**占位 member 规范**：`r:<X-Oneapi-Request-Id>`、`t:<taskId>`；`requestId` 来自 `c.GetString(common.RequestIdKey)`（`main.go:231` 全局 `middleware.RequestId()` 保证非空），为空时用 `uuid` 兜底并 `c.Set` 回上下文。

**环境变量**（`common.GetEnvOrDefault` / `common.GetEnvOrDefaultBool`，全部有默认值，缺失不影响启动）

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `CONCURRENCY_GUARD_ENABLED` | `true` | 总开关，false 时完全不占位（回滚逃生） |
| `CONCURRENCY_HTTP_SLOT_TTL` | `1800` | HTTP 占位兜底秒数（SSE 长连接上限） |
| `CONCURRENCY_TASK_SLOT_TTL` | `7200` | 任务占位兜底秒数（上游卡死时额度归还上限） |
| `CONCURRENCY_LIMIT_CACHE_TTL` | `15` | limit 缓存秒数 |

**i18n key（英文源文，7 个 locale 文件都要加）**

```
"Concurrency Limit"
"Concurrency limit (0 = not a concurrency plan)"
"Concurrent Requests"
"Your plan allows {n} concurrent requests"
"Concurrency allowance expires on {date}"
"Concurrency limit reached"
"Concurrency limit reached. {limit} of {limit} slots are in use. Wait for a running request or task to finish, or buy an add-on pack."
"Unlimited concurrency"
"Current usage: {inUse} / {limit}"
```

**前端 localStorage key**

```
concurrency-notice:v1:<userId>                已废弃：无天卡账号每次加载都弹，不再写这个 key
video-studio:concurrency-notice:v1:<userId>   有天卡时，创作台提示每账号一次
```

**前端类型（`web/src/features/subscriptions/types.ts`）**

```ts
export const selfConcurrencySchema = z.object({
  limit: z.number(),
  in_use: z.number(),
  expire_at: z.number(),
  enforced: z.boolean().optional().default(true),
})
export type SelfConcurrency = z.infer<typeof selfConcurrencySchema>
// SelfSubscriptionData 增加: concurrency?: SelfConcurrency
// subscriptionPlanSchema 增加: max_concurrency: z.number().optional().default(0)
```

**错误码**：`concurrency_limit_exceeded`（HTTP 429）。前端 `web/src/lib/server-error-message.ts` 的 `serverErrorMessageKeys` 必须用**小写原样 key**（该 map 是精确匹配 `source.code`，现有条目全大写，这里不要跟着大写）。

**时间约定**：`expire_at` / `end_time` 一律 Unix 秒（`common.GetTimestamp()`），前端 `new Date(x*1000)`。

**日志约定**（`common.SysError(common.LogText(...))`，便于 grep 告警）

```
concurrency slot acquire failed (fail-open) user=%d kind=%s err=%v
concurrency slot transfer skipped (source missing) user=%d request=%s task=%s
concurrency limit cache invalidate failed user=%d err=%v
```

### 9. 待明确事项

1. **并发额度是否快照**：本设计选"实时 join `subscription_plans`"（管理员改档位立即影响在售与已售天卡）。若运营希望"已售天卡按购买时的并发数冻结"，需要在 `user_subscriptions` 加 `max_concurrency` 列并在 `CreateUserSubscriptionFromPlanTx` 快照。**需产品拍板**（当前按"实时 join"实现）。
2. **Realtime WebSocket（`GET /v1/responses`）不计并发**：该路由在 `relay-router.go:78` 注册于 `ModelRequestRateLimit()` 之前，本次同样不挂 guard。长连接会话会因此"免费"。若要计，需要在 ws 会话生命周期内占位（关闭时释放），风险较高，建议后续单独立项。
3. **Midjourney 提交（`/mj/*/submit/*`）不计并发**：属于遗留链路，团队未在口径清单列出。若需要，把 `ConcurrencyGuard()` 加到 `registerMjRouterGroup` 的 submit 路由即可（1 行），任务转移逻辑已天然生效（走同一条 `InsertWithContext`）。
4. **加购包的展示位置**：当前加购包与天卡同构、同在"套餐网格"里按 `sort_order` 排列。若要单独分区（如"加购"tab），需要新增 plan 分类字段——本设计未做，靠标题/排序区分。
5. **`expire_at` 语义**：取 `MIN(end_time)`（下一次额度变化时间），用于提示"你的并发额度将在此时下降/失效"。若产品要"全部失效时间"，改 `MIN`→`MAX` 一行。
