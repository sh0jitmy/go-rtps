# Makefile for go-rtps (Go 1.27 Pure Go DDS / RTPS & IDL/MSG Compiler)

.PHONY: help check install install-agents install-all self-eval generate test e2e e2e-report fuzz fmt lint tidy vulncheck build release-check release-snapshot license-check license-add publish-pr ai-pr workflow-check interop-opendds clean

help:
	@echo "Available commands:"
	@echo "  Go Development & Testing:"
	@echo "    generate         Run go generate across the repository"
	@echo "    fmt              Format Go source files"
	@echo "    lint             Run golangci-lint static analysis"
	@echo "    tidy             Run go mod tidy"
	@echo "    vulncheck        Run govulncheck vulnerability scanner"
	@echo "    test             Run Go tests with race detector and coverage (>= 80%)"
	@echo "    e2e              Run dedicated end-to-end tests (test/e2e & OpenDDS interop)"
	@echo "    e2e-report       Run full E2E/unit tests and generate GitHub Pages HTML report"
	@echo "    fuzz             Run short fuzz tests on CDR, RTPS wire, and IDL/MSG parsers"
	@echo "    build            Build binaries to bin/rtps-idl and bin/rtpsctl"
	@echo "    interop-opendds  Run OpenDDS interoperability test suite (requires Docker)"
	@echo "    release-check    Validate GoReleaser configuration"
	@echo "    release-snapshot Run GoReleaser snapshot build"
	@echo "    license-check    Verify license & author headers in Go files"
	@echo "    license-add      Automatically add license headers to Go files"
	@echo "    workflow-check   Validate GitHub Actions workflow YAML syntax"
	@echo "  Custom Skills & Governance:"
	@echo "    check            Validate custom skill frontmatter and syntax"
	@echo "    install-all      Install custom skills to both Claude and Antigravity"
	@echo "    self-eval        Run requirements self-evaluation and update REQUIREMENTS.md"
	@echo "  General:"
	@echo "    clean            Clean up build artifacts and temporary files"

generate:
	@echo "==> Running go generate..."
	@go generate ./...

fmt:
	@echo "==> Formatting Go source files..."
	@go fmt ./...
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run --fix ./...; \
	fi

lint:
	@echo "==> Running golangci-lint..."
	@golangci-lint run ./...

tidy:
	@echo "==> Tidying Go modules..."
	@go mod tidy

vulncheck:
	@echo "==> Running govulncheck..."
	@go run golang.org/x/vuln/cmd/govulncheck@latest ./...

test:
	@bash scripts/check_coverage.sh

e2e: build
	@echo "==> Running go-rtps E2E & OpenDDS interop tests..."
	@go test -v -race -count=1 ./test/e2e/... ./test/interop/...

e2e-report:
	@bash scripts/e2e_report.sh

fuzz:
	@echo "==> Running fuzz tests (short CI budget)..."
	@go test -fuzz=FuzzDecodeXCDR -fuzztime=3s ./pkg/cdr
	@go test -fuzz=FuzzDecodeMessage -fuzztime=3s ./pkg/rtps/messages
	@go test -fuzz=FuzzParseIDL -fuzztime=3s ./pkg/idl/idl4
	@go test -fuzz=FuzzParseROSMSG -fuzztime=3s ./pkg/idl/rosmsg

build:
	@echo "==> Building binaries..."
	@mkdir -p bin
	@go build -v -o bin/rtps-idl ./cmd/rtps-idl
	@go build -v -o bin/rtpsctl ./cmd/rtpsctl

interop-opendds: build
	@echo "==> Running OpenDDS interoperability suite..."
	@bash test/interop/opendds/run_interop.sh

release-check:
	@echo "==> Validating GoReleaser configuration..."
	@if command -v goreleaser >/dev/null 2>&1; then \
		goreleaser check; \
	else \
		go run github.com/goreleaser/goreleaser/v2@latest check; \
	fi

release-snapshot:
	@echo "==> Building GoReleaser snapshot..."
	@if command -v goreleaser >/dev/null 2>&1; then \
		goreleaser release --snapshot --clean; \
	else \
		go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean; \
	fi

license-check:
	@echo "==> Checking Go source files license headers..."
	@python3 scripts/check_license.py --check

license-add:
	@echo "==> Adding license headers to Go source files..."
	@python3 scripts/check_license.py --add

publish-pr:
	@bash scripts/publish_pr.sh

ai-pr:
	@claude "github-pr-creator スキルを使用して、現在のブランチの変更とコミットログを分析し、pull_request_template.md に従って日本語のプルリクエストをドラフト（下書き）で作成してください。"

check:
	@echo "==> Validating skill files format..."
	@python3 scripts/check_skills.py

install:
	@echo "==> Installing custom skills globally to ~/.claude/skills/..."
	@mkdir -p ~/.claude/skills/
	@cp -R .claude/skills/* ~/.claude/skills/

install-agents:
	@echo "==> Syncing custom skills to .agents/skills/ (Antigravity)..."
	@mkdir -p .agents/skills/
	@cp -R .claude/skills/* .agents/skills/

install-all: install install-agents
	@echo "All custom skills successfully installed for Claude and Antigravity!"

self-eval:
	@echo "==> Running self-evaluation..."
	@python3 scripts/self_eval.py

workflow-check:
	@echo "==> Validating GitHub Actions workflow files..."
	@if command -v actionlint >/dev/null 2>&1; then \
		actionlint; \
	else \
		echo "actionlint is not installed. Falling back to YAML syntax check..."; \
		for f in .github/workflows/*.yml; do \
			python3 -c "import yaml; yaml.safe_load(open('$$f'))" && echo "  OK $$f" || echo "  FAIL $$f"; \
		done; \
	fi

clean:
	@echo "==> Cleaning up build artifacts..."
	@rm -rf bin/ dist/ coverage.out test_reports/
	@go clean -testcache
