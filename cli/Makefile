# DDx CLI Makefile

# Build variables
VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT ?= $(shell git rev-parse --short HEAD)
DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS = -ldflags "-X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}"

# Build directory
BUILD_DIR = build
CLI_BINARY = $(BUILD_DIR)/ddx

# Platforms to build for
PLATFORMS = \
	darwin/amd64 \
	darwin/arm64 \
	linux/amd64 \
	linux/arm64 \
	windows/amd64

.PHONY: all build build-cli install-cli clean test test-full coverage-ratchet lint deps help obsidian-migrate obsidian-validate obsidian-test obsidian-dry-run obsidian-nav obsidian-revert bead-schema skill-schema gendocs frontend-build frontend-rebuild frontend-verify copy-skills go-discovery-verify eval-skill

# Default target
all: clean deps test build

# Build the embedded document browser when their inputs change.
DOCBROWSER_WEB_DIR := internal/docbrowser/web
DOCBROWSER_WEB_SRC := $(shell find $(DOCBROWSER_WEB_DIR)/browser $(DOCBROWSER_WEB_DIR)/src -type f)
DOCBROWSER_WEB_STAMP := $(DOCBROWSER_WEB_DIR)/build/.frontend-build-stamp
DOCBROWSER_WEB_VERIFY_DIR ?= $(DOCBROWSER_WEB_DIR)/build/browser

frontend-build: $(DOCBROWSER_WEB_STAMP)

$(DOCBROWSER_WEB_STAMP): $(DOCBROWSER_WEB_SRC) $(addprefix $(DOCBROWSER_WEB_DIR)/,package.json bun.lock)
	@echo "Building document browser..."
	cd $(DOCBROWSER_WEB_DIR) && bun install --frozen-lockfile && bun run build
	@touch $(dir $@).gitkeep $@

# Force a frontend rebuild regardless of timestamps
frontend-rebuild:
	@$(MAKE) --no-print-directory -B frontend-build
	@$(MAKE) --no-print-directory frontend-verify

# Verify that the embedded browser index and all its referenced assets exist.
frontend-verify:
	@if [ ! -s "$(DOCBROWSER_WEB_VERIFY_DIR)/index.html" ]; then \
		echo "frontend-verify: browser bundle is missing or incomplete"; \
		exit 1; \
	fi; \
	cd "$(DOCBROWSER_WEB_VERIFY_DIR)" && \
	browser_refs=$$(grep -hoE "[\"']/assets/[^\"']+[\"']" index.html | tr -d "\"'" | sort -u); \
	if [ -z "$$browser_refs" ]; then \
		echo "frontend-verify: browser bundle is missing or incomplete"; \
		exit 1; \
	fi; \
	for ref in $$browser_refs; do \
		if [ ! -f ".$$ref" ] && [ ! -f ".$$ref.gz" ]; then \
			echo "frontend-verify: browser bundle is missing or incomplete ($$ref)"; \
			exit 1; \
		fi; \
	done; \
	echo "  ok"

# Verify that Go package discovery never descends into frontend node_modules.
# The CLI module owns the browser build, while its node_modules is a
# separate nested module boundary used to keep third-party Go packages out of
# `go list ./...` and `go test ./...`.
go-discovery-verify:
	@echo "Verifying Go discovery excludes frontend node_modules..."
	@packages=$$(go list ./...) && if printf '%s\n' "$$packages" | grep -q '/node_modules/'; then \
		echo "go list discovered packages under node_modules"; \
		exit 1; \
	fi

# Sync the canonical default-plugin skill tree (../library/skills/) and its
# manifest into internal/registry/defaultplugin/library/ so //go:embed (which
# cannot traverse upward out of the package) picks them up. Runs as a prereq
# of build/test/dev so contributors never see a stale embedded default
# package. rsync --delete keeps the skill destination in exact sync.
DEFAULT_PKG_SRC := ../library
DEFAULT_PKG_DST := internal/registry/defaultplugin/library
copy-skills:
	@if [ ! -d "$(DEFAULT_PKG_SRC)/skills" ]; then \
		echo "error: $(DEFAULT_PKG_SRC)/skills not found (run from cli/)"; exit 1; \
	fi
	@rsync -a --delete $(DEFAULT_PKG_SRC)/skills/ $(DEFAULT_PKG_DST)/skills/
	@cp $(DEFAULT_PKG_SRC)/package.yaml $(DEFAULT_PKG_DST)/package.yaml

