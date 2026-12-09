# GoBigO Makefile
# Common interface for local development and CI.

.DEFAULT_GOAL := help

BIN_DIR := bin
BIN     := $(BIN_DIR)/gobigo

# Development version. Development builds report "dev"; release builds
# override VERSION at link time (see the build target).
VERSION ?= dev

# Pinned tool versions. goldmark-lint matches the established convention;
# golangci-lint and gosec reuse the versions verified in the sibling
# GossipGrid toolchain.
GOLDMARK_LINT_VERSION := v0.6.3
GOLANGCI_LINT_VERSION := v2.15.0
GOSEC_VERSION         := v2.30.0

MD_LINT_CONFIG := .markdownlint-cli2.yml

# Each target that requires an external tool checks for its presence and
# prints an actionable install message if the binary is not on PATH.
# These checks do NOT auto-install.
define check_tool
	@command -v $(1) >/dev/null 2>&1 || { \
		echo "Error: $(1) is not installed or not on PATH."; \
		echo "Install: $(2)"; \
		exit 1; \
	}
endef

.PHONY: help install-tools qa lint lint-go docs-lint docs-fix-preview whitespace-check \
	fmt fmt-check vet security test test-race test-cover build clean

help: ## Show available targets
	@awk 'BEGIN{FS="##"} /^[a-zA-Z0-9_-]+:.*## /{split($$1, target, ":"); printf "  \033[36m%-22s\033[0m %s\n", target[1], $$2}' $(MAKEFILE_LIST)

# Explicit, opt-in installation of the pinned QA tools. The versions come
# solely from the variables above, so CI pipelines and local installs always
# use the same tool versions. `qa` never installs tools automatically; its
# check_tool gates only report what is missing.
install-tools: ## Install the pinned QA tools (goldmark-lint, golangci-lint, gosec)
	go install github.com/mrueg/goldmark-lint/cmd/goldmark-lint@$(GOLDMARK_LINT_VERSION)
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION)

# `qa` is validation-only: it verifies formatting, static analysis, Go and
# Markdown linting, security scanning, tests (with race detection), and
# whitespace, and it never formats, repairs, annotates, or otherwise modifies
# repository source files. `lint` runs both linters, so `qa` lists it once
# instead of repeating its dependencies.
qa: fmt-check vet lint security test-race whitespace-check ## Run all QA checks without modifying files
	@echo "GoBigO QA passed."

lint: lint-go docs-lint ## Run golangci-lint and the Markdown linter

lint-go: ## Run golangci-lint (fails on findings)
	$(call check_tool,golangci-lint,make install-tools)
	golangci-lint run ./...

docs-lint: ## Lint Markdown documents
	$(call check_tool,goldmark-lint,make install-tools)
	goldmark-lint --no-cache --config $(MD_LINT_CONFIG) '**/*.md'

docs-fix-preview: ## Preview Markdown corrections without modifying files
	$(call check_tool,goldmark-lint,make install-tools)
	goldmark-lint --no-cache --fix-dry-run --config $(MD_LINT_CONFIG) '**/*.md'

whitespace-check: ## Validate whitespace in staged, unstaged, and new nonignored files
	git diff --check
	git diff --cached --check
	@tmp_dir=$$(mktemp -d) || exit 1; \
	trap 'rm -rf "$$tmp_dir"' EXIT; \
	mkdir "$$tmp_dir/objects" || exit 1; \
	export GIT_INDEX_FILE="$$tmp_dir/index" \
		GIT_OBJECT_DIRECTORY="$$tmp_dir/objects" \
		GIT_ALTERNATE_OBJECT_DIRECTORIES="$$(git rev-parse --path-format=absolute --git-path objects)"; \
	git read-tree HEAD && git add -A && git diff --cached --check

fmt: ## Format Go sources (modifies files)
	gofmt -s -w .

fmt-check: ## Verify Go formatting without modifying files (fails on diffs or gofmt errors)
	$(call check_tool,gofmt,the Go toolchain from https://go.dev/dl/ (gofmt ships with Go))
	@files=$$(gofmt -s -l .); rc=$$?; \
	if [ "$$rc" -ne 0 ]; then \
		echo "Error: gofmt failed with exit status $$rc; see its diagnostics above."; \
		echo "Malformed Go source cannot be format-checked."; \
		exit 1; \
	fi; \
	if [ -n "$$files" ]; then \
		echo "The following files are not gofmt-formatted:"; \
		printf '%s\n' "$$files"; \
		echo "Run 'make fmt' to fix."; \
		exit 1; \
	fi

vet: ## Run go vet static analysis
	go vet ./...

security: ## Run gosec security scan (fails on actionable findings)
	$(call check_tool,gosec,make install-tools)
	gosec ./...

test: ## Run Go unit tests
	go test ./...

test-race: ## Run Go tests with race detection
	go test -race ./...

test-cover: ## Measure Go test coverage (writes coverage.out)
	go test -covermode=atomic -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

build: ## Build the gobigo executable into ./bin
	@mkdir -p $(BIN_DIR)
	go build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/gobigo

clean: ## Remove generated build artifacts
	rm -rf $(BIN_DIR) coverage.out coverage.html
