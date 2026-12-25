.PHONY: help build build-web build-web-full web-install web-build install clean clean-threads tools \
        fmt fmt-check vet lint lint-web lint-frontend contract-check-web contract-check-frontend review-web mod-check \
        test test-race test-frontend coverage e2e \
        sec-vuln sec-secrets duplication \
        gate-fast gate gate-full

BINARY          := guard
WEB_BINARY      := guard-web
INSTALL_DIR     := $(HOME)/.local/bin
TOOLS_DIR       := $(CURDIR)/.bin
BUILD_DIR       := $(CURDIR)/.build
COV_FILE        := $(BUILD_DIR)/coverage.out
COV_MIN         := 55.0

GOLANGCI_LINT   := $(or $(wildcard $(TOOLS_DIR)/golangci-lint),$(shell command -v golangci-lint 2>/dev/null))
GOVULNCHECK     := $(or $(wildcard $(TOOLS_DIR)/govulncheck),$(shell command -v govulncheck 2>/dev/null))
GITLEAKS        := $(or $(wildcard $(TOOLS_DIR)/gitleaks),$(shell command -v gitleaks 2>/dev/null))
DUPL            := $(or $(wildcard $(TOOLS_DIR)/dupl),$(shell command -v dupl 2>/dev/null))

# ==============================================================================
# Help
# ==============================================================================
help:
	@echo "Build & Install:"
	@echo "  make build        Build $(BINARY) binary"
	@echo "  make build-web    Build $(WEB_BINARY) standalone binary"
	@echo "  make web-install  Install frontend dependencies (web/)"
	@echo "  make web-build    Build frontend SPA and sync to internal/adapters/web/dist"
	@echo "  make build-web-full  Build frontend SPA and embed into $(WEB_BINARY) binary"
	@echo "  make lint-frontend   Run vue-tsc --noEmit and eslint in web/"
	@echo "  make test-frontend   Run vitest in web/"
	@echo "  make install      Install $(BINARY) to $(INSTALL_DIR) (requires ALLOW_INSTALL=1)"
	@echo "  make clean        Remove build and coverage artifacts"
	@echo "  make clean-threads  Reset handoff threads (.guard/state.db & .guard/board; pass ROOT_ID=<id> for one thread)"
	@echo "  make tools        Install pinned gate tools into $(TOOLS_DIR)"
	@echo ""
	@echo "Quality Gate Tiers:"
	@echo "  make gate-fast    [Tier 1] fmt-check + vet + lint + build"
	@echo "  make gate         [Tier 2] gate-fast + mod-check + test-race + coverage + sec-vuln + sec-secrets"
	@echo "  make gate-full    [Tier 3] gate + e2e + duplication"
	@echo ""
	@echo "Individual Checks:"
	@echo "  make fmt          Auto-format Go files (gofmt -s -w)"
	@echo "  make fmt-check    Verify Go formatting"
	@echo "  make vet          Run go vet"
	@echo "  make lint         Run golangci-lint (includes gocyclo, gocognit, gosec, depguard)"
	@echo "  make lint-web     Run golangci-lint on guard-web packages only"
	@echo "  make contract-check-web  Verify compile-time constructor locks & AST surface (-tags=contract_lock)"
	@echo "  make contract-check-frontend  Verify frontend TypeScript contracts & design-token invariants"
	@echo "  make review-web   Run full deterministic review checks for guard-web"
	@echo "  make mod-check    Verify go.mod/go.sum integrity and tidiness"
	@echo "  make test         Run all unit/integration tests"
	@echo "  make test-race    Run tests with race detector (no cache)"
	@echo "  make coverage     Run tests and enforce minimum coverage ($(COV_MIN)%)"
	@echo "  make e2e          Run E2E tests (./test/e2e/...)"
	@echo "  make sec-vuln     Run govulncheck for reachable vulnerabilities"
	@echo "  make sec-secrets  Run gitleaks secret scan"
	@echo "  make duplication  Run dupl code duplication check"

# ==============================================================================
# Build & Install
# ==============================================================================
build:
	go build -o $(BINARY) ./cmd/guard

build-web:
	go build -o $(WEB_BINARY) ./cmd/guard-web

web-install:
	cd web && npm ci

web-build:
	cd web && npm run build
	rm -rf internal/adapters/web/dist
	cp -r web/dist internal/adapters/web/dist
	@printf 'Placeholder file for Go //go:embed dist compilation before running make build-web-full.\n' > internal/adapters/web/dist/embed_placeholder.txt
	@echo "✅ Frontend synced to internal/adapters/web/dist"