# Build for current platform
build: copy-skills frontend-build frontend-verify
	@echo "Building DDx CLI..."
	@mkdir -p $(BUILD_DIR)
	go build $(LDFLAGS) -o $(CLI_BINARY) .

# Build the CLI binary without the embedded frontend.
build-cli: copy-skills
	@echo "Building DDx CLI without frontend..."
	@mkdir -p $(BUILD_DIR)
	go build $(LDFLAGS) -o $(CLI_BINARY) .

# Build for all platforms
build-all: clean deps copy-skills
	@echo "Building for all platforms..."
	@mkdir -p $(BUILD_DIR)
	@echo "Building current platform..."
	go build $(LDFLAGS) -o $(BUILD_DIR)/ddx .
	@for platform in $(PLATFORMS); do \
		OS=$$(echo $$platform | cut -d'/' -f1); \
		ARCH=$$(echo $$platform | cut -d'/' -f2); \
		echo "Building $$OS/$$ARCH..."; \
		GOOS=$$OS GOARCH=$$ARCH go build $(LDFLAGS) -o $(BUILD_DIR)/ddx-$$OS-$$ARCH .; \
		if [ $$OS = "windows" ]; then \
			mv $(BUILD_DIR)/ddx-$$OS-$$ARCH $(BUILD_DIR)/ddx-$$OS-$$ARCH.exe; \
		fi; \
	done

# Install dependencies
deps:
	@echo "Installing dependencies..."
	go mod download
	go mod tidy

# Clear repository settings inherited from Git hooks before starting tests.
TEST_ENV = . ../scripts/clear-git-local-env.sh &&

# Run tests
test: copy-skills go-discovery-verify
	@echo "Running tests..."
	$(TEST_ENV) go test -v -timeout 30m ./...

# Run full test suite with race detector and coverage (mirrors CI; opt-in for local pre-push verification)
test-full: copy-skills
	@echo "Running full test suite (race + coverage)..."
	$(TEST_ENV) CGO_ENABLED=1 go test -race -cover -timeout 30m ./...

# Enforce the aggregate coverage ratchet recorded in coverage-baseline.yml.
# Kept separate from `make test` because building a coverage profile across
# the full module is slower than the verbose smoke run developers use for
# fast feedback; CI / quality gates invoke this target explicitly.
COVERAGE_PROFILE ?= coverage.out
COVERAGE_BASELINE ?= coverage-baseline.yml
coverage-ratchet: copy-skills
	@echo "Running coverage ratchet (go test -coverprofile=$(COVERAGE_PROFILE))..."
	@$(TEST_ENV) go test -coverprofile=$(COVERAGE_PROFILE) -timeout 30m ./...
	@go run ./tools/coverage-ratchet -profile $(COVERAGE_PROFILE) -baseline $(COVERAGE_BASELINE)

# Validate the shared bead record schema
bead-schema:
	@echo "Validating bead record schema..."
	$(TEST_ENV) go test ./internal/bead -run 'TestBeadRecordSchema' -count=1

# Validate the shared readiness-checks payload schema
readiness-schema:
	@echo "Validating readiness-checks schema..."
	$(TEST_ENV) go test ./internal/agent -run 'TestReadinessChecksSchema|TestBuildPreClaimIntakePrompt_UsesDocumentedReadinessSchema|TestPreClaimReadinessPromptSpecifiesOutputShapes' -count=1

# Validate bundled skill metadata
skill-schema:
	@echo "Validating bundled skill metadata..."
	go run . skills check

# Run linter
lint:
	@echo "Running linter..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not found, running go vet instead"; \
		go vet ./...; \
	fi
	@echo "Running routinglint (FEAT-006 anti-reintroduction gate)..."
	@go run ./tools/lint/routinglint/cmd/routinglint ./...

# Install locally for development
install: build
	@echo "Installing DDx locally..."
	../install.sh --from-build $(CLI_BINARY)

# Install the CLI binary for agent/worker hosts without rebuilding the frontend.
install-cli: build-cli
	@echo "Installing DDx CLI locally without frontend..."
	../install.sh --from-build $(CLI_BINARY)

# Clean build artifacts
clean:
	@echo "Cleaning..."
	rm -rf $(BUILD_DIR)

# Run the CLI (for development)
run:
	go run . $(ARGS)

