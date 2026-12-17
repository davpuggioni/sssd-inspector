# Makefile — one command that mirrors CI.
#
# The CI workflow is the definition of "green". This file exists so a
# contributor can reproduce it locally instead of rebuilding the sequence by
# hand from .github/workflows/ci.yml, and so a check added to CI cannot be left
# out of the local run.
#
# Notes:
#   - frontend/dist is generated and gitignored, but it is embedded with
#     //go:embed all:frontend/dist: it MUST exist before any Go command
#     compiles package main. Every target that builds or tests Go depends on
#     web-build.
#   - The GUI binary links GTK/WebKit; `make build` needs the development
#     packages (see README). `make check` does not build the GUI binary — the
#     tests do — so it works on a machine without them.
SHELL := /bin/bash
GO ?= go
NPM ?= npm
BIN := bin

# Tests that need no argument from the user.
.PHONY: check fmt vet web-build web-test build build-cli test test-cli race smoke smoke-gui check-race bench bindings

# Regenerate frontend/wailsjs after an App method or model changes. The
# generator is the Wails version go.mod pins, read from the module here rather
# than repeated: another version reorders go/models.ts wholesale (the same
# classes in a different order), so the real API change disappears into churn.
# The generator also writes the runtime helpers 0755 while they are tracked
# 0644.
WAILS_PKG := github.com/wailsapp/wails/v2

bindings:
	$(GO) run $(WAILS_PKG)/cmd/wails@$$($(GO) list -m -f '{{.Version}}' $(WAILS_PKG)) generate module
	chmod 644 frontend/wailsjs/runtime/*

# gofmt check. node_modules and the frontend tree are third-party or TS.
fmt:
	@bad=$$(gofmt -l . | grep -v '^node_modules' | grep -v '/frontend/' || true); \
	if [ -n "$$bad" ]; then echo "not gofmt-clean:"; echo "$$bad"; exit 1; fi

# Both build modes: the static CLI (build tag cli) and the Wails GUI.
vet:
	$(GO) vet ./...
	$(GO) vet -tags cli ./...

# Dependencies are installed once; `npm ci` on every run would make the local
# loop slower than the CI is.
frontend/node_modules:
	cd frontend && $(NPM) ci --no-audit --no-fund

web-build: frontend/node_modules
	cd frontend && $(NPM) run build

web-test: frontend/node_modules
	cd frontend && $(NPM) test

# Tags the Wails Go build needs: desktop+production are the equivalent of the
# wails CLI release build, webkit2_41 selects webkit2gtk-4.1 (as build_release.sh
# does). Without them the binary compiles but exits at startup with "Wails
# applications will not build without the correct build tags".
GUI_TAGS := desktop production webkit2_41

build: web-build
	mkdir -p $(BIN)
	$(GO) build -tags "$(GUI_TAGS)" -o $(BIN)/sssd-inspector .
	$(GO) build -tags cli -o $(BIN)/sssd-inspector-cli .

build-cli: web-build
	mkdir -p $(BIN)
	$(GO) build -tags cli -o $(BIN)/sssd-inspector-cli .

test: web-build
	$(GO) test ./...

test-cli: web-build
	$(GO) test -tags cli ./...

# The race detector on both build modes, with the shuffled order the CI uses.
race: web-build
	$(GO) test -race -count=1 ./...
	$(GO) test -race -count=1 -tags cli ./...

# The same two smoke tests the CI runs, in a temporary directory so the
# repository is never littered with _report.* files.
smoke: build-cli
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	$(BIN)/sssd-inspector-cli -analyze ./kb_articles -json >"$$tmp/smoke.json" 2>/dev/null || true; \
	if [ ! -s "$$tmp/smoke.json" ]; then echo "smoke: -analyze wrote no JSON"; exit 1; fi; \
	$(BIN)/sssd-inspector-cli -v | grep -q "version" || { echo "smoke: -v printed no version"; exit 1; }; \
	mkdir -p "$$tmp/rawlogs"; \
	printf '%s\n' \
	  '(2026-09-18 10:00:01): [sssd[be[ldap_id]]] Connection failed: Clock skew too great' \
	  '(2026-09-18 10:00:03): [sssd[be[ldap_id]]] Domain [example.test] is offline' \
	  > "$$tmp/rawlogs/sssd_example.test.log"; \
	( cd "$$tmp" && "$(CURDIR)/$(BIN)/sssd-inspector-cli" -logdir "$$tmp/rawlogs" -json -anonymize >"$$tmp/logdir.out" 2>&1 ); \
	if [ ! -s "$$tmp/rawlogs_report.json" ]; then echo "smoke: -logdir wrote no report"; exit 1; fi; \
	grep -q "Clock skew" "$$tmp/logdir.out" || { echo "smoke: -logdir did not detect the error"; exit 1; }; \
	if grep -q "example.test" "$$tmp/rawlogs_report.json"; then echo "smoke: -anonymize leaked the domain"; exit 1; fi; \
	grep -q "example.com" "$$tmp/rawlogs_report.json" || { echo "smoke: -anonymize did not replace the domain"; exit 1; }; \
	$(BIN)/sssd-inspector-cli -h 2>&1 | grep -q -- "-logdir" || { echo "smoke: -logdir missing from usage"; exit 1; }; \
	echo "smoke: both CLI paths answered"

# The window in headless Chromium: the six scenes of scripts/gui-smoke.mjs run
# against the built bundle and a report the CLI has just produced, so the rows
# the report renders are exercised end to end. It stays out of `check` so a
# local run needs no browser; the CI job installs Chromium and runs this target.
smoke-gui: build-cli
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	( cd "$$tmp" && "$(CURDIR)/$(BIN)/sssd-inspector-cli" -analyze "$(CURDIR)/testdata/scenarios/samba-idmap-divergent/input" -json -anonymize >/dev/null 2>&1 ); \
	report="$$tmp/input_report.json"; \
	if [ ! -s "$$report" ]; then echo "smoke-gui: the CLI wrote no report"; exit 1; fi; \
	browser=$${CHROME_BIN:-$$(command -v chromium || command -v chromium-browser || command -v google-chrome || true)}; \
	if [ -z "$$browser" ]; then echo "smoke-gui: no chromium found; install one or set CHROME_BIN"; exit 1; fi; \
	cd frontend && CHROME_BIN="$$browser" $(NPM) run smoke:gui -- --report "$$report" --out "$$tmp/gui"

# Everything CI runs, in the same order.
check: fmt vet web-test test test-cli smoke
	@echo "check: all green"

# Convenience: the slow checks on their own.
check-race: race
	@echo "race: all green"

# Benchmarks are not a gate; they are how a regression gets a number.
bench: web-build
	$(GO) test -run '^$$' -bench . -benchmem ./...
