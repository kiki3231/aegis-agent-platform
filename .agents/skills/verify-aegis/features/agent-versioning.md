# Agent 版本与发布

## Sub-features

创建、版本更新、并发分配版本、发布与单一生效版本。

## How to get to it (user POV)

登录 admin 后打开“Agent 管理”，创建 Agent、编辑配置、查看版本并发布。developer 可编辑，发布需要 ADMIN。

## Driving it with HTTP driver

```powershell
python scripts/verification/drive.py --state $state --feature agent_versioning
```

创建并发布版本 1，四个并发更新应产生版本 2 到 5，两个并发发布完成后仅有一个 published，且五个版本全部保留。

## Gotchas

并发结果中的最终 published 可以是两个提交版本中的任意一个，版本唯一与单 published 是必须保持的不变量。不能通过串行化验收请求掩盖真实并发缺陷。
