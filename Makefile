SHELL := /bin/bash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
GO ?= go
GOLANGCI := $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

.PHONY: all build test race live lint gen check image site site-dev site-check

all: check build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/cirrus ./cmd/cirrus

test:
	$(GO) test ./...

race:
	$(GO) test -race -count=1 -timeout 20m ./...

# Tests against the real providers' APIs (network).
live:
	CIRRUS_LIVE=1 $(GO) test -count=1 -run Live ./internal/provider/...

lint:
	$(GO) vet ./...
	$(GOLANGCI) run ./...
	@test -z "$$(gofmt -l cmd internal migrations)" || (echo "gofmt needed:"; gofmt -l cmd internal migrations; exit 1)

# Regenerate committed files derived from code.
gen:
	$(GO) run ./cmd/cirrus openapi > api/openapi.yaml
	$(MAKE) web-types

check: lint race

# The container image: web interface and server in one static binary.
image:
	docker build --build-arg VERSION=$(VERSION) -t cirrus:dev .


# ---- Web interface (needs Node and pnpm) ----
WEB := cd web && pnpm

.PHONY: web web-types web-check e2e shots dev

web/node_modules: web/package.json web/pnpm-lock.yaml
	$(WEB) install --frozen-lockfile
	@touch $@

web: web/node_modules
	$(WEB) run build

web-types: web/node_modules
	$(WEB) run gen:api

web-check: web/node_modules
	$(WEB) run typecheck
	$(WEB) run lint
	$(WEB) run test

e2e: web build
	$(WEB) run e2e

# Regenerates the screenshots of the README and the site (site/public/screenshots) from the real web interface on
# invented data; no provider is asked for anything. Needs Chromium once: cd web && pnpm exec playwright install chromium
shots: web build
	$(WEB) run shots

# The server behind Vite's dev server, which reloads web changes at once.
# Sign-in works only at the address opened, so name it for other machines:
# make dev DEV_HOST=10.68.128.101 DEV_PORT=9595
DEV_HOST ?= 127.0.0.1
DEV_PORT ?= 5173
dev: web/node_modules
	@trap 'kill 0' EXIT; \
	DEV_PUBLIC=http://$(DEV_HOST):$(DEV_PORT) ./scripts/dev-backend.sh & \
	cd web && CIRRUS_API=http://127.0.0.1:8097 pnpm exec vite --host $(DEV_HOST) --port $(DEV_PORT) --strictPort

# ---- Documentation website (site/, VitePress; needs Node and pnpm) ----
# Built from docs/, CONTRIBUTING.md, SECURITY.md and api/openapi.yaml; the build fails on a dead link.
# Output: site/.vitepress/dist.

site:
	cd site && pnpm install --frozen-lockfile && pnpm run build

# The screenshot references alone, without a build.
site-check:
	cd site && pnpm run check:shots

site-dev:
	cd site && pnpm install --frozen-lockfile && pnpm run dev
