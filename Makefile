GO ?= go
# GOEXE is ".exe" on Windows and empty elsewhere. Without it a native Windows
# build produces an extension-less file that the shell refuses to execute.
# Run make from Git Bash (or any sh-providing shell) on Windows — the recipes
# below are POSIX sh, not cmd.exe.
GOEXE ?= $(shell $(GO) env GOEXE)
BIN_DIR ?= bin
DIST_DIR ?= dist
VERSION_FILE ?= VERSION.txt
WORKSPACE_DIR ?= ./workspace
API_ADDR ?= 127.0.0.1:43180
SERVER_URL ?= http://$(API_ADDR)
CHAT_MSG ?= hello
SESSION ?=
PKG ?= ./...
TEST_NAME ?=
HEARTBEAT_INTERVAL ?= 30s
MAX_HEARTBEATS ?= 0
COVER_OUT ?= coverage.out
COVER_OUT_DIFF ?= coverage.diff.out
COVER_MIN ?= 60
DIFF_COVER_MIN ?= 80
DIFF_HEAD ?=
GOLANGCI_LINT_VERSION ?= v2.15.0
# golangci-lint's bundled go/types reads the running Go toolchain's
# standard library export data and rejects a newer format than it knows —
# an installed Go ahead of go.mod's `go` directive (GOTOOLCHAIN=auto only
# upgrades, never downgrades) fails with "export data version N is greater
# than maximum supported version" before a single file is linted. Pin the
# toolchain this one invocation uses to exactly what go.mod declares (what
# CI's setup-go already installs via go-version-file), so lint-diff/lint
# behave the same regardless of which Go is ambient on a given machine;
# GOTOOLCHAIN=goX.Y.Z downloads that version on first use if missing.
# A `toolchain` line wins over the `go` directive: golangci-lint targets the
# toolchain version too, and refuses one newer than the Go it was built with.
GOLANGCI_LINT_GO ?= $(or $(shell $(GO) mod edit -json | sed -n 's/^[[:space:]]*"Toolchain": "\(go[^"]*\)".*/\1/p'),go$(shell $(GO) list -m -f '{{.GoVersion}}'))
GOLANGCI_LINT ?= GOTOOLCHAIN=$(GOLANGCI_LINT_GO) $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
TARS_CONFIG ?= ./workspace/config/tars.config.yaml
ROOT_DIR := $(abspath .)
TARS_BIN := $(abspath $(BIN_DIR)/tars$(GOEXE))
LAUNCH_AGENTS_DIR ?= $(HOME)/Library/LaunchAgents
LAUNCHCTL_DOMAIN ?= gui/$(shell id -u)
SERVER_LABEL ?= io.tars.server
ASSISTANT_LABEL ?= io.tars.assistant
SERVER_PLIST ?= $(LAUNCH_AGENTS_DIR)/$(SERVER_LABEL).plist
ASSISTANT_PLIST ?= $(LAUNCH_AGENTS_DIR)/$(ASSISTANT_LABEL).plist
SERVER_STDOUT_LOG ?= $(HOME)/Library/Logs/tars-server.out.log
SERVER_STDERR_LOG ?= $(HOME)/Library/Logs/tars-server.err.log
ASSISTANT_STDOUT_LOG ?= $(HOME)/Library/Logs/tars-assistant.out.log
ASSISTANT_STDERR_LOG ?= $(HOME)/Library/Logs/tars-assistant.err.log
LAUNCH_PATH ?= /opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin
ASSISTANT_SERVER_URL ?= $(SERVER_URL)
ASSISTANT_HOTKEY ?= Ctrl+Option+Space
ASSISTANT_AUDIO_INPUT ?= default
ASSISTANT_WHISPER_BIN ?= /opt/homebrew/bin/whisper-cli
ASSISTANT_OS_LOCALE ?= $(strip $(or $(LC_ALL),$(LANG),$(shell /usr/bin/defaults read -g AppleLocale 2>/dev/null)))
ASSISTANT_WHISPER_LANGUAGE ?= $(strip $(shell python3 -c 'import sys; locale=(sys.argv[1] if len(sys.argv) > 1 else "").strip().lower(); print("ko" if locale.startswith("ko") else "en" if locale.startswith("en") else "ja" if locale.startswith("ja") else "zh" if locale.startswith(("zh_cn","zh-hans","zh-chs","zh_tw","zh-hant","zh-cht")) else "auto")' '$(ASSISTANT_OS_LOCALE)'))
ASSISTANT_FFMPEG_BIN ?= /opt/homebrew/bin/ffmpeg
ASSISTANT_TTS_BIN ?= /usr/bin/say
ASSISTANT_API_TOKEN ?= $(TARS_API_TOKEN)
VERSION ?= $(strip $(shell test -f "$(VERSION_FILE)" && tr -d '[:space:]' < "$(VERSION_FILE)" || printf 'dev'))
GIT_COMMIT ?= $(strip $(shell git rev-parse --short HEAD 2>/dev/null || printf 'unknown'))
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
BUILDINFO_PKG ?= github.com/devlikebear/tars/internal/buildinfo
comma := ,
CGO_LDFLAGS_EXTRA := $(if $(filter darwin,$(shell uname -s 2>/dev/null | tr A-Z a-z)),-Wl$(comma)-no_warn_duplicate_libraries,)
GO_LDFLAGS ?= -X $(BUILDINFO_PKG).Version=$(VERSION) -X $(BUILDINFO_PKG).Commit=$(GIT_COMMIT) -X $(BUILDINFO_PKG).Date=$(BUILD_DATE)
RELEASE_GOOS ?= $(shell $(GO) env GOOS)
RELEASE_GOARCH ?= $(shell $(GO) env GOARCH)
# Release archives use the no-CGO fallback path so darwin packaging does not
# depend on Objective-C hotkey bindings during CI cross-builds.
RELEASE_CGO_ENABLED ?= 0
# Windows archives are zips holding tars.exe, as internal/release's
# AssetArchiveName and install.ps1 expect; every other platform gets a tarball.
RELEASE_EXE := $(if $(filter windows,$(RELEASE_GOOS)),.exe,)
RELEASE_ARCHIVE_EXT := $(if $(filter windows,$(RELEASE_GOOS)),.zip,.tar.gz)
RELEASE_ARCHIVE_NAME ?= tars_$(VERSION)_$(RELEASE_GOOS)_$(RELEASE_GOARCH)$(RELEASE_ARCHIVE_EXT)
RELEASE_STAGE_DIR ?= $(DIST_DIR)/release-$(RELEASE_GOOS)-$(RELEASE_GOARCH)
AGENT_HARNESS_PACK ?= testdata/agent-harness/scenarios.json
AGENT_HARNESS_MODE ?= deterministic
AGENT_HARNESS_JSONL ?= -
AGENT_HARNESS_MARKDOWN ?=
AGENT_HARNESS_VERSION ?= $(VERSION)
AGENT_HARNESS_COMMIT ?= $(GIT_COMMIT)

