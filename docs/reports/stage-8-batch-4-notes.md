# 阶段 8 第四批工作笔记（审查点）

**日期：** 2026-07-29  
**分支：** `feat/stage-8-validation-batch4`  
**工作树：** `.worktrees/phase-8-validation`  
**基线：** `origin/main` = PR [#23](https://github.com/kiki3231/aegis-agent-platform/pull/23)

> 本文件是**第四批审查笔记**，不是整阶段 baseline。  
> **未写** `docs/reports/stage-8-baseline.md`（K8s 真实滚动仍 BLOCKED）。

## 本批交付

1. **资源观测（有证据）**
   - 脚本：`scripts/drills/resource-leak-observe.ps1`
   - 权威记录：`docs/drills/records/resource-leak-observe-20260729-214753.md`
   - 窗口 ~308s，concurrency=50，11 波负载，各波 error_rate=0
   - 双 Engine 趋势：`STABLE_OR_MILD`；本窗口 **SUPPORTED_BY_THIS_WINDOW**
   - **克制表述：** 仅 5 分钟窗口；非多小时 soak；简历可写「本窗口未触发持续增长启发式」，勿写绝对「永无泄漏」

2. **K8s 滚动再尝试**
   - Docker Desktop Kubernetes：**disabled**
   - kind 二进制已下载，但 `kindest/node` 拉镜像失败（Docker Hub 超时）
   - 记录：`docs/drills/records/k8s-rollout-20260729-kind-blocked.md` → **BLOCKED**
   - 预置：`deploy/k8s/local-deps/redis.yaml`（供日后 Kind readiness）

## 验收锚点对照（整阶段）

| 锚点 | 状态 |
| --- | --- |
| 压测错误率 &lt; 1% | **有证据**（batch3：50–500 Mock） |
| 无持续资源泄漏 | **本窗口有证据**（batch4：~5min）；非长 soak |
| 单 Engine 故障不影响新请求 | **有证据**（Compose+Envoy D2） |
| 发布 / 回滚可复现记录 | 清单/脚本有；**集群实测仍 BLOCKED** |
| 数据库恢复可复现记录 | **有**（batch2 D7） |

## 明确未宣称

- 未宣布阶段 8 完成；无 `stage-8-baseline.md`
- 未测 30s RTO / 检索 p95 / 生产 Recall@5
- 未完成真实集群 `rollout undo`
- 500 并发仅 Mock 短跑（见 batch3 结果）

## 建议下一动作

1. 审查并合入本批 PR  
2. 网络/UI 具备后：Docker Desktop 创建 K8s 或 Kind 拉通 `k8s-rollout.ps1 -Apply`  
3. 可选更长 soak 后，再写 `stage-8-baseline.md` 并进入阶段 9  
