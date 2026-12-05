SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c

# Every starter is its own module; there is no root module and no go.work.
# Each target runs once per module, with GOWORK off, so every check verifies
# a starter against its real pinned (published) dependencies.
MODULES := cli-agent browser-app

GOWORK ?= off
GO := GOWORK=$(GOWORK) go
GOFMT := $(shell GOTOOLCHAIN=go1.26.11 $(GO) env GOROOT)/bin/gofmt
PIPEFAIL := set -o pipefail;

.PHONY: check test vet fmt fmt-check staticcheck tidy-check build web gonew-smoke

check: fmt-check tidy-check vet staticcheck web test build

test:
	@for m in $(MODULES); do echo "== $$m: go test -race"; (cd $$m && $(GO) test -race ./...); done

vet:
	@for m in $(MODULES); do echo "== $$m: go vet"; (cd $$m && $(GO) vet ./...); done

staticcheck:
	@for m in $(MODULES); do echo "== $$m: staticcheck"; (cd $$m && $(GO) run honnef.co/go/tools/cmd/staticcheck@v0.8.1 ./...); done

build:
	@for m in $(MODULES); do echo "== $$m: go build"; (cd $$m && $(GO) build ./...); done

fmt:
	$(PIPEFAIL) find . -type f -name '*.go' -not -path '*/node_modules/*' -print0 | xargs -0 $(GOFMT) -w

fmt-check:
	@$(PIPEFAIL) output="$$(mktemp)"; trap 'rm -f "$$output"' EXIT; \
		find . -type f -name '*.go' -not -path '*/node_modules/*' -print0 | xargs -0 $(GOFMT) -l >"$$output"; \
		if [[ -s "$$output" ]]; then cat "$$output"; exit 1; fi

# go.mod and go.sum must already be tidy: a starter is copied as-is by gonew.
tidy-check:
	@for m in $(MODULES); do echo "== $$m: go mod tidy -diff"; (cd $$m && $(GO) mod tidy -diff); done

# The browser-app SPA: install from the lockfile, typecheck, build into
# browser-app/web/dist (which go:embed picks up).
web:
	cd browser-app/web && npm ci --no-audit --no-fund && npm run typecheck && npm run build

# Template each starter from THIS checkout with gonew, exactly as a user
# would from the module proxy, and build the result. See scripts/gonew-smoke.sh.
gonew-smoke:
	./scripts/gonew-smoke.sh $(MODULES)