.DEFAULT_GOAL := help

.PHONY: help \
	test test-v test-one test-nocache test-race test-cover test-cover-check test-diff test-cover-diff \
	agent-harness-eval agent-harness-baseline \
	build build-bins windows-build-check windows-test release-asset release-archive console-e2e-server clean tidy fmt vet lint \
	lint-diff arch-check api-snapshot api-check ci-static-analysis-check github-actions-hardening-check codeql-workflow-check ci-changes-test \
	ensure-console-assets console-install console-build console-e2e console-e2e-unlocked console-screenshots \
	desktop-test desktop-build desktop-package desktop-server \
	browser-install \
	install install-server install-assistant uninstall uninstall-server uninstall-assistant reinstall \
	restart restart-server restart-assistant reload-config reload-server-config reload-assistant-config \
	logs logs-server logs-server-err logs-assistant logs-assistant-err \
	dev-serve dev-serve-once dev-serve-loop dev-chat dev-heartbeat dev-tars dev-console \
	api-status api-sessions api-compact api-chat api-heartbeat smoke-auth \
	security-scan \
	run-serve

help:
	@echo "Usage:"
	@echo "  make <target> [VAR=value]"
	@echo ""
	@echo "Common vars:"
	@echo "  PKG=./... TEST_NAME=TestRun_ChatMessage CHAT_MSG='hello'"
	@echo "  DIFF_BASE=<sha> DIFF_HEAD=<sha> COVER_MIN=$(COVER_MIN) DIFF_COVER_MIN=$(DIFF_COVER_MIN)"
	@echo "  WORKSPACE_DIR=./workspace API_ADDR=127.0.0.1:43180 SERVER_URL=http://127.0.0.1:43180"
	@echo "  TARS_CONFIG=./config/default.yaml ASSISTANT_API_TOKEN=... LAUNCH_PATH=$(LAUNCH_PATH)"
	@echo "  ASSISTANT_WHISPER_LANGUAGE=$(ASSISTANT_WHISPER_LANGUAGE) (derived from locale; override with VAR=value)"
	@echo ""
	@echo "Test targets:"
	@echo "  make test          - go test $(PKG)"
	@echo "  make test-v        - verbose tests"
	@echo "  make test-one      - single test by TEST_NAME in PKG"
	@echo "  make test-nocache  - disable go test cache"
	@echo "  make test-race     - run race detector"
	@echo "  make test-cover    - write coverage to $(COVER_OUT)"
	@echo "  make test-cover-check - require total coverage >= COVER_MIN ($(COVER_MIN)%)"
	@echo "  make test-diff     - test changed Go packages + coverage check against DIFF_BASE"
	@echo "  make test-cover-diff - require changed-line coverage >= DIFF_COVER_MIN ($(DIFF_COVER_MIN)%)"
	@echo "  make windows-test  - run the suite the way the CI Windows job does (run this on Windows)"
	@echo "  make agent-harness-eval - run the deterministic agent/harness scenario pack"
	@echo "  make agent-harness-baseline - write versioned JSONL + Markdown baseline reports"
	@echo ""
	@echo "Build/quality targets:"
	@echo "  make build         - go build ./..."
	@echo "  make build-bins    - build cmd binaries to $(BIN_DIR)"
	@echo "  make release-asset - build a versioned release archive to $(DIST_DIR)"
	@echo "  make console-install - npm ci in frontend/console"
	@echo "  make console-build - build the embedded Svelte console assets"
	@echo "  make console-e2e   - Playwright E2E: rebuild console, run tars serve + mock LLM"
	@echo "  make console-screenshots - capture README/tars-site screenshots + demo video (not CI)"
	@echo "  make desktop-test  - vet + test the desktop shell module (desktop/)"
	@echo "  make desktop-build - build the desktop shell to $(BIN_DIR)/tars-desktop"
	@echo "  make desktop-package DESKTOP_GOOS=... DESKTOP_GOARCH=... - desktop release archive to $(DIST_DIR)"
	@echo "  make browser-install - npm ci + playwright chromium install"
	@echo "  make install       - build $(TARS_BIN) and (re)install io.tars.server + io.tars.assistant launch agents"
	@echo "  make uninstall     - stop and remove io.tars.server + io.tars.assistant launch agents"
	@echo "  make reinstall     - uninstall then install launch agents"
	@echo "  make restart       - restart io.tars.server + io.tars.assistant without rebuilding"
	@echo "  make reload-config - reload current config by restarting launch agents"
	@echo "  make logs          - tail current server + assistant stdout logs"
	@echo "  make logs-server   - tail server stdout log"
	@echo "  make logs-server-err - tail server stderr log"
	@echo "  make logs-assistant - tail assistant stdout log"
	@echo "  make logs-assistant-err - tail assistant stderr log"
	@echo "  make fmt           - go fmt ./..."
	@echo "  make fmt-check     - fail when any file needs gofmt (CI guard)"
	@echo "  make vet           - go vet ./..."
	@echo "  make lint          - golangci-lint ./... (includes revive)"
	@echo "  make lint-diff     - golangci-lint only new issues since DIFF_BASE (adds errcheck/staticcheck)"
	@echo "  make arch-check    - verify the core/app layer boundary"
	@echo "  make api-check     - fail when the checked-in pkg/* API snapshot is stale"
	@echo "  make api-snapshot  - regenerate docs/public-api-surface.txt"
	@echo "  make ci-static-analysis-check - verify CI static-analysis guardrails"
	@echo "  make github-actions-hardening-check - verify GitHub Actions security hardening guardrails"
	@echo "  make codeql-workflow-check - verify CodeQL code-scanning workflow guardrails"
	@echo "  make ci-changes-test - test the script that decides which CI jobs a change needs"
	@echo "  make tidy          - go mod tidy"
	@echo "  make clean         - remove build artifacts"
	@echo ""
	@echo "Run targets:"
	@echo "  make dev-serve     - run server via tars serve (API mode)"
	@echo "  make dev-serve-once - run one heartbeat via tars serve"
	@echo "  make dev-serve-loop - run heartbeat loop via tars serve"
	@echo "  make dev-console   - run Go server + Vite dev server (hot-reload, no build needed)"
	@echo "  make dev-chat      - run Go client (cmd/tars)"
	@echo "  make dev-tars      - run Go client (cmd/tars)"
	@echo "  make dev-heartbeat - call heartbeat run-once via API"
	@echo ""
	@echo "API helpers:"
	@echo "  make api-status    - GET /v1/status"
	@echo "  make api-sessions  - GET /v1/sessions"
	@echo "  make api-compact   - POST /v1/compact"
	@echo "  make api-chat      - POST /v1/chat with CHAT_MSG"
	@echo "  make api-heartbeat - POST /v1/heartbeat/run-once"
	@echo "  make smoke-auth    - auth/role smoke test (requires USER_TOKEN, ADMIN_TOKEN)"
	@echo "  make security-scan - scan tracked files/history for secrets and local-path leaks"
	@echo ""
