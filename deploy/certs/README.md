# 内部 gRPC 开发证书方案（可测）

> 状态：证书生成与 TLS 接线已就绪；**Compose 默认仍为明文**，避免打断本地联调。
> 本目录的 `*.crt` / `*.key` / `*.pem` 已加入 `.gitignore`，禁止提交私钥。

## 目标

Admin（Java gRPC 客户端）↔ Engine（Go gRPC 服务端）可选 TLS。Secret/证书内容只通过**文件路径或环境变量引用**进入进程，不写入 PostgreSQL / etcd / 仓库。

## 生成开发证书（OpenSSL）

在仓库根或 `deploy/certs` 下执行（Git Bash / WSL / Linux）：

```bash
cd deploy/certs
./generate-dev-certs.sh
```

产物（本地）：

| 文件 | 用途 |
| --- | --- |
| `ca.crt` | 信任锚（Admin `trust-cert-path` / 可选 Client CA） |
| `server.crt` / `server.key` | Engine 服务端证书 |

## 启用 TLS

Engine：

```text
GRPC_TLS_ENABLED=true
GRPC_TLS_CERT_FILE=/path/to/deploy/certs/server.crt
GRPC_TLS_KEY_FILE=/path/to/deploy/certs/server.key
```

Admin：

```text
GRPC_TLS_ENABLED=true
GRPC_TLS_TRUST_CERT_PATH=/path/to/deploy/certs/ca.crt
AGENT_ENGINE_GRPC_TARGET=localhost:50051
```

## 明确延期

- Envoy gRPC LB 终结 TLS / mTLS 全链路：未在本批配置（仍可明文 LB）
- 生产 CA / 证书轮换 / SPIFFE：未做
- Compose 一键 TLS profile：未做（避免默认行为突变）

## 验收方式（本批）

- 单测：`internal/grpctls` 用临时自签证书加载 ServerCredentials
- 手工：生成证书后按上方环境变量启动单 Engine + Admin，确认可对话
