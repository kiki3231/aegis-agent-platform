# Windows 下可用 make（Git Bash / scoop 安装的 make），或直接复制命令手动执行

PROTO_DIR := proto
GO_OUT := agent-engine/api

.PHONY: engine admin ingest proto-go
engine:
	cd agent-engine && go run ./cmd

admin:
	cd agent-admin && mvn spring-boot:run

ingest:
	cd agent-ingest && go run ./cmd

proto-go:
	protoc --proto_path=$(PROTO_DIR) \
		--go_out=$(GO_OUT) --go_opt=paths=source_relative --go_opt=Magent.proto=github.com/agent-platform/agent-engine/api/agentpb \
		--go-grpc_out=$(GO_OUT) --go-grpc_opt=paths=source_relative --go-grpc_opt=Magent.proto=github.com/agent-platform/agent-engine/api/agentpb \
		$(PROTO_DIR)/agent.proto

.PHONY: up
up:
	docker compose -f deploy/docker-compose.yml up -d

.PHONY: down
down:
	docker compose -f deploy/docker-compose.yml down

.PHONY: test test-go test-java test-integration verify
test: test-go test-java

test-go:
	cd agent-engine && go test ./...
	cd agent-ingest && go test ./...

test-java:
	cd agent-admin && mvn --batch-mode --no-transfer-progress test

# Postgres Testcontainers 等；需本机 Docker。默认 CI 不跑。
test-integration:
	cd agent-engine && go test -tags=integration ./internal/runstore/ -count=1 -v

verify:
	cd agent-engine && gofmt -l . && go vet ./... && go test ./...
	cd agent-ingest && gofmt -l . && go vet ./... && go test ./...
	cd agent-admin && mvn --batch-mode --no-transfer-progress verify
	docker compose -f deploy/docker-compose.yml config --quiet
