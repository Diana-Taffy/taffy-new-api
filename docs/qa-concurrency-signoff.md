# 天卡并发限制（Day Pass + Concurrency Guard）QA 终验签字报告

- 报告人：Edward（QA 工程师 严过关）
- 日期：2026-11-29
- 仓库：`new-api`（Go + Gin 后端 / React + TS 前端 `web/`），工作区含 77 项未提交改动，本轮**未提交、未改动任何业务代码**，仅新增本报告与 `logs/qa/` 下的原始日志。

---

## 1. 结论

**PASS WITH KNOWN ISSUES**

一句话依据：三个高危点（guard 只逐路由挂 POST、transfer 源不存在返回 -1 且不 ZADD、`updateMap` 显式写 `max_concurrency`）在本轮代码走查中**全部仍然成立**，并发相关单测/前端用例全绿（后端 25 个并发相关用例函数全 PASS、前端并发用例 75/75 PASS），`go vet` / `tsgo` / 改动面 `oxlint` 零告警；剩余问题均为**已记录的覆盖范围风险**与**本机环境性失败**，未发现新的功能缺陷。

---

## 2. 环境与版本

| 项目 | 值 | 采集方式 |
| --- | --- | --- |
| Go | go1.26.10 windows/amd64 | `go version` |
| Node | v22.23.4 | `node -v` |
| Bun | 1.3.14 | `bun -v` |
| tsgo | 7.0.0-dev.20260707.2 | `web/node_modules/.bin/tsgo.exe --version` |
| vitest | 5.0.4 | `web/node_modules/vitest/package.json` |
| oxlint | 1.74.0（187 rules） | `oxlint.exe --version` |
| 数据库 | SQLite `one-api.db`（WAL 模式，`glebarez/sqlite`），非 MySQL/PG | `pragma table_info` 直读 |
| Redis | 本机 Redis 兼容服务 `127.0.0.1:6379`，`CONCURRENCY_GUARD_ENABLED=true` | 由主理人预置，本轮未重启 |
| 后端 | `127.0.0.1:3000`，`GET /api/status` 返回 200 + 正常 JSON | `curl -m 5` |
| 前端 | `127.0.0.1:5173`，HTTP 200 | `curl -o /dev/null -w %{http_code}` |
| 原始日志 | `logs/qa/{vet,gotest_*,tsgo,vitest*,oxlint*}.log` | 本轮真实执行落盘 |

> 说明：`logs/tmp/access_token.txt` 中的 JWT 在本轮已过期（`/api/subscription/self` 返回 `AUTH_TOKEN_EXPIRED` / 会话 Cookie 返回 `AUTH_TOKEN_INVALID`），因此 `/api/subscription/self` 的字段形状改由**后端 handler 代码 + 前端单测**双向核对（见 V-13），未伪造实机响应。压测类实机证据按分工由主理人提供，本轮**未重复消耗额度**。

---

## 3. 用例矩阵