test:
	$(GO) test $(PKG)

test-v:
	$(GO) test -v $(PKG)

test-one:
	$(GO) test -v -run "$(TEST_NAME)" $(PKG)

test-nocache:
	$(GO) test -count=1 $(PKG)

test-race:
	$(GO) test -race $(PKG)

test-cover:
	$(GO) test -coverprofile=$(COVER_OUT) $(PKG)

test-cover-check:
	$(GO) test -coverprofile=$(COVER_OUT) $(PKG)
	GO="$(GO)" ./scripts/check_coverage.sh "$(COVER_OUT)" "$(COVER_MIN)"

test-diff:
	GO="$(GO)" DIFF_HEAD="$(DIFF_HEAD)" COVER_OUT="$(COVER_OUT_DIFF)" COVER_MIN="$(COVER_MIN)" ./scripts/go_test_diff.sh

test-cover-diff:
	GO="$(GO)" DIFF_HEAD="$(DIFF_HEAD)" COVER_OUT="$(COVER_OUT_DIFF)" COVER_MIN="" ./scripts/go_test_diff.sh
	GO="$(GO)" DIFF_HEAD="$(DIFF_HEAD)" ./scripts/check_diff_coverage.sh "$(COVER_OUT_DIFF)" "$(DIFF_COVER_MIN)"