# Format code
fmt:
	go fmt ./...

# Update dependencies
update-deps:
	go get -u all
	go mod tidy

# Create release archives
release: build-all
	@echo "Creating release archives..."
	@cd $(BUILD_DIR) && \
	for file in ddx-*; do \
		if [[ $$file == *.exe ]]; then \
			zip $${file%.*}.zip $$file; \
		else \
			tar -czf $$file.tar.gz $$file; \
		fi; \
	done

# Development server (watches for changes)
dev: copy-skills
	@echo "Starting development mode..."
	@if command -v air >/dev/null 2>&1; then \
		air; \
	else \
		echo "Air not found. Install with: go install github.com/cosmtrek/air@latest"; \
		echo "Falling back to basic run..."; \
		go run . $(ARGS); \
	fi

# Obsidian integration targets
obsidian-migrate: build
	@echo "Migrating HELIX workflow to Obsidian format..."
	./$(BUILD_DIR)/ddx obsidian migrate workflows/helix

obsidian-validate: build
	@echo "Validating Obsidian format in HELIX workflow..."
	./$(BUILD_DIR)/ddx obsidian validate workflows/helix

obsidian-test:
	@echo "Running Obsidian integration tests..."
	$(TEST_ENV) go test ./internal/obsidian/... -v
	$(TEST_ENV) go test ./internal/obsidian/converter/... -v
	$(TEST_ENV) go test ./internal/obsidian/validator/... -v

obsidian-dry-run: build
	@echo "Running Obsidian migration dry-run..."
	./$(BUILD_DIR)/ddx obsidian migrate --dry-run workflows/helix

obsidian-nav: build
	@echo "Generating navigation hub..."
	./$(BUILD_DIR)/ddx obsidian nav workflows/helix

obsidian-revert: build
	@echo "Reverting Obsidian migration..."
	./$(BUILD_DIR)/ddx obsidian revert --strip-frontmatter workflows/helix

# Generate Hugo markdown docs for every CLI command
gendocs:
	@echo "Generating CLI reference docs..."
	go run ./tools/gendoc

# Show help
help:
	@echo "DDx CLI Build System"
	@echo ""
	@echo "Targets:"
	@echo "  all         - Clean, install deps, test, and build"
	@echo "  build       - Build for current platform"
	@echo "  build-all   - Build for all platforms"
	@echo "  deps        - Install dependencies"
	@echo "  test        - Run tests"
	@echo "  test-full   - Run full test suite with race detector + coverage (mirrors CI)"
	@echo "  coverage-ratchet - Run go test with coverage and enforce baseline in coverage-baseline.yml"
	@echo "  lint        - Run linter"
	@echo "  bead-schema - Validate the shared bead record schema"
	@echo "  skill-schema - Validate bundled SKILL.md metadata"
	@echo "  install     - Install locally for development"
	@echo "  install-cli - Install CLI only without the embedded frontend"
	@echo "  clean       - Remove build artifacts"
	@echo "  run         - Run the CLI (set ARGS='...' for arguments)"
	@echo "  fmt         - Format code"
	@echo "  update-deps - Update dependencies"
	@echo "  release     - Create release archives"
	@echo "  dev         - Development mode with file watching"
	@echo "  gendocs     - Generate CLI reference docs for the website"
	@echo "  help        - Show this help"
	@echo ""
	@echo "Obsidian Integration:"
	@echo "  obsidian-migrate   - Migrate HELIX to Obsidian format"
	@echo "  obsidian-validate  - Validate Obsidian format"
	@echo "  obsidian-test      - Run Obsidian integration tests"
	@echo "  obsidian-dry-run   - Preview migration changes"
	@echo "  obsidian-nav       - Generate navigation hub"
	@echo "  obsidian-revert    - Revert Obsidian migration"
	@echo ""
	@echo "Variables:"
	@echo "  VERSION     - Version string (default: git describe)"
	@echo "  COMMIT      - Commit hash (default: git rev-parse)"
	@echo "  DATE        - Build date (default: current UTC time)"
	@echo "  ARGS        - Arguments to pass to 'run' target"

# Run the ddx skill eval suite (validation + routing checks)
# Use `make eval-skill` for the full suite, or invoke the script directly
# with `--validate` for structural conformance only (no harness calls).
eval-skill: copy-skills
	@cd .. && scripts/eval-skill.sh
