APP     := medcare
VERSION ?= $(shell cat VERSION 2>/dev/null || echo 0.1.0)
GO      ?= go
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: help build build-linux run test vet fmt web dist clean smoke acceptance

help:
	@echo "make build        本地编译（CGO_ENABLED=0）"
	@echo "make build-linux  交叉编译 linux/amd64 + arm64"
	@echo "make web          构建前端到 web/dist"
	@echo "make dist         前端 + 后端，产物可直接运行"
	@echo "make run          编译并启动"
	@echo "make test         跑全部测试"
	@echo "make vet / fmt    静态检查 / 格式化"
	@echo "make smoke        端到端冒烟（临时目录 + 临时端口）"
	@echo "make acceptance   完整业务验收（建药→入库→计划→打卡→撤销→通知→统计→备份）"

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(APP) ./cmd/medcare

dist: web build
	@echo "✓ 构建完成：bin/$(APP) + web/dist"

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(APP)-linux-amd64 ./cmd/medcare
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(APP)-linux-arm64 ./cmd/medcare
	@ls -lh bin/

run: build
	./bin/$(APP) -data-dir ./data -web-dir ./web/dist

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

web:
	cd web && npm ci && npm run build

smoke: build
	bash scripts/smoke.sh

acceptance: build
	bash scripts/acceptance.sh

clean:
	rm -rf bin web/dist
