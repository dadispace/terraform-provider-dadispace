GO ?= go
TF_ACC_TIMEOUT ?= 120m

default: fmt test build generate

build:
	$(GO) build -trimpath ./...

install: build
	$(GO) install -trimpath .

fmt:
	$(GO) fmt ./...

lint:
	golangci-lint run

generate:
	cd tools && GOWORK=off $(GO) generate -tags=generate ./...

generated-check:
	git diff --exit-code -- docs examples
	test -z "$$(git ls-files --others --exclude-standard -- docs examples)"

test:
	$(GO) test -race -coverprofile=coverage.out -timeout=5m ./...

testacc:
	TF_ACC=1 $(GO) test -v -cover -timeout=$(TF_ACC_TIMEOUT) ./internal/provider/...

release-check:
	goreleaser release --snapshot --clean

.PHONY: default build install fmt lint generate generated-check test testacc release-check