| 编号 | 场景 | 执行方式 / 命令 | 期望 | 实际（本轮真实输出） | 结论 |
| --- | --- | --- | --- | --- | --- |
| V-01 | 静态检查 | `go vet ./pkg/concurrency/ ./model/ ./service/ ./router/ ./middleware/ ./controller/` | 无输出 | 无任何输出，`VET_EXIT=0` | PASS |
| V-02 | 后端核心包单测 | `go test ./pkg/concurrency/ ./model/ ./service/ ./router/ -count=1 -v` | 全 PASS | `ok pkg/concurrency 0.269s` / `ok model 10.626s` / `ok service 18.491s` / `ok router 13.443s`；`--- PASS` 共 684 条（含子测试），0 FAIL；5 条 SKIP（4 条 MySQL/PG 迁移用例 + `TestScheduledChannelDatabaseRowLock`，均为既有跳过项，与本次无关）（`CORE_EXIT=0`） | PASS |
| V-03 | guard 中间件用例（避开已知 TempDir 问题的过滤） | `go test ./middleware/ -run 'Concurrency' -count=1 -v` | 全 PASS | 6 个 `TestConcurrencyGuard*` + `TestRedisFixedWindowIsAtomicUnderConcurrency` 全 PASS，`ok middleware 0.548s`（`MW_EXIT=0`） | PASS |
| V-04 | 后台套餐写路径 + 订阅用例 | `go test ./controller/ -run 'Concurrency\|Subscription' -count=1` | 全 PASS | 6 个 PASS（含 `…PersistsZeroMaxConcurrency` / `…PersistsRaisedMaxConcurrency` / `…RejectsNegativeMaxConcurrency`），`ok controller 0.387s`（`CTRL_EXIT=0`） | PASS |
| V-05 | 已知环境性用例单跑核对 | `go test ./middleware/ -run 'TestAccessAndPanicLogsFollowLogRotation' -count=1 -v` | 与并发无关，记录真实行为 | 断言全部通过（`[Recovery]`、`rotation-panic-marker` 均命中），但 `FAIL`：`TempDir RemoveAll cleanup: unlinkat …\oneapi-2026….log: The process cannot access the file because it is being used by another process.`（`MW_ENV_EXIT=1`） | 环境性失败（不计缺陷） |
| V-06 | 前端类型检查 | `cd web && ./node_modules/.bin/tsgo.exe -b --force` | 0 error | 无任何诊断输出，`TSGO_EXIT=0` | PASS |
| V-07 | 前端全量单测 | `cd web && node node_modules/vitest/vitest.mjs run` | 全 PASS | `Test Files 18 failed \| 204 passed (222)`；`Tests 111 failed \| 2333 passed (2444)`；`Errors 27`；`Duration 1989.85s`；日志中 27 条 `Failed to start forks worker`（`VITEST_EXIT=1`） | 环境性失败（见 V-08/V-09 归因） |
| V-08 | 并发相关前端用例隔离跑 | `vitest run src/features/subscriptions/components/__tests__ src/features/video-studio/__tests__ src/lib/__tests__/server-error-notifications.test.ts` | 全 PASS | `Test Files 11 passed (11)`，`Tests 75 passed (75)`，15.51s（`VITEST_CONCURRENCY_EXIT=0`） | PASS |
| V-09 | V-07 中 18 个失败文件隔离复跑（归因） | `vitest run`（上述 18 个文件所在目录，展开为 27 个文件） | 全 PASS | `Test Files 27 passed (27)`，`Tests 448 passed (448)`，215.74s（`VITEST_REPRO_EXIT=0`） | PASS（证明 V-07 为全量并发跑的资源竞争，非代码缺陷） |
| V-10 | 改动面 lint | `oxlint`（video-studio、concurrency-limit-dialog、lib/concurrency、两处 \_\_tests\_\_、subscriptions/types、wallet/index、subscription-plans-card、subscription-purchase-dialog、plan-form 共 18 文件） | 0 error | `Found 0 warnings and 0 errors.`（`OXLINT_SCOPE_EXIT=0`） | PASS |
| V-11 | 整个 `features/subscriptions` 目录 lint | `bunx oxlint src/features/subscriptions src/features/video-studio/index.tsx` | — | 2 个 `typescript(no-import-type-side-effects)` 错误：`subscriptions/constants.ts:19`、`components/subscriptions-provider.tsx:27`；两个文件 `git status` 均为**未修改**（`OXLINT_EXIT=1`） | 预存在技术债（非本次引入） |
| V-12 | 老库升级后的列定义 | `python -c` 直读 `one-api.db`：`pragma table_info(subscription_plans)` | 存在 `max_concurrency INTEGER NOT NULL DEFAULT 0` | 第 23 列：`(23, 'max_concurrency', 'INTEGER', 1, '0', 0)`（notnull=1, default='0'）；现有套餐 `id=1 'QA天卡 2并发 3天' max_concurrency=2`、`id=2 'QA加购 1并发 24h' max_concurrency=1` | PASS |
| V-13 | `/api/subscription/self` 的 `concurrency` 字段 ↔ 前端 `readSelfConcurrency` | 只读代码 + 前端单测 | 字段名/语义一致 | 后端 `controller/subscription.go` 输出 `"concurrency": service.GetConcurrencyStatus(userId)`，结构体 JSON tag 为 `limit` / `in_use` / `expire_at` / `enforced`；前端 `types.ts::SelfConcurrency` 与 `lib/concurrency.ts::readSelfConcurrency` 读取同名四字段（`enforced === true` 判定），单测覆盖（V-08 内 `concurrency-dialog.test.tsx` 8 用例） | PASS |
| V-14 | 429 契约 ↔ 前端 `parseConcurrencyLimitPayload` / `isConcurrencyLimitError` | 只读代码 + 单测 | code/limit/in_use/expire_at 可解析 | 后端 `abortWithConcurrencyLimit` 返回 HTTP 429，body 为 `{error:{message,type:"new_api_error",code:"concurrency_limit_exceeded",limit,in_use,expire_at}}` 并 `c.Abort()`；前端 `collectCandidateRecords` 会下钻 `response`→`data`→`error`，命中 `code === 'concurrency_limit_exceeded'` 且读出 `limit/in_use/expire_at`；`middleware` 用例 `TestConcurrencyGuardRejectsOverLimitWithStructuredBody` 逐字段断言 429：`status=429`、`error.code="concurrency_limit_exceeded"`、`error.type="new_api_error"`、`limit=1`、`in_use=1`、`expire_at=<套餐到期>`、`message` 非空，且被拒请求不得泄漏槽位（`ZMembers` 仍只有 `r:held`）——本轮 PASS；前端 `handle-server-error.ts:47` 与 `video-studio/api.ts:143` 两处入口均接线 | PASS |
| V-15 | 高危点①：guard 只逐路由挂 POST | 只读 `router/*.go` + `router/concurrency_guard_router_test.go` | 轮询/查询不计槽 | `router/video-router.go`：`POST /v1/video/generations`（L21）与 `POST /v1/videos/:video_id/remix`（L34）各自挂 `middleware.ConcurrencyGuard()`；`GET /v1/video/generations/:task_id`（L33）**未挂**。`router/task-router.go`：`POST /v1/tasks/:key` 挂，`GET /v1/tasks/:key`、`GET /:key/artifacts` 未挂。`TestVideoRouterMountsConcurrencyGuardOnlyOnSubmitRoutes` 在本轮 V-02 中 PASS（limit=1 且池已占 1 时，轮询不 429 且 `InUse` 仍为 1，提交与 remix 均 429 且 body 含 `concurrency_limit_exceeded`） | 成立 |
| V-16 | 高危点②：transfer 源不存在返回 -1 且不 ZADD | 只读 `pkg/concurrency/limit.go` + `service/concurrency_test.go` | 源缺失不新增 member | `transferScript`：`ZREMRANGEBYSCORE` → `if not ZSCORE(source) then return -1 end` → 之后才 `ZADD(to)` / `ZREM(from)`；`Transfer` 返回 `count >= 0`；`AttachTaskConcurrencySlot` 在 `!transferred` 时只打 debug 日志。`TestAttachTaskConcurrencySlotNeverInserts` / `…TransfersWithoutDoubling` 本轮 PASS | 成立 |
| V-17 | 高危点③：`updateMap` 显式写 `max_concurrency` | 只读 `controller/subscription.go` L291-L328 | 0 值能落库 | `updateMap` 明文包含 `"max_concurrency": req.Plan.MaxConcurrency`（L310），随后 `tx.Model(&model.SubscriptionPlan{}).Where("id = ?", id).Updates(updateMap)`；配合 L263 拒绝负数。3 个 admin 用例本轮 PASS | 成立 |
| V-18 | guard 覆盖面清点（只读路由树） | 只读 `router/relay-router.go`、`plugin-router.go`、`task-plugin-protocol-router.go` | 确认哪些入口不计并发 | **不计并发**：`GET /v1/models`（独立 group，L21）、`GET /v1beta/models`、`POST /v1beta/models/*path`（独立 `relayGeminiRouter`）、`POST /pg/chat/completions`（独立 `playgroundRouter`）、`POST /v1/canvas/assets` 与 `POST /v1/studio/assets`（`canvasV1Router`/`studioV1Router`，在 L98 之前独立建组）、`GET /v1/responses`（WS，L78 注册于 L98 挂载之前）、`/mj/submit/*`（`registerMjRouterGroup`）、`/v1/tasks` 的 GET 读取面。**计并发**：`/v1` 组（L98，含 chat/completions、messages、embeddings、audio、images、rerank、`POST /v1/responses` 等）、`POST /v1/realtime`（L103，注册在 L98 之后）、`POST /v1/video/generations`、`POST /v1/videos/:id/remix`、`POST /v1/tasks/:key`、插件 submit/dynamic 路由（`concurrencyGuardForRouteType` → `RouteTypeSubmit`/`RouteTypeDynamic` 才挂） | 与设计一致，差异项已入遗留风险 |
| V-19 | fail-open 分支不 panic | 只读 `service/concurrency.go`、`middleware/concurrency.go`、`pkg/concurrency/limit.go` | 任一步失败都放行且不崩 | `AcquireConcurrencySlot`：`c == nil` → nil；`userId <= 0` → nil；`GetUserConcurrencyQuota` 出错 → `logConcurrencyFailOpen` + nil；`Limit <= 0` → 直接 return（不触 Redis）；`concurrency.Enabled()` false → nil；`Acquire` 出错 → fail-open；只有 `Allowed == false` 才产生 429。`abortWithConcurrencyLimit` 对 `nil` error 兜底。`evalInt/evalInts` 在 `common.RDB == nil` 时返回 error 而非解引用；`evalInts` 先校验 `len(values) == 2` 再下标，`replyInt` 对未知类型返回 error。`Enabled()` 首行即判 `common.RDB == nil`，故 `GetConcurrencyStatus`/`Release` 在无 Redis 部署下不会 panic 也不会刷错误日志 | 成立 |
| V-20 | 释放路径无遗漏 | 只读 `model/task.go`、`service/task_polling.go`、`controller/relay.go` | 终态必释放 | ① `model.Task.UpdateWithStatus`（CAS，`DB.Model(t).Where("status = ?", fromStatus).Select("*").Updates(t)`）在「非终态→终态且 CAS 胜出」时调用 `releaseTaskConcurrencySlot`；② 绕开 CAS 的批量失败路径共 **3 处**（`task_polling.go:223` 空 upstream id、`:302` 与 `:524` `CacheGetChannel` 失败），每处 `else` 分支都调 `ReleaseTaskConcurrencySlots(...)`；③ HTTP 侧 `middleware.ConcurrencyGuard` 在 `c.Next()` 之前 `defer service.ReleaseConcurrencySlot(slot)`（panic 用例 PASS）；④ 提交转任务走 `AttachTaskConcurrencySlot`（`controller/relay.go:879`），转走后原 `r:` member 的 defer 释放为幂等 ZREM；⑤ 兜底为 score 过期（HTTP 30min / task 2h）。全仓 `TaskBulkUpdateByID` 仅这 3 处调用 | 成立 |
| V-21 | 重复挂载修复核验（今日缺陷） | 只读前端 + 全量 grep | `ConcurrencyLimitDialog` 仅一处挂载 | 全仓 `<ConcurrencyLimitDialog` 仅出现在 `components/layout/components/authenticated-layout.tsx:69` 与两处测试；`features/video-studio/index.tsx` 只保留 `<ConcurrencyNoticeGate variant='studio' />`（L72）并附注释说明不再重复挂载；`authenticated-layout.tsx:70` 保留 `<ConcurrencyNoticeGate variant='login' />` | 已修复 |

