BINARY ?= ./bin/fanout
CURB_VERSION ?= v0.1.3
CURB ?= $(shell command -v curb 2>/dev/null || echo "go run github.com/taylortyler-1/curb@$(CURB_VERSION)")
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@latest
GOLANGCI_LINT ?= golangci-lint

.DEFAULT_GOAL := help

.PHONY: help build completions vet curb lint fmt test vuln check-fast check clean

help: ## Show available make targets
	@awk 'BEGIN {FS = ":.*##"; printf "Usage:\n  make <target>\n\nTargets:\n"} /^[a-zA-Z0-9_-]+:.*?##/ { printf "  %-14s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## Build the fanout binary
	go build -o $(BINARY) ./cmd/fanout

completions: ## Generate bash, zsh, and fish shell completions
	sh scripts/completions.sh

vet: ## Run go vet across all packages
	go vet ./...

curb: ## Validate curb.yaml and run curb architecture checks
	$(CURB) validate
	$(CURB) check

lint: ## Run golangci-lint across all packages
	$(GOLANGCI_LINT) run ./...

fmt: ## Check Go formatting with golangci-lint fmt
	$(GOLANGCI_LINT) fmt --diff

test: ## Run unit tests with the race detector
	go test -race -cover ./...

vuln: ## Run govulncheck vulnerability scan
	$(GOVULNCHECK) ./...

check-fast: curb vet lint fmt test ## Run fast local checks (curb, vet, lint, fmt, test)

check: check-fast vuln ## Run full CI-equivalent check suite

clean: ## Remove built binaries and generated artifacts
	rm -rf bin dist completions
