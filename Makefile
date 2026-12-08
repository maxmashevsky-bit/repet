SHELL := /bin/sh

GO_SERVICE := ./services/core
NODE ?= node
PNPM ?= pnpm

.PHONY: api test lint vet race migrate web web-build typecheck staticcheck govulncheck gosec audit sbom license-check secret-scan container-scan security-checks test-security-targets access-inventory

api:
	cd $(GO_SERVICE) && go run ./cmd/api

test:
	cd $(GO_SERVICE) && go test ./...

race:
	cd $(GO_SERVICE) && go test -race ./...

vet:
	cd $(GO_SERVICE) && go vet ./...

lint: vet
	cd $(GO_SERVICE) && test -z "$$(gofmt -l $$(find . -name '*.go'))"
	cd apps/web && $(PNPM) lint

migrate:
	cd $(GO_SERVICE) && go run ./cmd/api -migrate-only

web:
	cd apps/web && $(PNPM) dev

web-build:
	cd apps/web && $(PNPM) build

typecheck:
	cd apps/web && $(PNPM) typecheck

staticcheck:
	@command -v staticcheck >/dev/null 2>&1 || { printf '%s\n' "staticcheck is not installed; provision it explicitly" >&2; exit 127; }
	cd $(GO_SERVICE) && staticcheck ./...

govulncheck:
	@command -v govulncheck >/dev/null 2>&1 || { printf '%s\n' "govulncheck is not installed; provision it explicitly" >&2; exit 127; }
	cd $(GO_SERVICE) && govulncheck ./...

gosec:
	@command -v gosec >/dev/null 2>&1 || { printf '%s\n' "gosec is not installed; provision it explicitly" >&2; exit 127; }
	cd $(GO_SERVICE) && gosec ./...

audit:
	cd apps/web && $(PNPM) audit --audit-level high

sbom:
	@command -v syft >/dev/null 2>&1 || { printf '%s\n' "syft is not installed; provision it explicitly" >&2; exit 127; }
	syft . -o spdx-json=sbom.spdx.json

license-check:
	@command -v go-licenses >/dev/null 2>&1 || { printf '%s\n' "go-licenses is not installed; provision it explicitly" >&2; exit 127; }
	cd $(GO_SERVICE) && go-licenses check --ignore tutor-platform/services/core ./...

secret-scan:
	@command -v gitleaks >/dev/null 2>&1 || { printf '%s\n' "gitleaks is not installed; provision it explicitly" >&2; exit 127; }
	gitleaks git --redact --no-banner --log-opts=--all .

container-scan:
	@command -v trivy >/dev/null 2>&1 || { printf '%s\n' "trivy is not installed; provision it explicitly" >&2; exit 127; }
	trivy fs --exit-code 1 .

security-checks: staticcheck govulncheck gosec audit secret-scan sbom license-check container-scan

test-security-targets:
	sh scripts/tests/security-targets.sh

access-inventory:
	sh scripts/check-access-inventory.sh
