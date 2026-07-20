# 会话交接：阶段 4（第一批+第二批已提交，待 PR）

> 新窗口请先读本文件，再读计划。不要把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发。

**保存日期：** 2026-07-21  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**阶段 4 分支：** `feat/stage-4-security-observability`  
**工作树：** `.worktrees/phase-4-security-observability`  
**基线：** `main` @ PR #14 squash（`ab1ecad`）

---

## 一句话状态

阶段 0–3 已在 `main`（阶段 3 = PR #14）。阶段 4 **第一批 + 第二批代码已提交到功能分支**，**整阶段未完成**（无 `stage-4-baseline.md`，未开 PR 前勿宣称阶段完成）。  
下一步：推送分支 → 开 PR → CI → squash 合入；或补观测闭环后再合并。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-4.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 4）
3. `docs/reports/stage-3-baseline.md`（及 stage-2/1/0）
4. `CONTRIBUTING.md`

---

## 本分支已交付（有自动化证据，非整阶段验收）

### 第一批

| 项 | 要点 | 关键路径 |
| --- | --- | --- |
| JWT/RBAC | ADMIN / DEVELOPER / VIEWER；dev 换票 `POST /api/v1/auth/token` | `agent-admin/.../security/` |
| gRPC TLS | 可选启用；默认明文；`deploy/certs` 可测证书方案 | `internal/grpctls`；`GrpcConfig` |
| Secret 引用 | 仅 `env:VAR`；禁止明文入库 | `003_secret_refs.sql`；`SecretRefs`；`secretref` |
| LLM 退避熔断 | 429/5xx 有限重试；熔断；流式不重试 | `internal/llm/resilient.go` |

### 第二批

| 项 | 要点 | 关键路径 |
| --- | --- | --- |
| 四级限流 | global/user/agent/model；Redis 固定窗口；不可用 fail-closed；**user 暂用 session_id** | `internal/ratelimit` |
| 有界事件队列 | `drop_tokens` / `fail_fast`；满则快速失败 | `internal/eventq`；`server/grpc.go` |
| Admin 有界池 | 禁无限 `new Thread`；满则 `OVERLOADED` | `ChatExecutorConfig`；`ChatBridgeService` |
| OTel 骨架 | `agent.run` / `llm.call` / `tool.call` / `rag.search`；默认 noop | `internal/otelx` |
| Prometheus + Grafana | 业务计数器 + 手动导入盘 | `internal/metrics`；`deploy/grafana/` |

**本地验证（提交前已跑过）：** `go test ./...`；`mvn verify`；`docker compose ... config --quiet`。

---

## 明确未完成 / 禁止宣称

- **无** `docs/reports/stage-4-baseline.md` → 勿宣布阶段 4 完成
- **无** OTel Collector → Tempo/Jaeger 闭环；Grafana「一次调用定位」端到端未测
- **无** Envoy TLS 终结；生产 CA / 证书轮换未做
- Compose **默认仍明文** gRPC（TLS 需按 `deploy/certs/README.md` 手动开）
- **未实测** kill owner 30s RTO；**未实测** 500 并发
- 工具事件里仍可能带 arguments（历史行为）；OTel span **故意不含**敏感参数/Key
- 不承诺 exactly-once；保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁盲目重试

---

## 协作约定

1. **技能：** `executing-plans` + `using-git-worktrees`；批验收后停审。
2. **分支：** 继续用 `feat/stage-4-security-observability` / `.worktrees/phase-4-security-observability`，勿在 `main` 开发。
3. **流程：** 推送 → PR → CI → squash → 写 `stage-4-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已禁用，勿重开。
5. **语言：** 简体中文。

---

## 建议下一步

1. `git push -u origin feat/stage-4-security-observability` 后 `gh pr create`
2. 或补强：OTel exporter/Collector、限流与队列压测证据、迁移 `003` 应用到已有库
3. 合入后更新本交接为「进入阶段 5」或新文件

**迁移提醒（已有库）：**

```powershell
docker cp data\migrations\003_secret_refs.sql ap-postgres:/tmp/003.sql
docker exec ap-postgres psql -U agent -d agent_platform -v ON_ERROR_STOP=1 -f /tmp/003.sql
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-4.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 4。
当前分支 feat/stage-4-security-observability（worktree .worktrees/phase-4-security-observability）已提交阶段 4 第一批+第二批（JWT/RBAC、gRPC TLS 方案、LLM 熔断、四级限流、有界队列、OTel/Prometheus 骨架），整阶段未完成。
请：推送并创建 PR（或按我指示补观测闭环），不要把延期项写成已完成；不宣称未实测的 30s RTO / 500 并发；保留自研 ReAct；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。
```