agent-harness-eval:
	$(GO) run ./cmd/agentharness-eval \
		--mode "$(AGENT_HARNESS_MODE)" \
		--pack "$(AGENT_HARNESS_PACK)" \
		--version "$(AGENT_HARNESS_VERSION)" \
		--commit "$(AGENT_HARNESS_COMMIT)" \
		--jsonl "$(AGENT_HARNESS_JSONL)" \
		--markdown "$(AGENT_HARNESS_MARKDOWN)"

agent-harness-baseline:
	$(MAKE) agent-harness-eval \
		AGENT_HARNESS_JSONL="docs/agent-harness/baseline-v$(AGENT_HARNESS_VERSION).jsonl" \
		AGENT_HARNESS_MARKDOWN="docs/agent-harness/baseline-v$(AGENT_HARNESS_VERSION).md"

build: ensure-console-assets
	mkdir -p $(BIN_DIR)
	CGO_LDFLAGS="$(CGO_LDFLAGS_EXTRA)" $(GO) build -ldflags "$(GO_LDFLAGS)" -o $(BIN_DIR)/tars$(GOEXE) ./cmd/tars

build-bins: ensure-console-assets
	mkdir -p $(BIN_DIR)
	CGO_LDFLAGS="$(CGO_LDFLAGS_EXTRA)" $(GO) build -ldflags "$(GO_LDFLAGS)" -o $(BIN_DIR)/tars$(GOEXE) ./cmd/tars

