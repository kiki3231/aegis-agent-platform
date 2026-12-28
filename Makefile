# Windows 下可用 make（Git Bash / scoop 安装的 make），或直接复制命令手动执行
# proto 生成：Windows 中文路径下本机 protoc 常失败，以 CI proto-check 为准（见 tips/maven-proto.md）

PROTO_DIR := proto
GO_OUT := agent-engine/api
JAVA_PROTO_OUT := agent-admin/src/main/java
PROTOC ?= protoc
# CI 注入绝对路径；本地需指向 protoc-gen-grpc-java 可执行文件
PROTOC_GEN_GRPC_JAVA ?=

.PHONY: engine admin ingest console proto proto-go proto-java
engine:
	cd agent-engine && go run ./cmd

admin:
	cd agent-admin && mvn spring-boot:run

ingest:
	cd agent-ingest && go run ./cmd

console:
	cd agent-console && npm run build

proto: proto-go proto-java

proto-go:
	$(PROTOC) --proto_path=$(PROTO_DIR) \
		--go_out=$(GO_OUT) --go_opt=paths=source_relative --go_opt=Magent.proto=github.com/agent-platform/agent-engine/api/agentpb \
		--go-grpc_out=$(GO_OUT) --go-grpc_opt=paths=source_relative --go-grpc_opt=Magent.proto=github.com/agent-platform/agent-engine/api/agentpb \
		$(PROTO_DIR)/agent.proto

proto-java:
ifndef PROTOC_GEN_GRPC_JAVA
	$(error PROTOC_GEN_GRPC_JAVA 未设置。CI 会注入；本地说明见 tips/maven-proto.md)
endif
	$(PROTOC) --proto_path=$(PROTO_DIR) \
		--java_out=$(JAVA_PROTO_OUT) \
		--grpc-java_out=$(JAVA_PROTO_OUT) \
		--plugin=protoc-gen-grpc-java=$(PROTOC_GEN_GRPC_JAVA) \
		$(PROTO_DIR)/agent.proto

.PHONY: up
up:
	docker compose -f deploy/docker-compose.yml up -d

.PHONY: down
down:
	docker compose -f deploy/docker-compose.yml down

.PHONY: test test-go test-java test-console test-integration verify security
test: test-go test-java test-console

test-go:
	cd agent-engine && go test ./...
	cd agent-ingest && go test ./...

test-java:
	cd agent-admin && mvn --batch-mode --no-transfer-progress test

test-console:
	cd agent-console && npm ci && npm test && npm run build

# 需 Docker 与专用 pgvector 验证库，环境变量见项目验证技能。
test-integration:
	cd agent-engine && go test -race -tags=integration ./cmd/ ./internal/runstore/ ./internal/rag/ -count=1 -v
	cd agent-ingest && go test -race -tags=integration ./cmd/ ./internal/store/ -count=1 -v

verify:
	python -m unittest discover -s scripts/verification -p 'test_*.py' -v
	python -m compileall -q scripts/verification
	python -m unittest discover -s agent-admin/tools -p 'test_*.py' -v
	cd agent-console && npm ci && npm test && npm run build
	cd agent-engine && test -z "$$(gofmt -l .)" && go vet ./... && go test -race -count=1 ./...
	cd agent-ingest && test -z "$$(gofmt -l .)" && go vet ./... && go test -race -count=1 ./...
	cd agent-admin && mvn --batch-mode --no-transfer-progress verify
	docker compose -f deploy/docker-compose.yml config --quiet

security:
	cd agent-engine && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
	cd agent-ingest && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
	cd agent-console && npm audit --registry=https://registry.npmjs.org
	python -m unittest discover -s agent-admin/tools -p 'test_*.py' -v
	cd agent-admin && mvn --batch-mode --no-transfer-progress org.apache.maven.plugins:maven-dependency-plugin:3.11.0:list -DincludeScope=runtime -DappendOutput=false -DoutputFile=target/runtime-dependencies.txt
	python agent-admin/tools/audit_runtime_dependencies.py --runtime-list agent-admin/target/runtime-dependencies.txt --report-dir artifacts/admin-dependencies/gate
