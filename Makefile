GO      ?= go
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build openapi sqlc check test lint fmt dev clean

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/molo ./cmd/molo

openapi:
	$(GO) run ./cmd/molo openapi > web/openapi.json

sqlc:
	cd internal/db && sqlc generate

test:
	$(GO) test -race ./...

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

check: openapi sqlc lint test build
	git diff --exit-code -- web/openapi.json internal/db

dev:
	$(GO) run ./cmd/molo dev --log-format text

clean:
	rm -rf bin