# windows-build-check cross-compiles the whole module for Windows. tars' own
# test job runs on Linux only, so this is what keeps unix-only syscalls from
# creeping back in — both in the public packages downstream consumers import
# (linetta's desktop engine imports pkg/llm and pkg/session and ships a Windows
# build) and in cmd/tars itself, which is buildable on Windows as of the
# platform splits in internal/onboarding, internal/ops, and internal/tarsserver.
windows-build-check:
	GOOS=windows GOARCH=amd64 $(GO) build ./...

# windows-test runs the suite the way the CI Windows job does. It only means
# anything when run on Windows — elsewhere it just runs most of the suite with
# a few tests skipped for no reason.
windows-test:
	GO="$(GO)" ./scripts/windows_test.sh

# ensure-console-assets bootstraps the embedded Svelte console only
# when the dist/ directory is empty (e.g. fresh clone, dev build).
# Once assets exist subsequent `make build` calls are Go-only and
# stay fast. To force a rebuild after editing Svelte sources, run
# `make console-build` explicitly.
ensure-console-assets:
	@if [ ! -f internal/tarsserver/consoleassets/dist/index.html ]; then \
		echo "console assets missing — running console-build (this only happens once)"; \
		$(MAKE) console-build; \
	fi

console-install:
	cd frontend/console && npm ci --ignore-scripts

console-build: console-install
	cd frontend/console && npm run build

# console-e2e drives the console in Chromium against `go run ./cmd/tars serve`
# with freshly built embedded assets, a throwaway workspace, and the
# deterministic mock LLM in frontend/console/e2e/mock-llm.mjs. Needs the
# Playwright browser once: `cd frontend/console && ./node_modules/.bin/playwright install chromium`.
# The whole run (build included) holds the machine-wide console-e2e lock
# (frontend/console/scripts/e2e-lock.mjs, internal/machinelock): a second run
# on this computer waits for it, saying which pid it waits for. The nested
# npm run test:e2e passes through with the same TARS_E2E_LOCK_HOLDER.
console-e2e:
	node frontend/console/scripts/e2e-lock.mjs -- $(MAKE) console-e2e-unlocked

console-e2e-unlocked: console-build
	cd frontend/console && npm run test:e2e

# console-screenshots captures README/tars-site media: it walks the console
# in Chromium (playwright.capture.config.ts + e2e/capture/capture.spec.ts),
# saving named PNGs and a recorded video, then scripts/process_captures.sh
# converts them into docs/screenshots/*.webp and a demo mp4/webm/poster.
# Not part of console-e2e or CI — run by hand when the UI has changed
# enough to need new marketing media, then review the output by eye.
console-screenshots: console-build
	cd frontend/console && npx playwright test -c playwright.capture.config.ts
	./scripts/process_captures.sh

# Build once for all CI shards. Local console-e2e still uses go run.
console-e2e-server:
	test -f internal/tarsserver/consoleassets/dist/index.html
	$(GO) build -tags e2e -o bin/tars-e2e ./cmd/tars

release-asset: console-build
	$(MAKE) release-archive

# CI builds the console once before packaging all target architectures.
release-archive:
	test -f internal/tarsserver/consoleassets/dist/index.html
	mkdir -p "$(DIST_DIR)"
	rm -rf "$(RELEASE_STAGE_DIR)"
	mkdir -p "$(RELEASE_STAGE_DIR)/share/tars"
	CGO_ENABLED=$(RELEASE_CGO_ENABLED) GOOS=$(RELEASE_GOOS) GOARCH=$(RELEASE_GOARCH) $(GO) build -ldflags "$(GO_LDFLAGS)" -o "$(RELEASE_STAGE_DIR)/tars$(RELEASE_EXE)" ./cmd/tars
	@if [ -d "./skills" ]; then cp -R "./skills" "$(RELEASE_STAGE_DIR)/share/tars/skills"; fi
	@if [ -d "./plugins" ]; then cp -R "./plugins" "$(RELEASE_STAGE_DIR)/share/tars/plugins"; fi
	rm -f "$(DIST_DIR)/$(RELEASE_ARCHIVE_NAME)"
