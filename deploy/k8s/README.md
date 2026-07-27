# Kubernetes：agent-engine 部署清单

> 阶段 8 交付：Deployment / Service / PDB / readiness / 滚动升级配置。  
> **本目录是可复现清单 + 说明，不等于已在生产集群完成滚动演练。**  
> 未实测的 30s RTO / 500 并发不得写入简历。

## 清单一览

| 文件 | 作用 |
| --- | --- |
| `namespace.yaml` | `aegis` 命名空间 |
| `agent-engine-configmap.yaml` | 非敏感环境变量 |
| `agent-engine-secret.example.yaml` | Secret 示例（复制后改值，勿提交真实密钥） |
| `agent-engine-deployment.yaml` | 双副本 + readiness/liveness + RollingUpdate |
| `agent-engine-service.yaml` | gRPC `ClusterIP` + metrics Service |
| `agent-engine-pdb.yaml` | `minAvailable: 1` |
| `kustomization.yaml` | `kubectl apply -k` 入口（不含 Secret） |

## 设计要点（与平台语义对齐）

- **双副本**：与 Compose `engine-a` / `engine-b` 同目标——单实例故障不影响新请求入口。
- **`ENGINE_OWNER_ID`**：取 `metadata.name`，保证每 Pod lease owner 唯一。
- **readiness `/readyz`**：未就绪不进 Service 端点；滚动时旧 Pod 在新 Pod Ready 前不缩（`maxUnavailable: 0`）。
- **liveness `/healthz`**：进程存活探测；与 readiness 分离，避免依赖抖动误杀。
- **PDB `minAvailable: 1`**：节点排水/自愿驱逐时至少保留 1 个可用 Engine。
- **Redis fail-closed / at-least-once / UNKNOWN 禁盲目重试**：行为由引擎代码保证；K8s 只提供多副本与探针边界。

## 前置

1. 本机可执行 `kubectl`（本仓库验证时曾用 client v1.36.x）。
2. 已有可调度集群（Kind / minikube / 云集群）。**未提供集群时只做清单静态校验。**
3. 构建并导入镜像：

```powershell
# 在仓库根目录
docker build -t aegis/agent-engine:dev ./agent-engine
# Kind 示例：
# kind load docker-image aegis/agent-engine:dev
```

4. 创建 Secret（一次性）：

```powershell
kubectl apply -f deploy/k8s/namespace.yaml
kubectl -n aegis create secret generic agent-engine-secret `
  --from-literal=POSTGRES_DSN='postgres://agent:agent123@postgres.aegis.svc.cluster.local:5432/agent_platform?sslmode=disable' `
  --from-literal=LLM_API_KEY=''
```

> 依赖（Postgres / Redis / etcd）需已在集群内或通过外部地址写入 ConfigMap/Secret。本批**不**捆绑中间件 Helm chart。

## 应用与校验

```powershell
kubectl apply -k deploy/k8s
kubectl -n aegis get deploy,po,svc,pdb -l app.kubernetes.io/name=agent-engine
kubectl -n aegis rollout status deploy/agent-engine --timeout=180s
```

静态渲染（无集群也可）：

```powershell
kubectl kustomize deploy/k8s
```

## 滚动升级（可复现步骤）

目标：更新镜像后零「计划内双下线」，观察新请求仍可达。

```powershell
# 1) 记录当前修订
kubectl -n aegis rollout history deploy/agent-engine

# 2) 发布新镜像 tag（示例）
kubectl -n aegis set image deploy/agent-engine engine=aegis/agent-engine:dev-2

# 3) 等待滚动完成（maxUnavailable=0 → 新 Pod Ready 后再缩旧）
kubectl -n aegis rollout status deploy/agent-engine --timeout=300s

# 4) 抽检 readiness
kubectl -n aegis get po -l app.kubernetes.io/name=agent-engine -o wide
kubectl -n aegis exec deploy/agent-engine -- wget -qO- http://127.0.0.1:9091/readyz

# 5) 回滚（可复现）
kubectl -n aegis rollout undo deploy/agent-engine
kubectl -n aegis rollout status deploy/agent-engine --timeout=180s
```

**证据记录建议字段：** 日期、集群类型、旧/新镜像、`rollout status` 输出、滚动期间客户端是否成功、是否测量 RTO（未测勿写 30s）。

## Compose 对照演练

正式 K8s 滚动演练依赖可用集群。无集群时，可用 Compose 双 Engine + Envoy 验证「停一个实例、新请求仍通」：

```powershell
.\scripts\drills\engine-failover.ps1
```

该路径证明的是**多实例故障隔离语义**，不是 K8s 控制器行为本身。

## 明确未宣称

- 未在生产/托管集群完成正式滚动计时
- 未宣称 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5
- 本目录不含 Admin / Ingest 全套工作负载（可后续批扩展）