| V-22 | 开关回滚：`CONCURRENCY_GUARD_ENABLED=false` | 主理人实机执行（本轮未重复） | 完全不生效 | `GET /api/subscription/self` 返回 `concurrency.enforced=false`、`in_use=0`；与 `service.GetConcurrencyStatus` 的实现一致（`status.Enforced = concurrency.Enabled()`，为 false 时直接 return，不触 Redis） | 主理人提供，代码侧一致 |
| V-23 | 前端产物嵌入方式 | 只读 `main.go` | dist 先于 go build | `main.go:45 //go:embed web/dist`、`main.go:48 //go:embed web/dist/index.html` —— 前端必须在 `go build` **之前**构建，否则二进制内嵌的是旧前端 | 见 §6 上线清单 |

---

## 4. 缺陷清单

### 4.1 本次发现并已修复

| 编号 | 缺陷 | 影响 | 修复 | 本轮验证 |
| --- | --- | --- | --- | --- |
| D-01 | `/create` 页 `ConcurrencyLimitDialog` 双挂载：`AuthenticatedLayout` 与 `video-studio/index.tsx` 各挂一份，超限时 DOM 出现两份弹窗（叠层、可能重复触发展示节流逻辑） | 中（仅 UI） | 删除 `video-studio/index.tsx` 中的 `ConcurrencyLimitDialog` 挂载，仅保留 `ConcurrencyNoticeGate variant='studio'` | 全仓 grep `<ConcurrencyLimitDialog` 只剩 `authenticated-layout.tsx:69` + 2 处测试（V-21）；`tsgo` 0 error（V-06）；前端 75 个相关用例全 PASS（V-08） |

