GO_VERSION := go1.26.3
RULES := $(shell cat catalog.txt)
GUESTS := $(addsuffix /rule.wasm,$(addprefix rules/,$(RULES)))
VERSION ?= dev
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
BINARY ?= bin/flowcylint
.PHONY: registry all catalog guests runner helper lint test clean install
all: runner
ifeq ($(shell uname -s),Darwin)
all: helper
install: all
	python3 -B scripts/install.py
else
install:
	@echo "RxCode installation requires macOS." >&2; exit 1
endif
catalog:
	@if test -n "$$(git ls-files -- '*.wasm' website/public/registry/ website/out/)"; then echo "Generated registry files and WASM must stay out of Git"; exit 1; fi
	@test "$$(go env GOVERSION)" = "$(GO_VERSION)" || (echo "Use $(GO_VERSION)"; exit 1)
	@test "$$(for dir in rules/*/; do basename $$dir; done | LC_ALL=C sort)" = "$$(LC_ALL=C sort catalog.txt)" || (echo "catalog.txt must list each rule directory exactly once"; exit 1)
	@for id in $(RULES); do test -f rules/$$id/rule.yaml && test -f rules/$$id/options.schema.json || exit 1; done
guests: catalog $(GUESTS)
rules/%/rule.wasm: go.mod go.sum $(shell find sdk rules -name '*.go') Makefile
	GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w -buildid=" -o $@ ./rules/$*
registry: guests
	go run -mod=readonly ./cmd/flowcyregistry --version "$(VERSION)"
runner: guests
	go build -mod=readonly -trimpath -ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)" -o $(BINARY) ./cmd/flowcylint
helper:
	swift build --package-path helper -c release
	mkdir -p bin
	cp "$$(swift build --package-path helper -c release --show-bin-path)/flowcylint-swift" bin/
lint: runner
	"$(abspath $(BINARY))" check --project-only
test: guests
	go test ./...
clean:
	$(RM) $(GUESTS) bin/flowcylint bin/flowcylint-swift
