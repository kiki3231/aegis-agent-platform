# 会话交接：进入阶段 2

> 新窗口请先读本文件，再读计划与阶段报告。不要把延期项写成已完成。

**保存日期：** 2026-07-18  
**仓库：** https://github.com/kiki3231/aegis-agent-platform（私有）  
**本地路径：** `E:\工作相关\项目\project1-agent`  
**当前主干：** `main` @ `fe8eba2`（与 `origin/main` 同步）

---

## 一句话状态

阶段 0 / 阶段 1 已合入 `main`。下一步是 **阶段 2：跨实例恢复与流式续传**。  
阶段 1 延期的 **ReAct 显式状态机** 必须并入阶段 2，与 checkpoint 恢复对齐。

---

## 必读文档（按顺序）

1. `docs/handoff/CONTINUE-STAGE-2.md`（本文件）
2. `docs/plans/2026-07-15-agent-platform-bat-roadmap.md`（执行检查点 + 阶段 2 任务/验收）
3. `docs/reports/stage-1-baseline.md`（阶段 1 证据与延期项）
4. `docs/reports/stage-0-baseline.md`（工程基线）
5. `CONTRIBUTING.md`（分支 / Conventional Commits / 合并门槛）

---

## 已完成（有证据，可写进简历的部分）

| 阶段 | 合并 | 要点 |
| --- | --- | --- |
| 0 | PR #1 → `b0c85ae` / 后续 `25f49da` 禁用 Dependabot | CI、版本固定、Compose 可启动、README 区分已实现/规划中 |
| 1 | PR #10 → `fe8eba2` | 协议字段、`RunStatus`、run 表、`request_id` 幂等建 run、事件 `event_seq`、发布 `definition_hash` |

**关键能力现状：**

- Proto：`request_id` / `run_id` / `resume_from_seq` / `event_seq` / `run_status`
- Go：`internal/runstatus`、`internal/runstore`（Memory + Postgres）、Chat 幂等与事件追加
- Java：Chat 桥接透传协议字段；SSE `id=event_seq`；`publish` 写 `definition_hash`
- SQL：`data/migrations/001_run_persistence.sql`（已有库用 `docker cp` + `psql -f`，勿用会破换行的管道）

---

## 明确未完成 / 禁止宣称

- ReAct **尚未**重构为显式状态机（planner 仍是过程式循环）
- **无**跨实例恢复、Redis lease/fencing、完整 SSE `Last-Event-ID` 续传
- **无** MCP / RAG / Supervisor / OTel 闭环
- 不承诺 exactly-once；简历不写未实测的“500 并发”

---

## 协作约定（新窗口必须遵守）

1. **技能：** `executing-plans`；每阶段/每批次验收后停止等人审。开干前用 `using-git-worktrees` 隔离。
2. **分支：** 不直接在 `main` 开发。阶段分支示例：`feat/stage-2-ha-recovery`，worktree：`.worktrees/phase-2-ha-recovery`。
3. **流程：** 功能分支 → PR → 等 CI → squash 合并 → 删分支；写 `docs/reports/stage-N-baseline.md` 再宣布阶段完成。
4. **Dependabot：** 已删除配置，勿重新打开批量自动 PR。
5. **网络：** GitHub 偶发失败则重试，不要轻易放弃。
6. **语言：** 对用户用简体中文。

---

## 阶段 2 启动清单

在新窗口对 Agent 说：

> 读 `docs/handoff/CONTINUE-STAGE-2.md` 和计划中的阶段 2，使用 executing-plans，从最新 main 开 worktree/`feat/stage-2-ha-recovery` 开始阶段 2 第一批任务。

**建议第一批（默认 3 项）：**

1. Redis owner lease + fencing token（不可用时 fail-closed）
2. LLM/工具前后安全 checkpoint 写入 `run_checkpoints`
3. 持久化事件 + SSE `Last-Event-ID` 续传（可结合延期的 ReAct 状态边界）

**验收锚点（计划原文）：**

- kill owner 后 30s 内从安全点恢复
- SSE 重连无缺口（允许重复，不可丢失）
- Redis 不可用拒绝无锁执行
- fencing 阻止旧 owner 写入

---

## 常用命令

```powershell
# 同步主干
git checkout main
git pull --ff-only origin main

# 隔离 worktree（示例）
git worktree add .worktrees/phase-2-ha-recovery -b feat/stage-2-ha-recovery

# 验证
cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd ..\agent-admin; mvn --batch-mode --no-transfer-progress verify
docker compose -f deploy\docker-compose.yml config --quiet

# 对已有 Postgres 跑阶段 1 迁移（若库是旧卷）
docker cp data\migrations\001_run_persistence.sql ap-postgres:/tmp/001.sql
docker exec ap-postgres psql -U agent -d agent_platform -v ON_ERROR_STOP=1 -f /tmp/001.sql
```

---

## 新窗口首条提示词（可复制）

```text
请先阅读 docs/handoff/CONTINUE-STAGE-2.md 与 docs/plans/2026-07-15-agent-platform-bat-roadmap.md 的阶段 2。
使用 executing-plans + git worktree，从最新 main 创建 feat/stage-2-ha-recovery，执行阶段 2 第一批任务（lease/fencing、checkpoint、SSE Last-Event-ID），完成后停在审查点。
遵守：保留自研 ReAct；at-least-once；Redis fail-closed；不把延期项写成已完成。
```
