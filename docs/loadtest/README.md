# 压测脚手架（阶段 8）

从 **50 并发**阶梯起步。简历与对外材料**只写当次实测**；未跑满不得宣称 500 并发、检索 p95 或生产 Recall@5。

已有实测摘要（若存在）：见 `docs/loadtest/results-YYYYMMDD.md`（例如 `results-20260727.md`）。

## 工具

```text
agent-engine/cmd/loadtest
```

对 Engine gRPC `Chat` 发并发请求（默认 Mock/已配置的引擎地址），输出错误率与延迟分位。

## 用法

```powershell
# 需 Engine 已监听（示例端口按本机 .env / compose 调整）
cd agent-engine
go run ./cmd/loadtest -addr 127.0.0.1:50051 -concurrency 50 -requests 200

# 阶梯：50 -> 100（仍属脚手架；更高档位显式指定）
go run ./cmd/loadtest -addr 127.0.0.1:50051 -ladder 50,100 -requests 100
```

常用参数：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:50051` | Engine gRPC 地址 |
| `-concurrency` | `50` | 单档并发 |
| `-requests` | `200` | 每档总请求数 |
| `-ladder` | 空 | 逗号分隔并发档；非空时覆盖 `-concurrency` |
| `-timeout` | `60s` | 单请求超时 |
| `-out` | 空 | 将 JSON 摘要写入文件 |

## 结果模板

复制 `docs/loadtest/results-template.md` → `docs/loadtest/results-YYYYMMDD.md`，只填实测单元格。

## 验收提醒

- 整阶段目标含错误率 &lt; 1% 与无持续泄漏，**须有实测报告**后才算达成。
- 本脚手架本身不构成「已通过 500 并发」证据。