### 4.2 本次发现、非本次引入（预存在技术债，不阻塞）

| 编号 | 问题 | 位置 | 判定依据 |
| --- | --- | --- | --- |
| D-02 | `typescript(no-import-type-side-effects)` × 2 | `web/src/features/subscriptions/constants.ts:19`、`web/src/features/subscriptions/components/subscriptions-provider.tsx:27` | `git status --porcelain` 对这两个文件输出为空 → 本次改动未触碰（V-11） |
| D-03 | `react(no-array-index-key)` × 1 | `web/src/features/wallet/components/creem-products-section.tsx:45` | 同上，文件未修改 |

### 4.3 环境性问题（非缺陷）

| 编号 | 现象 | 归因 |
| --- | --- | --- |
| E-01 | `middleware` 包 `TestAccessAndPanicLogsFollowLogRotation` FAIL | Windows 下 `t.TempDir()` 清理时日志文件仍被进程占用（`unlinkat … being used by another process`）。**断言部分全部通过**，失败只发生在 cleanUp；单跑同样复现（V-05），与并发功能无关 |
| E-02 | `vitest run` 全量 18 文件失败 / 111 用例失败 / 27 条 `Failed to start forks worker` | 本次全量跑在已有 dev server + vite + 其他 node 进程的机器上并行 222 文件，33 分钟里 worker fork 失败、CSS chunk 加载失败（`CSS_CHUNK_LOAD_FAILED`）。隔离复跑同样 27 文件 448 用例 **全 PASS**（V-09），故判定为资源竞争。另：主理人侧全量 vitest 曾挂起 >18 分钟无输出并被 kill —— 同一环境问题；因此**并发结论一律以定向用例（V-08/V-09）为准，全量结果不可作判据** |
| E-03 | `bunx` 偶发崩溃 `panic(main thread): index out of bounds` | Bun 1.3.14 已知不稳定，改用 `web/node_modules/.bin/oxlint.exe` 直跑后正常（V-10） |

