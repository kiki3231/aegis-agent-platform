# 阶段 8 基线验证记录

**验证日期：** 2026-07-29（跨 2026-07-26 ~ 2026-07-29 多批）  
**验证平台：** Windows 11 / PowerShell；Docker Compose；Kind `aegis-stage8`  
**阶段分支 / PR：**  
- 第一批 PR [#21](https://github.com/kiki3231/aegis-agent-platform/pull/21)  
- 第二批 PR [#22](https://github.com/kiki3231/aegis-agent-platform/pull/22)  
- 第三批 PR [#23](https://github.com/kiki3231/aegis-agent-platform/pull/23)  
- 第四批 PR [#24](https://github.com/kiki3231/aegis-agent-platform/pull/24)；baseline 与 Kind PASS 补丁 PR [#25](https://github.com/kiki3231/aegis-agent-platform/pull/25)

**工作树：** `.worktrees/phase-8-validation`

## 本阶段交付摘要

1. 契约 / 集成：gRPC Chat、SSE、Postgres Testcontainers；故障清单与脚手架  
2. K8s：Deployment / Service / PDB / readiness / RollingUpdate + Kind 滚动/回滚实测  
3. PostgreSQL 逻辑备份恢复 runbook + 演练 PASS  
4. Compose+Envoy 单 Engine 宕机后新请求仍通  
5. 压测阶梯 50/100/200/500（Mock）错误率 0；约 5 分钟资源观测窗口未触发持续增长启发式  

## 验收锚点对照

| 锚点 | 证据 | 说明 |
| --- | --- | --- |
| 压测错误率 &lt; 1% | `docs/loadtest/results-20260728.md` | Mock / Envoy；50–500 档 error_rate=0 |
| 无持续资源泄漏 | `docs/drills/records/resource-leak-observe-20260729-214753.md` | **约 5 分钟窗口** STABLE_OR_MILD；非多小时 soak |
| 单 Engine 故障不影响新请求 | `docs/drills/records/engine-failover-20260728-231852.md` | Compose+Envoy；LB Chat 5/5 |
| 发布 / 回滚可复现 | `docs/drills/records/k8s-rollout-20260729-221050.md` | Kind：set image + undo PASS |
| 数据库恢复可复现 | `docs/drills/records/postgres-backup-restore-20260727-220906.md` | pg_dump/restore 探针一致 |

## 验证命令（抽样）

```powershell
# Engine / Admin / Compose（各批已跑通）
cd agent-engine; gofmt -l .; go vet ./...; go test ./...
cd agent-admin; mvn --batch-mode --no-transfer-progress test
docker compose -f deploy/docker-compose.yml config --quiet
kubectl kustomize deploy/k8s

# 演练
.\scripts\drills\engine-failover.ps1
.\scripts\drills\postgres-backup-restore.ps1
.\scripts\drills\resource-leak-observe.ps1 -DurationSec 300
# Kind 上：apply -k + set image + rollout undo（见 k8s-rollout-20260729-221050.md）
```

## 已知缺口 / 不可宣称

1. **未实测** kill-owner 后 30s RTO 端到端计时  
2. **未实测** 检索 p95；**未宣称** 生产 Recall@5  
3. 500 并发仅为 Mock/Compose 短跑（p50≈2.1s）；简历须写环境  
4. 资源「无泄漏」仅为约 5 分钟窗口启发式，非长 soak  
5. K8s 证据为 **本地 Kind**，非托管云生产 SLA  
6. 真实模型 E2E、PDF/Word、Admin→Kafka 等既有延期项仍在  

## 结论

阶段 8 **系统验证与部署**可标记为：契约/演练脚手架、Compose 故障与阶梯压测、PG 备份恢复、Kind 发布回滚、短窗口资源观测 **均有可复现记录**。

**简历可用（有证据，须带环境限定）：**  
双 Engine + Envoy 下单实例停机后新请求仍通；Mock 下 50–500 并发短跑错误率 0；约 5 分钟观测未触发 goroutine 持续增长启发式；Kind 上完成 Deployment 滚动升级与 `rollout undo`；PostgreSQL 逻辑备份恢复探针一致。

**不可写：** 已测 30s RTO、生产 Recall@5、检索 p95、多小时无泄漏、托管云 RTO/RPO SLA、exactly-once。
