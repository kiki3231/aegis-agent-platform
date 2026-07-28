# 阶段 8 第三批工作笔记（审查点）

**日期：** 2026-07-28  
**分支：** `feat/stage-8-validation-batch3`  
**工作树：** `.worktrees/phase-8-validation`  
**基线：** `origin/main` = PR [#22](https://github.com/kiki3231/aegis-agent-platform/pull/22)（第二批已合入）

> 本文件是**第三批审查笔记**，不是整阶段 baseline。  
> **不得**据此宣称阶段 8 验收完成；**未写** `docs/reports/stage-8-baseline.md`。

## 本批交付

1. **Compose + Envoy D2（容器级）**
   - 修复 `engine-failover.ps1`：Windows 编码、`error_rate=0` 子串误判、停实例后等待 8s、要求 `ok=5 fail=0`
   - 权威记录：`docs/drills/records/engine-failover-20260728-231852.md` → **PASS**（survivor ready；LB Chat 5/5）
   - 误判记录已标注 superseded：`engine-failover-20260728-231123.md`

2. **压测阶梯（有证据）**
   - Compose LB `127.0.0.1:50050`，Mock，`RATE_LIMIT_ENABLED=false`
   - `docs/loadtest/results-20260728.md`：
     - 50 → 200/200，error_rate=0，p50≈797ms
     - 100 → 200/200，error_rate=0，p50≈799ms
     - 200 → 400/400，error_rate=0，p50≈820ms
     - 500 → 500/500，error_rate=0，p50≈2075ms（延迟升高）
   - 短时 `docker stats` 前后对比已记；**不宣称无持续泄漏**
   - compose 支持 `RATE_LIMIT_ENABLED` 环境覆盖（默认 true）

3. **K8s 滚动**
   - 新增 `scripts/drills/k8s-rollout.ps1`
   - 本机无 API server：`docs/drills/records/k8s-rollout-20260728-233111.md` → **BLOCKED**（kustomize OK）
   - **不算**正式发布/回滚演练完成

## 验证结果（本批）

| 命令 / 动作 | 结果 |
| --- | --- |
| Compose 构建 engine-a/b + Envoy | 成功 |
| `.\scripts\drills\engine-failover.ps1`（Compose+Envoy） | PASS（231852） |
| loadtest 50/100/200/500 | 各档 error_rate=0（Mock） |
| `.\scripts\drills\k8s-rollout.ps1` | BLOCKED（无集群） |
| `kubectl kustomize deploy/k8s` | OK |
| go / java / compose config | 通过（engine/ingest go test；admin 25 tests；compose config；kustomize） |

## 验收锚点对照（整阶段，仍未闭环）

| 锚点 | 状态 |
| --- | --- |
| 压测错误率 &lt; 1% | 50/100/200/500 **短跑/Mock** 有证据 |
| 无持续资源泄漏 | **未证明**（仅短时 stats） |
| 单 Engine 故障不影响新请求 | **有证据**（本机双进程 + Compose+Envoy） |
| 发布 / 回滚可复现记录 | 清单/脚本有；**集群滚动实测 BLOCKED** |
| 数据库恢复可复现记录 | **有**（第二批 D7） |

## 明确未宣称

- 未写 `stage-8-baseline.md`；整阶段未验收完成  
- 未测 30s RTO / 检索 p95 / 生产 Recall@5 / 无持续泄漏  
- 500 并发仅 Mock+短跑；简历须写明环境与延迟（p50≈2.1s）  
- K8s 正式滚动 undo 未在真实集群执行  

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

## 建议下一动作

1. 审查本批 → 开 PR  
2. 具备 Kind/minikube/云集群后跑 `k8s-rollout.ps1 -Apply`  
3. 补短时/长跑资源观测后，再评估是否写 `stage-8-baseline.md`  
