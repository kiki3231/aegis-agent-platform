# Maven protobuf 插件在中文路径下失败

## 现象

`mvn compile` 时 protobuf-maven-plugin 报错：

```
Could not make proto path relative: E:\???????\???\project2-agent\agent-admin\..\proto\agent.proto: No such file or directory
```

## 原因

Windows 下项目路径含中文时，protoc 通过 Maven 插件调用会路径乱码。

## 当前方案

Java / Go gRPC 代码均为**预生成后提交**：

```
agent-admin/src/main/java/com/agentplatform/admin/grpc/
agent-engine/api/agentpb/
```

`pom.xml` 中已移除 protobuf-maven-plugin，直接 `mvn compile` 即可。

**漂移防护：** CI job `Proto Drift` 在 Ubuntu 容器内按固定版本重新生成，并对上述目录 `git diff --cached --exit-code`。改了 `proto/agent.proto` 却漏提交任一侧，CI 会红。

## 本地重新生成

优先在 **ASCII 路径** 或 GitHub Actions 中生成。项目根目录：

```bash
# 版本须与仓库产物一致：protoc 29.3 / protoc-gen-go v1.36.11 / protoc-gen-go-grpc v1.6.2 / protoc-gen-grpc-java 1.64.1
export PROTOC_GEN_GRPC_JAVA=/path/to/protoc-gen-grpc-java
make proto          # proto-go + proto-java
make proto-java     # 仅 Java
```

Windows PowerShell（路径请改成实际仓库根；中文路径下仍可能失败）：

```powershell
$protoRoot = "e:\工作相关\项目\project1-agent\proto"
$outRoot = "e:\工作相关\项目\project1-agent\agent-admin\src\main\java"
# 需先下载 protoc-gen-grpc-java，或让 Maven 解析依赖后从 .m2 取
protoc --proto_path=$protoRoot `
  --java_out=$outRoot `
  --grpc-java_out=$outRoot `
  --plugin=protoc-gen-grpc-java="$env:USERPROFILE\.m2\repository\io\grpc\protoc-gen-grpc-java\1.64.1\protoc-gen-grpc-java-1.64.1-windows-x86_64.exe" `
  "$protoRoot\agent.proto"
```

若 `.m2` 中无 grpc 插件，从 [grpc-java releases](https://github.com/grpc/grpc-java/releases) 下载 `protoc-gen-grpc-java` 对应平台二进制。
