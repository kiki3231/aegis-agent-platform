# ADR 0001：保留并工程化自研 ReAct

- **状态：** Accepted  
- **日期：** 2026-07-29（阶段 9 文档化；实现贯穿阶段 1–2、7）  
- **关联：** 阶段 1 显式步骤机；阶段 2 检查点映射；阶段 7 Supervisor 单层委派

## Context

需要可恢复、可审计的 Agent 执行控制面。可选路径包括：

1. 引入外部工作流 / Agent 框架（托管图编排、黑盒重试）
2. 纯提示词循环，无显式步骤与检查点
3. **保留仓库已有自研 ReAct**，补齐状态机、租约、检查点与工具审计

岗位叙事与可靠性验收要求：**步骤可观测、可从安全点恢复、工具结果可对账**。外部框架会削弱对 lease / UNKNOWN / 委派边界的控制，且与「执行控制面」目标不符。

## Decision

**保留自研 ReAct 执行器**，并工程化为显式步骤驱动：

- 步骤：`StepCallLLM` / `StepExecTools` / `StepConverge` / `StepDone`
- 与检查点边界对齐：`pre_llm` / `post_llm` / `pre_tool` / `post_tool`
- 保留循环检测、上下文压缩、工具并发与级联取消
- Supervisor 通过 `delegate_to_*` 单层委派；Worker 侧 `allowDelegate=false`，**禁止再委派**

不引入外部工作流引擎作为执行内核。

## Consequences

### 正面

- 恢复、fencing、审计状态机与步骤边界同库可控
- 面试可讲清「为什么能恢复 / 为什么 UNKNOWN 不盲重试 / 为什么 Worker 不能套娃」
- 与 at-least-once（ADR 0002）自然契合：安全点允许重做

### 负面 / 成本

- 需自维护步骤机与测试面（非框架开箱能力）
- 不自动获得框架生态中的可视化编排器
- 真实模型 E2E 仍依赖环境，不因「有 ReAct」自动达标

### 验证锚点

- `agent-engine/internal/agent` 步骤与委派测试
- `docs/reports/stage-2-baseline.md`、`stage-7-baseline.md`
- 演示：`docs/demos/stage-7-supervisor.md`
