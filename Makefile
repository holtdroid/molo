GO      ?= go
CARGO   ?= cargo
BUN     ?= bun
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
LINK_TARGET := $(CURDIR)/link/target

.PHONY: all build web web-dev storybook build-storybook device-screen openapi sqlc check test lint fmt dev work image e2e clean link link-check

all: build

node_modules: package.json web/package.json web/vendor/device-screen/package.json bun.lock
	$(BUN) install --frozen-lockfile && touch node_modules

web: node_modules
	$(BUN) run --cwd web build

web-dev: node_modules
	$(BUN) run --cwd web dev

storybook: node_modules
	$(BUN) run --cwd web storybook

build-storybook: node_modules
	$(BUN) run --cwd web build-storybook

build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/molo ./cmd/molo

device-screen:
	GO=$(GO) sh scripts/device-screen.sh

openapi: node_modules
	$(GO) run ./cmd/molo openapi > web/openapi.json
	$(BUN) run --cwd web openapi

sqlc:
	cd internal/db && sqlc generate

test: node_modules
	$(GO) test -race ./...
	cd web && $(BUN) test

lint: node_modules
	golangci-lint run --build-tags e2e ./...
	$(BUN) run typecheck
	$(BUN) run lint
	$(BUN) run fmt:check

fmt: node_modules
	golangci-lint fmt ./...
	$(BUN) run fmt

check: device-screen openapi sqlc lint test build build-storybook
	git diff --exit-code -- web/openapi.json web/src/api/schema.d.ts internal/db web/vendor
	test -z "$$(git ls-files --others --exclude-standard -- web/vendor)"

link:
	cd link && $(CARGO) build --release --locked --target-dir $(LINK_TARGET)

link-check:
	cd link && $(CARGO) fmt --check
	cd link && $(CARGO) clippy --locked --all-targets --target-dir $(LINK_TARGET) -- -D warnings
	cd link && $(CARGO) test --locked --target-dir $(LINK_TARGET)
	cd link && $(CARGO) build --locked --target-dir $(LINK_TARGET)
	MOLO_LINK_BIN=$(LINK_TARGET)/debug/molo-link $(GO) test -race -count=1 -run Sidecars ./internal/link

dev:
	$(GO) run ./cmd/molo dev --log-format text

work:
	test -f go.work || $(GO) work init . ../holtdroid

e2e:
	scripts/e2e-lima.sh

image:
	docker build -f images/Dockerfile --build-arg VERSION=$(VERSION) -t molo:dev .

clean:
	rm -rf bin web/dist link/target