---

## 5. 遗留风险与未覆盖项

1. **MySQL / PostgreSQL 未验证**：本轮仅验证 SQLite（`pragma table_info` 已确认 `max_concurrency INTEGER NOT NULL DEFAULT 0`）。`updateMap` 写入 0 的语义在 MySQL 下需注意 GORM `RowsAffected` 与 `ONLY_FULL_GROUP_BY` 差异；`loadUserConcurrencyQuota` 用了 `COALESCE(SUM(...),0)` + `MIN(end_time)`，PG 要求聚合列别名规范——**用户已决定上线后验证**：上线后第一件事按 `docs/concurrency-daypass.md §7.5` 执行 `SHOW COLUMNS … LIKE 'max_concurrency'` / `information_schema.columns` 查询，期望 `int(integer)` + `NOT NULL` + 默认 `0`，不满足时用该节的两条 `ALTER TABLE` 修正。
2. **Realtime / WS 的计数边界**：`GET /v1/responses`（ResponsesWebSocket）在 guard 挂载**之前**注册，长连接**不计并发**（设计如此）；但 `POST /v1/realtime` 注册在 guard **之后**，整个 WS 会话会占用 1 个槽直到会话结束或 TTL 到期（最长 30 分钟），与「一次推理一次槽」的直觉不同，需运营侧知悉。
3. **`/v1beta` 原生 Gemini 未计数**：`POST /v1beta/models/*path`（`generateContent` 等）走独立 `relayGeminiRouter`，未被 guard 覆盖 → 天卡用户可通过 Gemini 原生协议绕过并发上限（Veo 的 `:predictLongRunning` 经插件 submit 路由才计数）。
4. **`/pg` 游乐场未计数**：`POST /pg/chat/completions` 用 `UserAuth` 而非 `TokenAuth`，不在 guard 面内，网页端可直接绕过并发限制。
5. **MJ submit 未挂载**：`/mj/submit/*` 与 `/:mode/mj/submit/*` 均无 guard，`controller.RelayMidjourney` 创建的 MJ 任务不占并发槽，也不会走 `t:` 释放。
6. **加购包无独立分区**：加购包与天卡共用同一 ZSET（`new-api:concurrency:v1:u:<uid>`），额度是「求和后的单一池」；单个套餐到期/退款无法单独回收其席位，只能靠 `limit` 重新计算后让已有槽自然过期。
7. **无 Redis / 开关关闭即完全不生效**：`concurrency.Enabled()` 为 false 时全链路 fail-open，`/api/subscription/self` 的 `enforced=false` 且 `in_use=0`。生产必须以 Redis 可用性为前提，否则「不限并发」。
8. **槽位最长占用 = TTL**：HTTP 30min / task 2h；进程崩溃、强制 kill、任务被人工删除、上游永不回调等情况不会立即释放，只能等 score 过期。反之，超长任务（>2h）的槽会被提前回收，可能短暂超出上限。
9. **fail-open 只能靠日志观测**：Redis 故障时请求放行，仅有一条 `concurrency slot … (fail-open)` 错误日志，无指标/告警（未接 Prometheus 计数器），上线后需配置日志告警。
10. **未覆盖**：多实例集群下的 HybridCache 跨节点失效（本轮单实例）、真实 Redis Cluster 下 Lua 的 `EXPIRE/ZADD` 原子性（miniredis 已覆盖语义但非集群）、并发槽与计费/退款交互的真实压测（由主理人执行，本轮未重复）。

