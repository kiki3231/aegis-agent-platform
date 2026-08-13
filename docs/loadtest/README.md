# 压测脚手架（阶段 8 / R0-4）

从 **50 并发**阶梯起步。简历与对外材料**只写当次实测**；未跑满不得宣称 500 并发、检索 p95 或生产 Recall@5。

已有实测摘要（若存在）：见 `docs/loadtest/results-YYYYMMDD.md`（引擎侧短跑 `results-20260728.md`；经 Java 入口 `results-20260813.md`）。

## 工具

```text
agent-engine/cmd/loadtest
```

两种模式：

| `-mode` | 目标 | 含义 |
| --- | --- | --- |
| `grpc`（默认） | Engine gRPC / Envoy `:50050` | **绕过 Java 入口**的引擎侧短跑 |
| `http` | Admin `POST /api/v1/chat` SSE | **真实入口**；可观测 `OVERLOADED` |

## 用法

```powershell
cd agent-engine

# 引擎侧（绕过 Java）
go run ./cmd/loadtest -mode=grpc -addr 127.0.0.1:50050 -ladder 50,100 -requests 100

# 经 Java Admin 入口（需已发布 agent、dev login 可用）
go run ./cmd/loadtest -mode=http `
  -http-url http://127.0.0.1:8080/api/v1/chat `
  -ladder 32,64,96,128 `
  -requests 100 -agent-id 1 -timeout 90s
```

常用参数：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-mode` | `grpc` | `grpc` \| `http` |
| `-addr` | `127.0.0.1:50051` | Engine gRPC（mode=grpc） |
| `-http-url` | `http://127.0.0.1:8080/api/v1/chat` | Admin SSE（mode=http） |
| `-token-url` | `.../api/v1/auth/token` | 空 `-token` 时自动换票 |
| `-agent-id` | `1` | 已发布 Agent ID（mode=http） |
| `-concurrency` | `50` | 单档并发 |
| `-requests` | `200` | 每档总请求数 |
| `-ladder` | 空 | 逗号分隔并发档；非空时覆盖 `-concurrency` |
| `-timeout` | `60s` | 单请求超时 |
| `-out` | 空 | 将 JSON 摘要写入文件 |

## 结果模板

复制 `docs/loadtest/results-template.md` → `docs/loadtest/results-YYYYMMDD.md`，只填实测单元格。经 Java 入口的结果须写明 `OVERLOADED` 拐点。

## 验收提醒

- 整阶段目标含错误率 &lt; 1% 与无持续泄漏，**须有实测报告**后才算达成。
- `results-20260728.md` 的 500 并发是 **绕过 Java 的引擎侧短跑**，不是 Admin 入口容量。
- 本脚手架本身不构成「已通过 500 并发」产品证据。
