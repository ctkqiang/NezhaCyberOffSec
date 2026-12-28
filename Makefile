# NezhaOffSec 构建入口
# 常用: make build | make test | make run | make web | make proto | make help

BIN_DIR  ?= bin
GO       ?= go
NPM      ?= npm

# cmd/ 与 internal/ 下的全部 Go 源文件（含 buf 生成的 pb 代码），作为构建依赖
GO_SOURCES := $(shell find cmd internal -name '*.go' -type f)

# web/dist 内嵌产物（go:embed），变更后必须触发二进制重建
WEB_DIST := $(shell find web/dist -type f 2>/dev/null)

.PHONY: all build engine replay web web-dev proto test vet fmt tidy run run-replay clean help

all: build ## 构建全部（别名）

build: $(BIN_DIR)/engine $(BIN_DIR)/replay ## 构建 engine 与 replay 两个二进制到 bin/

$(BIN_DIR)/engine: $(GO_SOURCES) $(WEB_DIST) go.mod go.sum
	@mkdir -p $(BIN_DIR)
	$(GO) build -o $@ ./cmd/engine

$(BIN_DIR)/replay: $(GO_SOURCES) go.mod go.sum
	@mkdir -p $(BIN_DIR)
	$(GO) build -o $@ ./cmd/replay

engine: $(BIN_DIR)/engine ## 仅构建 engine

replay: $(BIN_DIR)/replay ## 仅构建 replay

web/node_modules: web/package-lock.json
	cd web && $(NPM) ci

web: web/node_modules ## 构建前端（vite build + 清理生成器标记，产物写入 web/dist）
	cd web && $(NPM) run build

web-dev: ## 启动前端开发服务器（代理 /api 到 127.0.0.1:8080）
	cd web && $(NPM) run dev

proto: ## 用 buf 重新生成 proto 代码（写入 internal/grpcapi/pb/）
	buf generate

test: ## 运行全部测试（与 README 验收一致：-race -count=1）
	$(GO) test -race -count=1 ./...

vet: ## 静态检查
	$(GO) vet ./...

fmt: ## 格式化 Go 源码
	gofmt -s -l -w $(GO_SOURCES)

tidy: ## 整理 go.mod / go.sum
	$(GO) mod tidy

run: $(BIN_DIR)/engine ## 运行 engine serve（追加参数用 ARGS，如 make run ARGS="--config config.yaml"）
	./$(BIN_DIR)/engine serve $(ARGS)

run-replay: $(BIN_DIR)/replay ## 运行 replay（追加参数用 ARGS，如 make run-replay ARGS="--compare http://127.0.0.1:8080 run-1"）
	./$(BIN_DIR)/replay $(ARGS)

clean: ## 删除 bin/（不触碰 web/dist，它是仓库内置产物）
	rm -rf $(BIN_DIR)

help: ## 显示帮助
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-12s %s\n", $$1, $$2}'
