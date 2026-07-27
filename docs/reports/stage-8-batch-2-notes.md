# 阶段 8 第二批工作笔记（审查点）

**日期：** 2026-07-27  
**分支：** `feat/stage-8-validation-batch2`  
**工作树：** `.worktrees/phase-8-validation`  
**基线：** `origin/main` = PR [#21](https://github.com/kiki3231/aegis-agent-platform/pull/21)（阶段 8 第一批已合入）

> 本文件是**第二批审查笔记**，不是整阶段 baseline。  
> **不得**据此宣称阶段 8 验收完成；**未写** `docs/reports/stage-8-baseline.md`。

## 本批交付

1. **Kubernetes 清单与可复现说明**
   - `deploy/k8s/`：Namespace、ConfigMap、Secret 示例、Deployment（双副本 + readiness/liveness + RollingUpdate `maxUnavailable:0`）、Service、PDB（`minAvailable:1`）、Kustomize
   - 说明：`deploy/k8s/README.md`（应用、滚动升级、回滚步骤）
   - Engine 镜像非 root：`agent-engine/Dockerfile` 增加 `USER 65532`（对齐 K8s `runAsNonRoot`）
   - 静态校验：`kubectl kustomize deploy/k8s` 通过（本机无托管集群滚动演练）

2. **PostgreSQL 备份恢复**
   - Runbook：`docs/runbooks/postgres-backup-restore.md`
   - 脚本：`scripts/drills/postgres-backup-restore.ps1`
   - 实测记录：`docs/drills/records/postgres-backup-restore-20260727-220906.md` → **PASS**（dump 46330B；备份 0.27s；恢复 0.39s；端到端 1.56s）

3. **有证据的演练 / 压测**
   - D2 Engine 宕机：`docs/drills/records/engine-failover-20260727-221200.md` → **PASS**
     - 环境：本机双进程 Engine（Compose 提供 PG/Redis/etcd）；**Compose 容器 Engine 路径未跑通**（Docker Hub 拉 `golang`/`alpine` 被拒，无法重建 engine 镜像）
     - 终止 engine-a 后，engine-b `readyz=ready`，Chat 5/5 ok
   - 50 并发压测：`docs/loadtest/results-20260727.md`
     - `concurrency=50 requests=200` → ok=200 fail=0 error_rate=0.0000 p50=786.2ms p95=882.1ms（Mock，存活实例）
   - 清单更新：`docs/drills/fault-drill-checklist.md`（D2/D7/K8s 状态）

## 验证结果（本批）

| 命令 / 动作 | 结果 |
| --- | --- |
| `gofmt -l .` + `go vet` + `go test ./...`（agent-engine） | 通过 |
| `go test ./...`（agent-ingest） | 通过 |
| `mvn test`（agent-admin） | Tests run: 25，Failures: 0 |
| `docker compose ... config --quiet` | 通过 |
| `kubectl kustomize deploy/k8s` | 通过 |
| `.\scripts\drills\postgres-backup-restore.ps1` | PASS（有记录） |
| 本机双 Engine D2 宕机 + Chat | PASS（有记录；非 Compose+Envoy） |
| `go run ./cmd/loadtest -concurrency 50 -requests 200` | ok=200 fail=0 error_rate=0（有记录） |
| Compose 重建 engine 镜像 | **失败**（Docker Hub token 连接被拒） |
| 托管集群 K8s 滚动演练 | **未做** |
| 100/200/500 并发、长跑泄漏、30s RTO | **未做 / 未宣称** |

## 明确未宣称 / 仍缺口

- 无 `stage-8-baseline.md`；整阶段验收锚点未全部闭环
- 未实测 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5
- 未宣称「无持续资源泄漏」（缺长跑观测）
- Compose+Envoy 容器级 failover、正式 K8s 集群滚动：待网络/集群条件具备后补证据
- 真实模型 E2E 非本批强制项

## 约束复查

保留自研 ReAct；Worker 禁止再委派；at-least-once；Redis fail-closed；UNKNOWN 禁止盲目重试。

## 建议下一动作（待你审查后）

1. 审查本批 diff / 记录是否可开 PR  
2. 网络恢复后补跑 Compose+Envoy D2；有集群则补 K8s rollout 记录  
3. 可选抬高压测阶梯（100+）与短时资源观测  
4. **全部验收锚点有证据后**再写 `stage-8-baseline.md` 并宣布阶段 8 完成
