# Maven protobuf 插件在中文路径下失败

## 现象

`mvn compile` 时 protobuf-maven-plugin 报错：

```
Could not make proto path relative: E:\???????\???\project2-agent\agent-admin\..\proto\agent.proto: No such file or directory
```

## 原因

Windows 下项目路径含中文时，protoc 通过 Maven 插件调用会路径乱码。

## 当前方案

Java gRPC 代码已**预生成**并提交在：

```
agent-admin/src/main/java/com/agentplatform/admin/grpc/
```

`pom.xml` 中已移除 protobuf-maven-plugin，直接 `mvn compile` 即可。

## 修改 proto 后重新生成

在项目根目录 PowerShell（UTF-8）执行：

```powershell
$protoRoot = "e:\工作相关\项目\project2-agent\proto"
$outRoot = "e:\工作相关\项目\project2-agent\agent-admin\src\main\java"
# 需先下载 protoc-gen-grpc-java 到本地，或让 Maven 下载一次后从 .m2 取
protoc --proto_path=$protoRoot `
  --java_out=$outRoot `
  --grpc-java_out=$outRoot `
  --plugin=protoc-gen-grpc-java="$env:USERPROFILE\.m2\repository\io\grpc\protoc-gen-grpc-java\1.64.1\protoc-gen-grpc-java-1.64.1-windows-x86_64.exe" `
  "$protoRoot\agent.proto"
```

若 `.m2` 中无 grpc 插件，先执行一次（会失败但会下载依赖）：

```powershell
cd agent-admin
mvn dependency:resolve
```

或从 [grpc-java releases](https://github.com/grpc/grpc-java/releases) 下载 `protoc-gen-grpc-java` 对应平台二进制。