ifeq ($(RELEASE_GOOS),windows)
	cd "$(RELEASE_STAGE_DIR)" && zip -qr "$(abspath $(DIST_DIR))/$(RELEASE_ARCHIVE_NAME)" tars.exe share
else
	tar -C "$(RELEASE_STAGE_DIR)" -czf "$(DIST_DIR)/$(RELEASE_ARCHIVE_NAME)" tars share
endif

# The desktop shell (desktop/) is its own Go module so the webview toolkit
# stays out of the server's dependency graph; `go test ./...` at the root does
# not reach it. On Linux it needs the GTK 4 and WebKitGTK 6.0 headers
# (libgtk-4-dev libwebkitgtk-6.0-dev); see desktop/README.md.
DESKTOP_GOOS ?= $(shell $(GO) env GOOS)
DESKTOP_GOARCH ?= $(shell $(GO) env GOARCH)

desktop-test:
	cd desktop && $(GO) vet ./... && $(GO) test ./...

desktop-build:
	mkdir -p $(BIN_DIR)
	cd desktop && $(GO) build -ldflags "-X main.version=$(VERSION)" -o ../$(BIN_DIR)/tars-desktop$(GOEXE) .

desktop-package:
	./scripts/desktop_package.sh "$(DESKTOP_GOOS)" "$(DESKTOP_GOARCH)" "$(VERSION)" "$(DIST_DIR)"

# The tars server TARS.app ships in Contents/Helpers (macOS). Built like the
# release archive's (no cgo, so it cross-compiles to the other architecture);
# scripts/desktop_package.sh runs this unless DESKTOP_SERVER_BINARY names a
# server that is already built.
DESKTOP_SERVER_OUT ?= $(DIST_DIR)/desktop-server/tars
desktop-server: ensure-console-assets
	mkdir -p "$(dir $(DESKTOP_SERVER_OUT))"
	CGO_ENABLED=$(RELEASE_CGO_ENABLED) GOOS=$(DESKTOP_GOOS) GOARCH=$(DESKTOP_GOARCH) $(GO) build -ldflags "$(GO_LDFLAGS)" -o "$(DESKTOP_SERVER_OUT)" ./cmd/tars

browser-install:
	npm ci --ignore-scripts
	npx playwright install chromium

install: install-server install-assistant

install-server: build-bins
	@mkdir -p "$(LAUNCH_AGENTS_DIR)" "$(HOME)/Library/Logs"
	@{ \
		printf '%s\n' \
			'<?xml version="1.0" encoding="UTF-8"?>' \
			'<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
			'<plist version="1.0">' \
			'<dict>' \
			'  <key>Label</key><string>$(SERVER_LABEL)</string>' \
			'  <key>ProgramArguments</key>' \
			'  <array>' \
			'    <string>$(TARS_BIN)</string>' \
			'    <string>serve</string>' \
			'    <string>--config</string>' \
			'    <string>$(abspath $(TARS_CONFIG))</string>' \
			'  </array>' \
			'  <key>WorkingDirectory</key><string>$(ROOT_DIR)</string>' \
			'  <key>RunAtLoad</key><true/>' \
			'  <key>KeepAlive</key><true/>' \
			'  <key>StandardOutPath</key><string>$(SERVER_STDOUT_LOG)</string>' \
			'  <key>StandardErrorPath</key><string>$(SERVER_STDERR_LOG)</string>' \
			'  <key>EnvironmentVariables</key>' \
			'  <dict>' \
			'    <key>PATH</key><string>$(LAUNCH_PATH)</string>' \
			'  </dict>' \
			'</dict>' \
			'</plist>'; \
	} > "$(SERVER_PLIST)"
	@launchctl bootout "$(LAUNCHCTL_DOMAIN)" "$(SERVER_PLIST)" >/dev/null 2>&1 || true
	@launchctl bootstrap "$(LAUNCHCTL_DOMAIN)" "$(SERVER_PLIST)"
	@launchctl kickstart -k "$(LAUNCHCTL_DOMAIN)/$(SERVER_LABEL)"

