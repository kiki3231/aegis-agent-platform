# Grafana / Tempo（阶段 4 观测闭环）

> 目标：在 Grafana 用 **Prometheus 延迟/错误率** + **Tempo 按 `run.id` 展开 `agent.run → llm.call / tool.call`**，定位一次完整 Agent 调用的延迟与错误来源。  
> **不宣称** 未实测的 30s RTO / 500 并发；本地联调一次成功/一次失败调用即可作为验收证据。

## 自动 provisioning

Compose 已挂载：

- 数据源：`provisioning/datasources/`（Prometheus + Tempo）
- 仪表盘：`aegis-agent-engine.json` → 文件夹 **Aegis**

打开 http://localhost:3000（默认 `admin`/`admin`）即可看到面板。

## 链路：一次调用怎么查

1. 发起一次 Chat，记下响应/日志中的 `run_id`。
2. Grafana → Explore → **Tempo**，TraceQL：

```text
{name="agent.run" && span.run.id="<run_id>"}
```

或先查最近：

```text
{name="agent.run"}
```

3. 打开 trace：父 span `agent.run`，子 span `llm.call` / `tool.call`；失败时子 span Status=Error（属性已脱敏，无 API Key / Token / 工具参数原文）。

## 面板含义

| 面板 | 用途 |
| --- | --- |
| Agent run duration p95 | 整次调用延迟 |
| First event latency p95 | 首事件延迟 |
| LLM / Tool rate + duration | 错误来源与慢点 |
| Tool success rate | 工具成功率 |
| Token / ReAct iterations | 用量与迭代 |

## Compose 依赖

- `tempo`（3200 UI/API，4317 OTLP）
- `otel-collector`（4317/4318 收 Engine 导出，转发 Tempo）
- Engine：`OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector:4317`

## 仍未宣称

- 全量 EvalOps / 压测基线
- DNS rebinding 以外的安全加固
- kill owner 30s RTO 端到端计时
