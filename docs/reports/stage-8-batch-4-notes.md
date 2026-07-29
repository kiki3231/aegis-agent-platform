# 阶段 8 第四批工作笔记（审查点）

**日期：** 2026-07-29  
**分支：** `feat/stage-8-validation-batch4`  
**工作树：** `.worktrees/phase-8-validation`  
**基线：** `origin/main` = PR [#23](https://github.com/kiki3231/aegis-agent-platform/pull/23)

> 本文件是**第四批审查笔记**。K8s 滚动已在 Kind 复测 **PASS**；整阶段验收见 `docs/reports/stage-8-baseline.md`（随本批提交）。

## 本批交付

1. **资源观测（有证据）**
   - 脚本：`scripts/drills/resource-leak-observe.ps1`
   - 权威记录：`docs/drills/records/resource-leak-observe-20260729-214753.md`
   - 窗口 ~308s，concurrency=50，11 波负载，各波 error_rate=0
   - 双 Engine 趋势：`STABLE_OR_MILD`；本窗口 **SUPPORTED_BY_THIS_WINDOW**

2. **K8s 滚动（失败重试 → PASS）**
   - 先前 BLOCKED：`k8s-rollout-20260729-kind-blocked.md`（Hub 超时 / DD disabled）
   - **重试成功：** 本地已有 `kindest/node:v1.32.2` → `kind create cluster --name aegis-stage8`
   - 权威记录：`docs/drills/records/k8s-rollout-20260729-221050.md` → **PASS**
     - apply 双副本 Ready + PDB
     - `set image` → rollout success → `rollout undo` → success
     - Running pod `/readyz` = ready

## 验收锚点对照（整阶段）

| 锚点 | 状态 |
| --- | --- |
| 压测错误率 &lt; 1% | **有证据**（batch3：50–500 Mock） |
| 无持续资源泄漏 | **本窗口有证据**（~5min）；非多小时 soak |
| 单 Engine 故障不影响新请求 | **有证据**（Compose+Envoy D2） |
| 发布 / 回滚可复现记录 | **有证据**（Kind PASS） |
| 数据库恢复可复现记录 | **有**（batch2 D7） |

## 明确未宣称

- 未测 30s RTO / 检索 p95 / 生产 Recall@5  
- 500 并发仅 Mock 短跑；K8s 为本地 Kind 非托管云 SLA  
- 泄漏仅为约 5 分钟窗口启发式，非多小时 soak  

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。