build-web-full: web-build build-web
	@echo "✅ Built $(WEB_BINARY) with embedded frontend"

lint-frontend:
	cd web && npm run typecheck && npm run lint
	@echo "✅ lint-frontend passed"

test-frontend:
	cd web && npm run test -- --run
	@echo "✅ test-frontend passed"

install:
	@if [ "$(ALLOW_INSTALL)" != "1" ]; then \
		echo "❌ Refusing to overwrite $(INSTALL_DIR)/$(BINARY). Run 'ALLOW_INSTALL=1 make install' explicitly when ready to promote."; \
		exit 1; \
	fi
	mkdir -p $(INSTALL_DIR)
	go build -o $(INSTALL_DIR)/$(BINARY) ./cmd/guard
	@echo "✅ Installed $(BINARY) to $(INSTALL_DIR)/$(BINARY)"

clean:
	rm -rf $(BINARY) $(WEB_BINARY) $(BUILD_DIR)

clean-threads:
	@set -e; \
	if [ -n "$(ROOT_ID)" ]; then \
		printf '%s' "$(ROOT_ID)" | grep -Eq '^[A-Za-z0-9._-]+$$' || (echo "❌ Invalid ROOT_ID: $(ROOT_ID)" && exit 1); \
		command -v sqlite3 >/dev/null 2>&1 || (echo "❌ sqlite3 not found. Install sqlite3 to delete a single thread." && exit 1); \
		if [ ! -f ".guard/state.db" ]; then \
			echo "ℹ️  No .guard/state.db found."; \
			exit 0; \
		fi; \
		board_paths=$$(sqlite3 .guard/state.db "PRAGMA busy_timeout = 5000; SELECT board_path FROM handoff_tickets WHERE root_id = '$(ROOT_ID)';"); \
		sqlite3 .guard/state.db "PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON; BEGIN; DELETE FROM handoff_transitions WHERE ticket_id IN (SELECT id FROM handoff_tickets WHERE root_id = '$(ROOT_ID)'); DELETE FROM handoff_tickets WHERE root_id = '$(ROOT_ID)'; COMMIT;"; \
		if sqlite3 .guard/state.db "SELECT 1 FROM sqlite_master WHERE type='table' AND name='handoff_threads';" | grep -q 1; then \
			sqlite3 .guard/state.db "PRAGMA busy_timeout = 5000; DELETE FROM handoff_threads WHERE root_id = '$(ROOT_ID)';"; \
		fi; \
		printf '%s\n' "$$board_paths" | while IFS= read -r p; do \
			case "$$p" in \
				"$(CURDIR)/.guard/board/"*|".guard/board/"*) rm -f "$$p" ;; \
			esac; \
		done; \
		echo "✅ Deleted handoff thread: $(ROOT_ID)"; \
	else \
		if [ -f ".guard/state.db" ] && command -v sqlite3 >/dev/null 2>&1; then \
			sqlite3 .guard/state.db "PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON; BEGIN; DELETE FROM handoff_transitions; DELETE FROM handoff_tickets; COMMIT;"; \
			if sqlite3 .guard/state.db "SELECT 1 FROM sqlite_master WHERE type='table' AND name='handoff_threads';" | grep -q 1; then \
				sqlite3 .guard/state.db "PRAGMA busy_timeout = 5000; DELETE FROM handoff_threads;"; \
			fi; \
			rm -rf .guard/board; \
			echo "✅ Cleared all handoff threads in .guard/state.db and removed .guard/board"; \
		else \
			rm -rf .guard/state.db .guard/state.db-wal .guard/state.db-shm .guard/board; \
			echo "✅ Removed .guard/state.db* and .guard/board"; \
			if pgrep -f 'guard-web' >/dev/null 2>&1; then \
				echo "⚠️  guard-web is still running and may hold an unlinked state.db; restart guard-web to apply."; \
			fi; \
		fi; \
		if [ "$(CLEAN_LEGACY)" = "1" ]; then \
			rm -f "$(HOME)/.guard/handoff/queue.json"; \
			echo "✅ Removed legacy queue $(HOME)/.guard/handoff/queue.json"; \
		elif [ -f "$(HOME)/.guard/handoff/queue.json" ]; then \
			echo "⚠️  Legacy queue exists at $(HOME)/.guard/handoff/queue.json (run 'CLEAN_LEGACY=1 make clean-threads' to remove it too)"; \
		fi; \
	fi

# ==============================================================================
# Tooling Setup
# ==============================================================================
tools:
	@mkdir -p $(TOOLS_DIR)
	GOBIN=$(TOOLS_DIR) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	GOBIN=$(TOOLS_DIR) go install golang.org/x/vuln/cmd/govulncheck@latest
	GOBIN=$(TOOLS_DIR) go install github.com/mibk/dupl@latest
	@echo "✅ Tools installed in $(TOOLS_DIR)"

