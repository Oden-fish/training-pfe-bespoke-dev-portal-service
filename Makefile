# 共通のターゲット(training-pfe-workshop の開発環境ガイド 3.4)。
# CI(GitHub Actions と Tekton)も、このターゲットを呼ぶだけにする。
SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

APP_NAME := bespoke-dev-portal-service

# イメージの push 先(例: docker.io/<namespace>)。空のときは push せず、ローカルの Docker にだけ作る
REGISTRY ?=
IMAGE_TAG ?= sha-$(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

# 開発ツール。バージョンは training-pfe-workshop の versions.env に合わせる
LOCALBIN := $(CURDIR)/bin
GOLANGCI_LINT_VERSION := v2.15.0
KO_VERSION := v0.19.1
GOLANGCI_LINT := $(LOCALBIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)
KO := $(LOCALBIN)/ko-$(KO_VERSION)

##@ ビルドとテスト

.PHONY: help
help: ## ターゲットの一覧を表示する
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z0-9_-]+:.*##/ { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n%s\n", substr($$0, 5) }' $(MAKEFILE_LIST)

.PHONY: build
build: ## コンパイル(bin/ に実行ファイルを作る)
	mkdir -p $(LOCALBIN)
	go build -trimpath -o $(LOCALBIN)/ ./cmd/...

.PHONY: test
test: ## 単体テスト
	go test -cover ./...

.PHONY: lint
lint: $(GOLANGCI_LINT) ## 静的解析とフォーマットのチェック(go vet、golangci-lint)
	go vet ./...
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) fmt --diff ./...

.PHONY: fmt
fmt: $(GOLANGCI_LINT) ## フォーマットの自動修正(gofmt、goimports)
	$(GOLANGCI_LINT) fmt ./...

.PHONY: run
run: ## アプリをローカルで起動する(http://localhost:8084。ソースを変えたら起動し直す)
	go run ./cmd/$(APP_NAME)

.PHONY: image
image: $(KO) ## コンテナイメージを作る(ko)。REGISTRY を指定すると push する
ifeq ($(strip $(REGISTRY)),)
	$(KO) build --local --base-import-paths --tags $(IMAGE_TAG) ./cmd/$(APP_NAME)
else
	KO_DOCKER_REPO=$(REGISTRY) $(KO) build --base-import-paths --tags $(IMAGE_TAG) ./cmd/$(APP_NAME)
endif

.PHONY: clean
clean: ## ビルドの成果物と開発ツールを消す
	rm -rf $(LOCALBIN)

$(GOLANGCI_LINT):
	mkdir -p $(LOCALBIN)
	GOBIN=$(LOCALBIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(LOCALBIN)/golangci-lint $@

$(KO):
	mkdir -p $(LOCALBIN)
	GOBIN=$(LOCALBIN) go install github.com/google/ko@$(KO_VERSION)
	mv $(LOCALBIN)/ko $@
