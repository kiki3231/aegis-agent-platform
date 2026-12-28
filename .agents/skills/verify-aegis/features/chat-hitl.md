# 对话、恢复与人工确认

## Sub-features

计算器工具、SSE 流、终态重放、按序号续传、人工批准与拒绝、超时、上游截断与错误、取消运行。

## How to get to it (user POV)

打开“对话调试”，选择已发布 Agent 并发送消息。事件时间线展示工具调用与结果，危险工具出现确认操作，运行中可取消。在高级参数中设置 requestId、sessionId 与 resumeFromSeq 复现续传。

## Driving it with HTTP driver

```powershell
python scripts/verification/drive.py --state $state --feature chat_replay --feature confirmation --feature failures_cancel
```

计算器必须实际产生 42，答案引用工具观察。重放答案一致，返回序号严格大于 cutoff，messages 不重复。确认前必须已收到 session 元数据。拒绝及超时不执行工具，批准后的私网 fixture 地址仍应被 SSRF 防护拒绝。截断与上游错误产生 error 且没有 done，收到慢流 token 后取消应结束为 error。

同一 session 和 requestId 从序号 0 重试时必须完整重放原事件，run 与答案保持一致，messages 总数、user 数与 assistant 数均不增加。首次用原消息且省略 runId，模拟首帧丢失后仅凭 requestId 找回运行。第二次携带 runId 并修改消息，原请求文本保持首次写入值。之后发送新的请求，核对真实模型 HTTP 请求只含一次原用户消息，并完整保留历史 assistant tool_calls、对应 tool 结果和最终回答。

## Gotchas

fixture 私网地址用于证明网络安全防护仍生效，不代表外部写入工具成功。确认后的 `side_effects` 必须为零。resume cutoff 已越过 DONE 时允许无新业务事件，不能为了历史补偿重复推送旧序号。历史物化要按权威 run 身份幂等。
