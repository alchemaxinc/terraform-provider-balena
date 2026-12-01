HOSTNAME=registry.terraform.io
NAMESPACE=alchemaxinc
NAME=balena
BINARY=terraform-provider-${NAME}
VERSION=0.1.0
OS_ARCH=$(shell go env GOOS)_$(shell go env GOARCH)

default: build

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
	sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: ## Build the provider binary
	go build -o ${BINARY}

.PHONY: install
install: build ## Build and install the provider locally
	mkdir -p ~/.terraform.d/plugins/${HOSTNAME}/${NAMESPACE}/${NAME}/${VERSION}/${OS_ARCH}
	mv ${BINARY} ~/.terraform.d/plugins/${HOSTNAME}/${NAMESPACE}/${NAME}/${VERSION}/${OS_ARCH}

.PHONY: test-unit
test-unit: ## Run unit tests
	go test -v -count=1 -timeout 120s ./...

.PHONY: test-integration
test-integration: ## Run integration tests (requires BALENA_API_TOKEN)
	TF_ACC=1 TF_LOG=INFO go test -v -count=1 -timeout 120m -tags=integration ./...

.PHONY: testacc
testacc: test-integration ## Alias for test-integration (Terraform convention)

.PHONY: test
test: test-unit ## Alias for test-unit

GOLANGCI_LINT_VERSION := 2.15.0
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$(GOLANGCI_LINT_VERSION)
PRETTIER := node_modules/.bin/prettier
MODEL_TOOL := tools/model

node_modules: package.json package-lock.json
	npm ci --ignore-scripts
	touch $@

$(MODEL_TOOL)/node_modules: $(MODEL_TOOL)/package.json $(MODEL_TOOL)/package-lock.json
	npm --prefix $(MODEL_TOOL) ci --ignore-scripts
	touch $@

.PHONY: lint
lint: lint-go lint-ts lint-prettier ## Run golangci-lint, ESLint and Prettier

.PHONY: lint-go
lint-go: ## Run golangci-lint
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) run --build-tags integration ./...

.PHONY: lint-ts
lint-ts: $(MODEL_TOOL)/node_modules ## Run ESLint on the model tool
	npm --prefix $(MODEL_TOOL) run lint

.PHONY: lint-prettier
lint-prettier: node_modules ## Run the Prettier check
	$(PRETTIER) --check .

.PHONY: format
format: node_modules $(MODEL_TOOL)/node_modules ## Format and fix all source files with golangci-lint, ESLint and Prettier
	$(GOLANGCI_LINT) fmt ./...
	npm --prefix $(MODEL_TOOL) run lint -- --fix
	$(PRETTIER) --write .

.PHONY: fmt
fmt: format ## Alias for format

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: generate
generate: ## Run go generate
	go generate ./...

TFPLUGINDOCS_VERSION := 0.24.0

.PHONY: docs
docs: node_modules ## Generate the examples and the provider documentation
	go run ./tools/docs examples
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v$(TFPLUGINDOCS_VERSION) generate --provider-name=balena
	go run ./tools/docs subcategories
	$(PRETTIER) --write docs/

.PHONY: validate-examples
# validate-examples builds the provider into a temporary directory and points Terraform at it with a temporary CLI
# config, so it never writes ~/.terraformrc. Each example gets the provider block of examples/provider for the run.
# The traps remove that copy even after an interrupt, because make docs treats a directory with a file it did not
# write as hand-written.
validate-examples: ## Validate every example against a local build of the provider
	@tmp=$$(mktemp -d); injected=""; \
	trap '[ -z "$$injected" ] || rm -f "$$injected"; rm -rf "$$tmp"' EXIT; trap 'exit 130' HUP INT TERM; \
	go build -o "$$tmp/terraform-provider-balena" . || exit 1; \
	printf 'provider_installation {\n  dev_overrides {\n    "alchemaxinc/balena" = "%s"\n  }\n  direct {}\n}\n' "$$tmp" > "$$tmp/terraformrc"; \
	failed=0; \
	for dir in $$(find examples -name '*.tf' -exec dirname {} \; | sort -u); do \
		[ "$$dir" = examples/provider ] && continue; \
		if [ -e "$$dir/_provider.tf" ] || [ -L "$$dir/_provider.tf" ]; then \
			echo "$$dir/_provider.tf exists, so it is not replaced. Remove it if an earlier run left it."; failed=1; continue; \
		fi; \
		injected="$$dir/_provider.tf"; cp examples/provider/provider.tf "$$injected" || { rm -f "$$injected"; injected=""; failed=1; continue; }; \
		if ! out=$$(cd "$$dir" && TF_CLI_CONFIG_FILE="$$tmp/terraformrc" terraform validate -no-color 2>&1); then \
			echo "Validation failed for $$dir"; echo "$$out"; failed=1; \
		fi; \
		rm "$$injected"; injected=""; \
	done; \
	exit $$failed

MODEL_FILE := internal/model/data/model.json
SDK_VERSION ?= $(shell jq -r .source.version $(MODEL_FILE))
REPORT ?= /tmp/model-report.md

.PHONY: model
model: node_modules ## Regenerate internal/model/data/model.json from the newest API model in balena-sdk (SDK_VERSION, REPORT)
	npm --prefix $(MODEL_TOOL) ci --ignore-scripts
	npm --prefix $(MODEL_TOOL) install --ignore-scripts --no-save balena-sdk@$(SDK_VERSION)
	node $(MODEL_TOOL)/dump.ts "$$(ls $(MODEL_TOOL)/node_modules/balena-sdk/es2018/types/v*.d.ts | sort -V | tail -n 1)" $(MODEL_FILE) $(REPORT)
	$(PRETTIER) --write internal/model/data/

.PHONY: clean
clean: ## Clean up built files
	rm -f ${BINARY}