# ==============================================================================
# Quality Gate Tiers
# ==============================================================================
gate-fast: fmt-check vet lint build
	@echo "✅ [Tier 1] gate-fast passed"

gate: gate-fast mod-check test-race coverage sec-vuln sec-secrets
	@echo "✅ [Tier 2] gate passed"

gate-full: gate e2e duplication
	@echo "✅ [Tier 3] gate-full passed"

# ==============================================================================
# Individual Gate Checks
# ==============================================================================
fmt:
	gofmt -s -w .

fmt-check:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "❌ Unformatted files found (run 'make fmt'):"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	@echo "✅ fmt-check passed"

vet:
	go vet ./...
	@echo "✅ vet passed"

lint:
	@test -n "$(GOLANGCI_LINT)" || (echo "❌ golangci-lint not found. Run 'make tools'." && exit 1)
	$(GOLANGCI_LINT) run ./...
	@echo "✅ lint passed"

lint-web:
	@test -n "$(GOLANGCI_LINT)" || (echo "❌ golangci-lint not found. Run 'make tools'." && exit 1)
	@pkgs="./internal/adapters/web/..."; \
	if [ -d "./cmd/guard-web" ]; then pkgs="$$pkgs ./cmd/guard-web/..."; fi; \
	$(GOLANGCI_LINT) run $$pkgs
	@echo "✅ lint-web passed"

contract-check-web:
	go test -tags=contract_lock -run '^TestWebInternalContractSurface$$' ./internal/adapters/web/...
	@echo "✅ contract-check-web passed"

contract-check-frontend:
	cd web && npm run typecheck && node scripts/contract-check.mjs
	@echo "✅ contract-check-frontend passed"

review-web:
	@pkgs="./internal/adapters/web/..."; \
	if [ -d "./cmd/guard-web" ]; then pkgs="$$pkgs ./cmd/guard-web/..."; fi; \
	go vet $$pkgs
	@$(MAKE) lint-web
	@if [ -d "./internal/adapters/web/internal" ]; then \
		$(MAKE) contract-check-web; \
	else \
		echo "ℹ️  Skipping contract-check-web (internal/adapters/web/internal not created yet)"; \
	fi
	@pkgs="./internal/adapters/web/..."; \
	if [ -d "./cmd/guard-web" ]; then pkgs="$$pkgs ./cmd/guard-web/..."; fi; \
	go test -race -count=1 $$pkgs
	@$(MAKE) contract-check-frontend
	@echo "✅ review-web passed"

mod-check:
	go mod verify
	@go mod tidy -diff || (echo "❌ go.mod/go.sum not tidy (run 'go mod tidy')." && exit 1)
	@echo "✅ mod-check passed"

test:
	go test -v ./...

test-race:
	go test -race -count=1 ./cmd/... ./internal/...
	@echo "✅ test-race passed"

coverage:
	@mkdir -p $(BUILD_DIR)
	@go test -coverprofile=$(COV_FILE) ./internal/...
	@total=$$(go tool cover -func=$(COV_FILE) | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}'); \
	echo "📊 Total coverage: $${total}% (threshold: $(COV_MIN)%)"; \
	awk -v cov="$$total" -v min="$(COV_MIN)" 'BEGIN { if (cov + 0 < min + 0) exit 1 }' \
		|| (echo "❌ Coverage $${total}% is below minimum $(COV_MIN)%" && exit 1)
	@echo "✅ coverage passed"

e2e:
	go test -v -count=1 ./test/e2e/...
	@echo "✅ e2e passed"

sec-vuln:
	@test -n "$(GOVULNCHECK)" || (echo "❌ govulncheck not found. Run 'make tools'." && exit 1)
	$(GOVULNCHECK) ./...
	@echo "✅ sec-vuln passed"

sec-secrets:
	@if [ -z "$(GITLEAKS)" ]; then \
		echo "❌ gitleaks not installed. Install gitleaks (https://github.com/gitleaks/gitleaks) to run secret scanning."; \
		exit 1; \
	fi
	$(GITLEAKS) detect --source . --no-git
	@echo "✅ sec-secrets passed"

duplication:
	@if [ -z "$(DUPL)" ]; then \
		echo "⚠️  dupl not installed (run 'make tools'). Skipping duplication check."; \
		exit 0; \
	fi
	$(DUPL) -t 100 ./internal/...
	@echo "✅ duplication check completed"