install-assistant: build-bins
	@mkdir -p "$(LAUNCH_AGENTS_DIR)" "$(HOME)/Library/Logs"
	@"$(TARS_BIN)" assistant install-launchagent \
		--server-url "$(ASSISTANT_SERVER_URL)" \
		--workspace-dir "$(abspath $(WORKSPACE_DIR))" \
		--hotkey "$(ASSISTANT_HOTKEY)" \
		--audio-input "$(ASSISTANT_AUDIO_INPUT)" \
		--whisper-bin "$(ASSISTANT_WHISPER_BIN)" \
		--whisper-language "$(ASSISTANT_WHISPER_LANGUAGE)" \
		--ffmpeg-bin "$(ASSISTANT_FFMPEG_BIN)" \
		--tts-bin "$(ASSISTANT_TTS_BIN)" \
		--label "$(ASSISTANT_LABEL)" \
		--plist-path "$(ASSISTANT_PLIST)" \
		--stdout-log "$(ASSISTANT_STDOUT_LOG)" \
		--stderr-log "$(ASSISTANT_STDERR_LOG)" \
		$(if $(ASSISTANT_API_TOKEN),--api-token "$(ASSISTANT_API_TOKEN)",) \
		--load

uninstall: uninstall-assistant uninstall-server

uninstall-server:
	@launchctl bootout "$(LAUNCHCTL_DOMAIN)" "$(SERVER_PLIST)" >/dev/null 2>&1 || true
	@rm -f "$(SERVER_PLIST)"

uninstall-assistant:
	@launchctl bootout "$(LAUNCHCTL_DOMAIN)" "$(ASSISTANT_PLIST)" >/dev/null 2>&1 || true
	@rm -f "$(ASSISTANT_PLIST)"

reinstall: uninstall install

restart: restart-server restart-assistant

restart-server:
	@launchctl kickstart -k "$(LAUNCHCTL_DOMAIN)/$(SERVER_LABEL)"

restart-assistant:
	@launchctl kickstart -k "$(LAUNCHCTL_DOMAIN)/$(ASSISTANT_LABEL)"

reload-config: reload-server-config reload-assistant-config

reload-server-config: restart-server

reload-assistant-config: restart-assistant

logs:
	@mkdir -p "$(HOME)/Library/Logs"
	@touch "$(SERVER_STDOUT_LOG)" "$(ASSISTANT_STDOUT_LOG)"
	@tail -f "$(SERVER_STDOUT_LOG)" "$(ASSISTANT_STDOUT_LOG)"

logs-server:
	@mkdir -p "$(HOME)/Library/Logs"
	@touch "$(SERVER_STDOUT_LOG)"
	@tail -f "$(SERVER_STDOUT_LOG)"

logs-server-err:
	@mkdir -p "$(HOME)/Library/Logs"
	@touch "$(SERVER_STDERR_LOG)"
	@tail -f "$(SERVER_STDERR_LOG)"

logs-assistant:
	@mkdir -p "$(HOME)/Library/Logs"
	@touch "$(ASSISTANT_STDOUT_LOG)"
	@tail -f "$(ASSISTANT_STDOUT_LOG)"

logs-assistant-err:
	@mkdir -p "$(HOME)/Library/Logs"
	@touch "$(ASSISTANT_STDERR_LOG)"
	@tail -f "$(ASSISTANT_STDERR_LOG)"

dev-serve:
	$(GO) run ./cmd/tars serve --verbose $(if $(TARS_CONFIG),--config $(TARS_CONFIG),) --workspace-dir $(WORKSPACE_DIR) --api-addr $(API_ADDR) $(ARGS)

dev-serve-once:
	$(GO) run ./cmd/tars serve --verbose --run-once $(if $(TARS_CONFIG),--config $(TARS_CONFIG),) --workspace-dir $(WORKSPACE_DIR) $(ARGS)

dev-serve-loop:
	$(GO) run ./cmd/tars serve --verbose --run-loop $(if $(TARS_CONFIG),--config $(TARS_CONFIG),) --heartbeat-interval $(HEARTBEAT_INTERVAL) --max-heartbeats $(MAX_HEARTBEATS) --workspace-dir $(WORKSPACE_DIR) $(ARGS)

