GO ?= go
VERSION ?= $(shell git describe --always --dirty 2>/dev/null || echo dev)
FLAGS = -trimpath -ldflags "-s -w -X github.com/lakkiy/oi/internal/cli.version=$(VERSION)"
TARGETS = darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/amd64

.PHONY: help build run install fmt fmt-check vet test check race bench cover vuln size clean build-all
help:
	@echo 'build run install | fmt vet test check race bench cover vuln | build-all size clean'

build:
	$(GO) build $(FLAGS) -o bin/oi ./cmd/oi

run:
	$(GO) run ./cmd/oi $(ARGS)

install:
	$(GO) install $(FLAGS) ./cmd/oi

fmt:
	goimports -w cmd internal

fmt-check:
	@dirty=$$(goimports -l cmd internal) || exit 1; \
	if [ -n "$$dirty" ]; then echo "$$dirty"; echo "Run make fmt"; exit 1; fi

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

check: fmt-check vet test

race:
	$(GO) test -race ./...

bench:
	$(GO) test -run '^$$' -bench . -benchmem ./...

cover:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out

# Source analysis currently rejects Go 1.28 RC syntax in the standard library.
vuln: build
	govulncheck -mode=binary bin/oi

size: build
	@wc -c bin/oi

build-all:
	@set -e; for target in $(TARGETS); do \
	  os=$${target%/*}; arch=$${target#*/}; ext=""; \
	  if [ "$$os" = windows ]; then ext=.exe; fi; \
	  echo "$$target"; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build $(FLAGS) -o dist/oi-$$os-$$arch$$ext ./cmd/oi; \
	done

clean:
	rm -rf bin dist coverage.out
