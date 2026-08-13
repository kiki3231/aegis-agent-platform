# R0 可信度修复 — 工作笔记（审查点）

**日期：** 2026-08-13  
**分支：** `feat/r0-credibility-fix`  
**基线：** `main` = `026be35`  
**依据：** `docs/_internal/roadmap-2026-08-12.md` §三

> 本文件是 **R0 审查笔记**，不是新阶段 baseline。停在此处等待人工确认后再合入。

## 目标是否达成

| 项 | 验收 | 结论 |
| --- | --- | --- |
| R0-1 事件落库失败不得静默 | 单测：失败不 Send、ERROR 终态、计数器递增 | **达成** |
| R0-2 checkpoint / lease 抢占区分 | 单测：Assert 失败立即退出且不再跑工具 | **达成** |
| R0-3 RECOVERING 真正续跑 | 单测 + Compose 无客户端续跑到 SUCCEEDED | **达成** |
| R0-4 经 Java 入口压测替换旧数字 | `results-20260813.md`：OVERLOADED 拐点=100，在途上限 96 | **达成** |
| R0-5 kill-owner RTO 墙钟 | `kill-owner-rto-20260813-225823.md`：**4.809s / PASS**（阈值 30s） | **达成** |

R0 批次目标（「已有主张全部站得住」）**已达成**。未合入 `main`；待人工确认。

## 本批交付

### R0-1 事件落库失败不得静默

- `agent-engine/internal/server/grpc.go`：`AppendEvent` 失败时 **不** `Send` 业务事件；向客户端推送 `EVENT_PERSIST_FAILED` 终态 ERROR 并结束流。
- 指标：`aegis_event_persist_failed_total`
- 单测：`TestChatEventPersistFailedDoesNotSendAndEndsWithERROR`

### R0-2 检查点失败与 lease 抢占区分

- `saveCheckpoint` 返回 error；`ErrFenced` 立即中止循环；`pre_llm` / `pre_tool` 存储失败中止；`post_*` 记指标后可继续。
- 指标：`aegis_checkpoint_persist_failed_total`
- 单测：`TestReactLoopStopsOnLeaseFencedAtPreTool`、`TestReactLoopStopsOnCheckpointStoreFailAtPreTool`、`TestReactLoopContinuesOnPostToolStoreFail`

### R0-3 RECOVERING 真正续跑

- `recovery.Resumer`：正式 lease + 读 checkpoint + 无客户端驱动 ReAct 至终态，事件只写库。
- `Scanner` 标记后持正式 lease 异步续跑（`inFlight` + Acquire 防多实例抢跑）。
- 单测：`TestResumerDrivesRunToTerminalWithoutClient`、`TestScannerWithResumerCompletesStaleRun`
- Compose 证据见 R0-5：`engine-b` 日志 `recovery_marked` → `recovery_resume_ok`。

### R0-4 经 Java 入口压测

- 工具：`cmd/loadtest -mode=http`
- **权威结果：** `docs/loadtest/results-20260813.md` + `raw-http-20260813-burst.json`
- 环境：Admin `:8080` + Mock LLM；`RATE_LIMIT_ENABLED=false`；executor max=32 + queue=64
- **首次 OVERLOADED 并发点：100**；成功数钉在 **96**；拒绝体 `chat executor saturated`
- 稳态对照（并发 ≤96、每档 100 请求）：0 OVERLOADED（`raw-http-20260813-fine.json`）
- 默认限流开启时会先打到 `RATE_LIMITED`，**不能**当入口拐点
- 旧 `results-20260728.md` 的 500 并发已标注为**绕过 Java 的引擎侧短跑**

### R0-5 kill-owner RTO 演练

- 记录：`docs/drills/records/kill-owner-rto-20260813-225823.md`
- 合成陈旧 `RUNNING` run（无在途 lease）+ `docker stop ap-engine-a` → `engine-b` 续跑至 `SUCCEEDED`
- 墙钟 **4.809s** ≤ 阈值 30s → **PASS**
- **不含** 活 lease TTL 等待（默认 30s）；不得写成生产 SLA
- 2026-08-12 的 BLOCKED 记录保留为环境失败痕迹

## 验证结果

| 命令 / 动作 | 结果 |
| --- | --- |
| `go test ./internal/planner/ ./internal/recovery/ ./internal/server/ -count=1` | **通过**（2026-08-12 与本轮环境均绿） |
| HTTP 突发阶梯 90/100/110/128 × 128 | 拐点 100；原始 JSON 已存 |
| Compose kill-owner 墙钟 | **4.809s SUCCEEDED** |
| `make verify` + `-race` | **未跑**（属 R2） |

## 有意延期

1. 未改 `make verify` 的 `-race` 对齐（R2）。
2. 未新增产品功能（符合 R0）。
3. README 全量重写（R3-B）；本批只改「尚未实现」里已过时的压测/RTO 一句。
4. 活 lease 杀进程（含 TTL 等待）未另测；若要宣称「含租约过期的 owner 崩溃 RTO」需补一笔。

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试；PostgreSQL 为事实源（事件落库失败不再静默）。