---

## 6. 上线前检查清单

- [ ] **Redis**：生产必须可用且可写；`redis ping` 正常；建议单独探活 + 对 `fail-open` 日志配置告警。
- [ ] **开关**：`CONCURRENCY_GUARD_ENABLED=true`（回滚手段即改为 `false`，无需改代码）。
- [ ] **TTL 调参**：`CONCURRENCY_HTTP_SLOT_TTL`（默认 1800s）、`CONCURRENCY_TASK_SLOT_TTL`（默认 7200s）、`CONCURRENCY_LIMIT_CACHE_TTL`（默认 15s）与业务最长任务时长对齐。
- [ ] **DB 迁移**：老库启动后确认 `subscription_plans.max_concurrency` 已添加且 `DEFAULT 0`；多实例滚动升级时确保迁移先于新代码接管流量（本轮仅 SOLE 验证 SQLite）。
- [ ] **套餐配置**：天卡套餐 `max_concurrency = N > 0`；加购包 `max_concurrency = 1`；**非并发套餐必须保持 0**（否则会误限流）；改完在后台确认能落库（含改回 0 的场景）。
- [ ] **前端产物（必须先于 go build）**：`main.go` 用 `//go:embed web/dist` 与 `//go:embed web/dist/index.html` 把前端打进二进制，因此**必须先 `web` 构建产出 dist，再 `go build`**，否则发布物内嵌的是旧前端（本次新增 `create` 路由、`video-studio` 模块、`public/model-icons/*` 静态资源，旧 dist 会缺页面/404）。构建后确认全站只有**一份** `ConcurrencyLimitDialog`（`/create` 页打开时 DOM 中不应出现两个弹窗）。
- [ ] **上线后冒烟**：`limit=2` 时开 3 个流式 chat → 2×200 + 1×429（body 含 `concurrency_limit_exceeded`）；断开后 `in_use` 归 0；提交视频任务后 `in_use` 保持 1 直到 completed；`/api/subscription/self` 的 `concurrency.limit/in_use/expire_at/enforced` 与钱包页展示一致。

---

## 7. 签字区

| 角色 | 姓名 | 结论 | 日期 |
| --- | --- | --- | --- |
| QA 工程师 | 严过关（Edward） | **PASS WITH KNOWN ISSUES**（三个高危点成立；无新增功能缺陷；遗留风险见 §5） | 2026-11-29 |

> 附注：本报告所有「实际」列内容均来自本轮真实命令输出，原始日志保存在 `logs/qa/`（`vet.log`、`gotest_core.log`、`gotest_middleware_concurrency.log`、`gotest_controller.log`、`gotest_middleware_knownfail.log`、`tsgo.log`、`vitest.log`、`vitest_concurrency.log`、`vitest_failed_repro.log`、`oxlint*.log`）。
