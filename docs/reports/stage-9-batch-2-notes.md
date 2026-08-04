# 阶段 9 第二批工作笔记（审查点）

**日期：** 2026-08-04  
**分支：** `feat/stage-9-interview`  
**工作树：** `.worktrees/phase-9-interview`  
**基线：** `origin/main` = `eb15778`（PR [#27](https://github.com/kiki3231/aegis-agent-platform/pull/27) 第一批已合入）

> 本文件是**第二批审查笔记**，不是整阶段 baseline。  
> **未写** `docs/reports/stage-9-baseline.md`；高频追问长答与根 README 修订 **未做**（留第三批）。

## 本批交付

1. **ADR 0003 / 0004 升 Accepted**
   - `docs/adr/0003-go-java-boundary.md`：包对照、禁止跨越、Compose 明文 / 可选 TLS
   - `docs/adr/0004-postgres-event-store.md`：表级读写矩阵、RPO 表述边界、与 at-least-once 交叉
   - `docs/adr/README.md` 四份均为 Accepted
2. **5 / 15 分钟演示流程**
   - `docs/demos/interview-5min.md`
   - `docs/demos/interview-15min.md`
3. **简历条目**
   - `docs/interview/resume-bullets.md`（成果带环境；禁止表；成果 vs 设计目标）
4. **索引更新**
   - `docs/interview/evidence-index.md` 链到演示与简历；ADR 状态同步

## 未纳入本批

| 项 | 原因 |
| --- | --- |
| 高频追问长答 | 计划任务 5 后半；第三批 |
| 根 README「当前真实能力」 | 单独修订，避免与面试材料混 PR |
| `stage-9-baseline.md` | 整阶段完成后再写 |

## 验证结果（本批）

| 检查 | 结果 |
| --- | --- |
| 分支相对 `origin/main`（`eb15778`）仅含本批文档 diff | 是（开 PR 前再确认） |
| ADR 0003/0004 均为 Accepted，且含「勿写生产 SLA / mTLS / exactly-once」边界 | 是 |
| 演示 / 简历提及 500 并发时含 Mock/Compose/短跑/延迟 | 是 |
| 禁止宣称扫描（见下） | 通过 |

### 禁止宣称扫描

对新增/修改文档检索危险句式（成果口径）：未将「已验证 30s RTO」「生产 Recall@5≥0.80」「exactly-once 已实现」「多小时无泄漏」「托管云 SLA」写成成果；上述词语仅出现在禁止/对齐说明中。

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

## 建议下一动作

1. 合并本批 PR  
2. 第三批：高频追问；视需要修订 README；写 `stage-9-baseline.md` 并宣布阶段 9 完成
