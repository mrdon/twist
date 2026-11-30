.PHONY: help all build run run-tui dev deps fmt vet test test-integration test-scripting test-coverage-scripting test-run bench-scripting build-test-harness test-scripts test-all-scripts test-script test-coverage clean install check build-debug build-all release release-check

# Default target
help: ## Show this help message
	@echo "Available targets:"
	@grep -h -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-25s %s\n", $$1, $$2}'

# Variables
BINARY_NAME=twist
MAIN_PACKAGE=.
BUILD_DIR=bin
GO_FILES=$(shell find . -name '*.go' -type f -not -path "./vendor/*")

all: build ## Build the application (alias for build)

build: ## Build the application
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	@go build -ldflags="-X main.version=dev-$(shell git rev-parse --short HEAD) -X main.commit=$(shell git rev-parse HEAD) -X main.date=$(shell date -u '+%Y-%m-%dT%H:%M:%SZ')" -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_PACKAGE)
	@echo "Built $(BINARY_NAME) in $(BUILD_DIR)/ directory"

run: build ## Build and connect in your terminal (requires ADDR=host[:port])
	@if [ -z "$(ADDR)" ]; then echo "Please specify ADDR=host[:port]"; exit 1; fi
	@./$(BUILD_DIR)/$(BINARY_NAME) $(ADDR)

run-tui: build ## Build and run the experimental full-screen TUI
	@echo "Running $(BINARY_NAME) TUI..."
	@./$(BUILD_DIR)/$(BINARY_NAME) --tui login.ts

dev: ## Run the experimental TUI in development mode (no build step)
	@echo "Running $(BINARY_NAME) in development mode..."
	@go run $(MAIN_PACKAGE) --tui login.ts

deps: ## Download and tidy dependencies
	@echo "Downloading dependencies..."
	@go mod download
	@go mod tidy
	@echo "Dependencies updated"

fmt: ## Format Go code
	@echo "Formatting Go code..."
	@go fmt ./...
	@echo "Code formatted"

vet: ## Run go vet
	@echo "Vetting Go code..."
	@go vet ./...
	@echo "Code vetted"

test: ## Run all tests (unit + integration)
	@echo "Running all tests..."
	@go test -timeout=5s -tags=integration -v -short ./... -p=1 -json 2>&1 | tee test_output.json | jq -r 'select(.Action == "pass" or .Action == "fail" or .Action == "skip" or .Action == "build-output") | if .Action == "build-output" then ("BUILD ERROR: " + .Output) else (select(.Test) | "\(.Action | ascii_upcase): \(.Test)") end' 2>/dev/null | grep -v "^$$" | grep -E "FAIL|SKIP|BUILD ERROR" || echo "Tests completed"
	@if grep -q '"Action":"fail"' test_output.json 2>/dev/null || grep -q "panic: test timed out" test_output.json 2>/dev/null; then \
		if grep -q "panic: test timed out" test_output.json; then \
			echo "TIMEOUTS:"; \
			jq -r 'select(.Output and (.Output | contains("panic: test timed out"))) | .Test' test_output.json 2>/dev/null | sort -u | sed 's/^/  /' || true; \
		fi; \
		exit 1; \
	fi
	@echo "All tests passed"
	@rm -f test_output.json

test-integration: ## Run integration tests only
	@echo "Running integration tests..."
	@go test -tags=integration -v ./integration/...

test-scripting: ## Run scripting engine unit tests
	@echo "Running scripting engine unit tests..."
	@go test -v -short -race ./internal/scripting/... ./internal/scripting/vm/commands/...

test-coverage-scripting: ## Run scripting tests with coverage
	@echo "Running scripting tests with coverage..."
	@go test -v -short -race -coverprofile=coverage-scripting.out ./internal/scripting/... ./internal/scripting/vm/commands/...
	@go tool cover -html=coverage-scripting.out -o coverage-scripting.html
	@echo "Scripting coverage report generated: coverage-scripting.html"

test-run: ## Run specific test (TEST=TestName)
	@echo "Usage: make test-run TEST=TestName"
	@if [ -z "$(TEST)" ]; then echo "Please specify TEST=TestName"; exit 1; fi
	@go test -v -short -race -run $(TEST) ./internal/scripting/...

bench-scripting: ## Run scripting benchmarks
	@echo "Running scripting benchmarks..."
	@go test -bench=. -benchmem ./internal/scripting/...

build-test-harness: ## Build the script test harness
	@echo "Building test harness..."
	@mkdir -p $(BUILD_DIR)
	@go build -o $(BUILD_DIR)/test_harness ./cmd/test_harness
	@echo "Test harness built: $(BUILD_DIR)/test_harness"

test-scripts: build-test-harness ## Run basic script tests
	@echo "Running script tests..."
	@./$(BUILD_DIR)/test_harness -basic

test-all-scripts: build-test-harness ## Test all TWX scripts in twx-scripts/
	@echo "Testing all TWX scripts..."
	@./$(BUILD_DIR)/test_harness -all

test-script: build-test-harness ## Test single script (SCRIPT=path)
	@echo "Usage: make test-script SCRIPT=path/to/script.twx"
	@if [ -z "$(SCRIPT)" ]; then echo "Please specify SCRIPT=path/to/file"; exit 1; fi
	@./$(BUILD_DIR)/test_harness $(SCRIPT)

test-coverage: ## Run tests with coverage report
	@echo "Running unit tests with coverage..."
	@go test -v -short -race -coverprofile=coverage.out ./...
	@echo "Running integration tests with coverage..."
	@go test -tags=integration -v -short -race -coverprofile=coverage-integration.out ./integration/...
	@go tool cover -html=coverage.out -o coverage.html
	@go tool cover -html=coverage-integration.out -o coverage-integration.html
	@echo "Coverage reports generated: coverage.html, coverage-integration.html"

clean: ## Clean build artifacts
	@echo "Cleaning build artifacts..."
	@rm -rf $(BUILD_DIR)
	@rm -f coverage.out coverage.html
	@go clean
	@echo "Clean complete"

install: ## Install binary to GOPATH/bin
	@echo "Installing $(BINARY_NAME)..."
	@go install $(MAIN_PACKAGE)
	@echo "$(BINARY_NAME) installed"

check: fmt vet test ## Run fmt, vet, and test
	@echo "All checks passed"

build-debug: ## Build with debug flags
	@echo "Building $(BINARY_NAME) with debug flags..."
	@mkdir -p $(BUILD_DIR)
	@go build -gcflags="all=-N -l" -o $(BUILD_DIR)/$(BINARY_NAME)-debug $(MAIN_PACKAGE)
	@echo "Debug build complete: $(BUILD_DIR)/$(BINARY_NAME)-debug"

build-all: ## Build for multiple platforms using GoReleaser
	@echo "Building for multiple platforms with GoReleaser..."
	@~/go/bin/goreleaser build --snapshot --clean
	@echo "Multi-platform builds complete in dist/ directory"

release: ## Create release with GoReleaser (requires git tag)
	@echo "Creating release with GoReleaser..."
	@~/go/bin/goreleaser release --clean

release-check: ## Check GoReleaser configuration
	@echo "Checking GoReleaser configuration..."
	@~/go/bin/goreleaser check
