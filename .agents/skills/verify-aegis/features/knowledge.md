# 知识入库与检索

## Sub-features

创建知识库、上传 Markdown、异步切片与向量化、RAG 来源引用、同 externalId 文档更新。

## How to get to it (user POV)

打开“知识库 RAG”创建知识库并上传文档。等待文档为 done，再将知识库绑定到 Agent 并在“对话调试”中查询内容。

## Driving it with HTTP driver

```powershell
python scripts/verification/drive.py --state $state --feature knowledge
```

真实公开上传接口经过 Kafka、ingest、PostgreSQL 与 mock embedding。验证 done、持久向量、工具返回来源 `verification://source`。相同 externalId 再上传后必须复用文档 ID，切片内容为新一代且文档最终 done。

## Gotchas

HTTP 上传成功只表示任务已接受，不能替代 Kafka 消费及向量落库证明。mock embedding 仅验证管道及查询契约，不代表检索质量。旧代 embedding 不得覆盖新 chunk，另有真实 PG 并发合同覆盖。
