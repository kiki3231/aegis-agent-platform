# etcd 工具注册中心

## 作用

Java 管理后台注册 HTTP 远程工具时，同时写入 PostgreSQL `tools` 表和 etcd `/agent-platform/tools/{name}`。
Go 引擎 watch etcd，**无需重启**即可发现新工具（目标 < 3s）。

## 依赖

需 Docker Compose 中 etcd 服务运行（`localhost:2379`）。

## etcd 不可用时的降级

引擎启动日志会出现 `etcd_watcher_skip`，此时仅**内置工具**（calculator、http_request）可用。
修复 etcd 后重启引擎即可恢复动态发现。

## Java 侧注册工具 API

```powershell
curl -X POST http://localhost:8080/api/v1/tools -H "Content-Type: application/json" -d "{
  \"name\": \"my_remote_tool\",
  \"description\": \"远程示例工具\",
  \"type\": \"http\",
  \"endpoint\": \"http://your-service/invoke\",
  \"schema\": {\"type\":\"object\",\"properties\":{\"q\":{\"type\":\"string\"}},\"required\":[\"q\"]},
  \"timeoutMs\": 10000,
  \"readOnly\": true
}"
```

注册后把该工具 ID 加入 Agent 的 `toolIds` 并发布版本。

## 排查

```powershell
docker exec ap-etcd etcdctl get --prefix /agent-platform/tools/
```
