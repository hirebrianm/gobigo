# GoBigO Makefile
# Common interface for local development and CI.

.DEFAULT_GOAL := help

GOLDMARK_LINT_VERSION := v0.6.3
MD_LINT_CONFIG := .markdownlint-cli2.yml

define check_tool
	@command -v $(1) >/dev/null 2>&1 || { \
		echo "Error: $(1) is not installed or not on PATH."; \
		echo "Install: $(2)"; \
		exit 1; \
	}
endef

.PHONY: help qa lint docs-lint docs-fix-preview whitespace-check

help: ## Show available targets
	@awk 'BEGIN{FS="##"} /^[a-zA-Z0-9_-]+:.*## /{split($$1, target, ":"); printf "  \033[36m%-22s\033[0m %s\n", target[1], $$2}' $(MAKEFILE_LIST)

qa: lint whitespace-check ## Run all QA checks without modifying files
	@echo "GoBigO QA passed."

lint: docs-lint ## Run all applicable linters

docs-lint: ## Lint Markdown documents
	$(call check_tool,goldmark-lint,go install github.com/mrueg/goldmark-lint/cmd/goldmark-lint@$(GOLDMARK_LINT_VERSION))
	goldmark-lint --no-cache --config $(MD_LINT_CONFIG) '**/*.md'

docs-fix-preview: ## Preview Markdown corrections without modifying files
	$(call check_tool,goldmark-lint,go install github.com/mrueg/goldmark-lint/cmd/goldmark-lint@$(GOLDMARK_LINT_VERSION))
	goldmark-lint --no-cache --fix-dry-run --config $(MD_LINT_CONFIG) '**/*.md'

whitespace-check: ## Validate staged and unstaged Git changes
	git diff --check
	git diff --cached --check
