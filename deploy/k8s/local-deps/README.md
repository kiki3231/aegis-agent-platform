# local-deps（Kind / 本地演练用）

仅用于本地集群演练，**不是**生产依赖清单。

- `redis.yaml`：提供 Redis，使 `agent-engine` `/readyz`（lease Ping）可变为 Ready。

用法（有可用 Kind/集群时）：

```powershell
kubectl apply -f deploy/k8s/namespace.yaml
kubectl apply -f deploy/k8s/local-deps/redis.yaml
# 再 apply engine 清单 / 跑 scripts/drills/k8s-rollout.ps1 -Apply
```
