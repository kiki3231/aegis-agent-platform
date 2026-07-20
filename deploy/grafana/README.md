# Grafana 仪表盘（阶段 4 第二批骨架）

> 不宣称已完成「定位一次完整 Agent 调用延迟与错误来源」的闭环验收；需手动导入并接上 Prometheus。

## 导入

1. Grafana → Dashboards → Import
2. 上传 `aegis-agent-engine.json`
3. 选择 Prometheus 数据源

## 面板

- Agent / LLM / Tool 调用速率（按 result）
- 四级限流拒绝（按 dimension）
- 事件队列丢弃与慢消费者

## 未做

- OTel Collector → Tempo/Jaeger 链路可视化
- 首事件延迟直方图与 Grafana 关联
- 自动 provisioning