# dev-console runs Vite directly rather than through `npm run dev`, and execs
# it so the background job's PID is Vite itself. One targeted kill then stops
# it on every platform. The previous cleanup was `kill 0`, which signals the
# whole process group - under Git Bash on Windows that takes the calling
# shell down with it.
#
# The direct invocation is equivalent to the "dev" script in
# frontend/console/package.json; keep the two in step.
dev-console: console-install
	@echo "Starting Vite dev server (hot-reload) + Go API server..."
	@echo "  Console: http://$(API_ADDR)/console"
	@echo "  Vite:    http://127.0.0.1:5173 (proxied via Go server)"
	@echo ""
	@( cd frontend/console && exec ./node_modules/.bin/vite ) & \
	vite_pid=$$!; \
	trap 'kill $$vite_pid 2>/dev/null || true' EXIT INT TERM; \
	echo "Waiting for Vite on port 5173..."; \
	for i in $$(seq 1 30); do \
		if curl -s -o /dev/null http://127.0.0.1:5173 2>/dev/null; then break; fi; \
		sleep 1; \
	done; \
	echo "Vite ready — starting Go server"; \
	TARS_CONSOLE_DEV_URL=http://127.0.0.1:5173 \
	TARS_API_AUTH_MODE=off \
	TARS_DASHBOARD_AUTH_MODE=off \
	TARS_API_ALLOW_INSECURE_LOCAL_AUTH=true \
	$(GO) run ./cmd/tars serve --verbose \
		$(if $(TARS_CONFIG),--config $(TARS_CONFIG),) \
		--workspace-dir $(WORKSPACE_DIR) --api-addr $(API_ADDR) $(ARGS)

dev-chat:
	$(GO) run ./cmd/tars --server-url $(SERVER_URL) $(if $(SESSION),--session $(SESSION),) $(ARGS)

dev-tars:
	$(GO) run ./cmd/tars --server-url $(SERVER_URL) $(if $(SESSION),--session $(SESSION),) $(ARGS)

dev-heartbeat:
	curl -sS -X POST $(SERVER_URL)/v1/heartbeat/run-once

api-status:
	curl -sS $(SERVER_URL)/v1/status

api-sessions:
	curl -sS $(SERVER_URL)/v1/sessions

api-compact:
	curl -sS -X POST $(SERVER_URL)/v1/compact

api-chat:
	curl -sS -N -X POST $(SERVER_URL)/v1/chat \
		-H "Content-Type: application/json" \
		-d "{\"message\":\"$(CHAT_MSG)\"}"

api-heartbeat:
	curl -sS -X POST $(SERVER_URL)/v1/heartbeat/run-once

smoke-auth:
	./scripts/smoke_auth_workspace.sh

security-scan:
	./scripts/security_scan.sh

fmt:
	$(GO) fmt ./...

fmt-check:
	@drift="$$(gofmt -l . 2>/dev/null)"; \
	if [ -n "$$drift" ]; then \
		echo "gofmt drift in:" >&2; \
		echo "$$drift" | sed 's/^/  /' >&2; \
		echo "run 'make fmt' and commit the result" >&2; \
		exit 1; \
	fi; \
	echo "[fmt-check] no gofmt drift"

vet:
	$(GO) vet ./...

lint:
	$(GOLANGCI_LINT) run ./...

lint-diff:
	@base="$${DIFF_BASE:-$$(./scripts/diff_base.sh)}"; \
	echo "Running golangci-lint for new issues since $${base}"; \
	$(GOLANGCI_LINT) run --enable=errcheck --enable=staticcheck --new-from-rev="$${base}" ./...

arch-check:
	$(GO) test ./internal/architecture/

api-snapshot:
	$(GO) run ./cmd/apisnapshot -write

api-check:
	GO="$(GO)" ./scripts/check_api_snapshot.sh

ci-static-analysis-check:
	./scripts/verify_ci_static_analysis.sh

github-actions-hardening-check:
	./scripts/verify_github_actions_hardening.sh

codeql-workflow-check:
	./scripts/verify_codeql_workflow.sh

ci-changes-test:
	./scripts/ci_changes_test.sh

tidy:
	$(GO) mod tidy

clean:
	rm -rf $(BIN_DIR) $(COVER_OUT) $(COVER_OUT_DIFF)

run-serve: dev-serve
