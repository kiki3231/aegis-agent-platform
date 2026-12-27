# Redis 不可用时关闭请求准入

## 运行方式

只使用本轮隔离栈生成的绝对 `state.json` 路径，先确认栈处于 ready 状态。

```powershell
python scripts/verification/redis_probe.py --state $state
if ($LASTEXITCODE -ne 0) { throw 'Redis failure probe failed' }
```

脚本使用 canonical `load_state` 检查资源命名，在操作前核对 `aegis.verify.id` 标签，并按同一不可变容器 ID 执行 pause/unpause。不会 stop/start Redis，也不会读取用户原有部署或生产数据。暂停保留 Redis 进程和数据。

## 验收条件

通过公开 Admin API 登录、创建隔离 Agent。暂停 Redis 后发起唯一 requestId 的请求，必须收到 `REDIS_UNAVAILABLE`，不能出现 token、工具或 done 事件。夹具不能收到对应 LLM 请求，数据库只读查询必须证明持久 run 数为零。

无论聊天检查失败还是 pause 命令已生效后报错，都在 finally 内恢复同一 Redis 容器。恢复后有界等待 PONG，新请求必须正常完成。等待 Docker health 恢复后执行完整 Doctor，Doctor 失败仍判失败。恢复期间及 Doctor 后再次证明旧请求未执行，也未创建持久 run。

每次 Drive 目录中的 `redis-failclosed.json` 保存 commit、stack ID、Redis ID、恢复状态与断言结果，`actions.json` 和 `results.json` 保留用户动作。失败返回非零，保留证据。恢复失败必须人工检查本轮容器，不能转向用户资源。

## 自动回归

```powershell
python -m unittest discover -s scripts/verification -p 'test_redis_probe.py' -v
python -m unittest discover -s scripts/verification -p 'test_*.py' -v
```

Mock 合同覆盖正常恢复、聊天异常、pause 已生效但命令超时、所有权拒绝和 Doctor 失败。真实故障验收需要运行上面的隔离栈脚本，mock 结果不能替代真实运行。该流程只证明本机隔离环境的故障行为，不证明生产 SLA。
