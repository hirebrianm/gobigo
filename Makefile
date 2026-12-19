# GoBigO Makefile
# Common interface for local development and CI.

.DEFAULT_GOAL := build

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

# Build both complexity targets with the installed toolchain and no module downloads.
OFFLINE_ENV := GOTOOLCHAIN=local GOWORK=off GOFLAGS=-mod=readonly GOPROXY=off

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
	fmt fmt-check vet security test test-race test-cover build clean complexity-check \
	complexity-report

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

# Both targets build a private binary so an installed or stale copy cannot affect
# the results. Capture nonzero check statuses inside "if" even under shell -e.
# CI logs the labeled status below because make returns its own code on failure.
complexity-check: ## Advisory: inventory this revision's own declarations with check
	@work=$$(mktemp -d "$${TMPDIR:-/tmp}/gobigo-complexity-check.XXXXXX") || { \
		echo "Error: could not create the private working directory for the self-check."; \
		exit 1; \
	}; \
	trap 'rm -rf "$$work"' EXIT; \
	echo "GoBigO advisory self-check: bare declaration inventory of ./..."; \
	echo "Advisory trial, not a gate: no budget is selected, so no policy is evaluated."; \
	echo "A bare check inventories declarations and certifies none of them; only a selected budget can."; \
	if ! $(OFFLINE_ENV) go build -o "$$work/gobigo" ./cmd/gobigo; then \
		echo "Error: the self-check build of ./cmd/gobigo failed; see its diagnostics above."; \
		exit 1; \
	fi; \
	if "$$work/gobigo" check ./...; then status=0; else status=$$?; fi; \
	case "$$status" in \
		0) echo "Advisory status 0: check passed for every evaluated declaration." ;; \
		2) echo "Advisory status 2: check proved a declaration exceeds its selected budget." ;; \
		3) echo "Advisory status 3: no budget was applied, so nothing was evaluated; every inventoried declaration is inconclusive." ;; \
		1) echo "Error: check failed (status 1); see its diagnostics above."; exit 1 ;; \
		*) echo "Error: check reported unexpected exit status $$status."; exit 1 ;; \
	esac

# Reserve stdout for one JSON document. Success means a report was produced.
# Read its outcome or compare two reports to assess the constant-time budget.
complexity-report: ## Opt-in: print a JSON complexity report for ./... on stdout
	@work=$$(mktemp -d "$${TMPDIR:-/tmp}/gobigo-complexity-report.XXXXXX") || { \
		echo "Error: could not create the private working directory for the complexity report." >&2; \
		exit 1; \
	}; \
	trap 'rm -rf "$$work"' EXIT; \
	if ! $(OFFLINE_ENV) go build -o "$$work/gobigo" ./cmd/gobigo; then \
		echo "Error: the complexity-report build of ./cmd/gobigo failed; see its diagnostics above." >&2; \
		exit 1; \
	fi; \
	if "$$work/gobigo" check --package --json --max-time=constant ./...; then status=0; else status=$$?; fi; \
	case "$$status" in \
		0|2|3) ;; \
		1) echo "Error: check failed (status 1); see its diagnostics above." >&2; exit 1 ;; \
		*) echo "Error: check reported unexpected exit status $$status." >&2; exit 1 ;; \
	esac
