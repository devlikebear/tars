#!/usr/bin/env bash
set -euo pipefail

ROOT="$(git rev-parse --show-toplevel)"
CI_FILE="$ROOT/.github/workflows/ci.yml"
MAKEFILE="$ROOT/Makefile"

status=0

require_pattern() {
  local file="$1"
  local pattern="$2"
  local description="$3"

  if ! grep -Eq -- "$pattern" "$file"; then
    printf '[ci-static-analysis] missing: %s\n' "$description" >&2
    status=1
  fi
}

require_pattern "$CI_FILE" 'name: Check frontend console' 'PR CI frontend console check step'
require_pattern "$CI_FILE" 'cd frontend/console && npm ci --ignore-scripts' 'frontend dependency install in PR CI'
require_pattern "$CI_FILE" 'cd frontend/console && npm run check' 'frontend type/Svelte check in PR CI'
require_pattern "$CI_FILE" 'cd frontend/console && npm run test:ci' 'frontend CI test run in PR CI'
require_pattern "$CI_FILE" 'shard: \[1, 2, 3, 4\]' 'four console shards'
require_pattern "$CI_FILE" 'npm run test:e2e -- --shard=.*matrix.shard.*4' 'Playwright shard selection'
require_pattern "$CI_FILE" 'needs: \[changes, security, pr-go, pr-frontend, console-server, console-e2e\]' 'PR gate dependencies'
require_pattern "$CI_FILE" 'cancel-in-progress:.*pull_request' 'superseded PR cancellation'
require_pattern "$ROOT/.github/workflows/release-on-version-bump.yml" 'make release-archive ' 'reuse built console in release archives'
require_pattern "$MAKEFILE" '--enable=staticcheck' 'staticcheck enabled for PR diff lint'
require_pattern "$MAKEFILE" '--enable=errcheck' 'errcheck enabled for PR diff lint'

# Exercise the gate with the same fail-fast shell GitHub Actions uses.
gate="$(sed -n '/^      - name: Require all selected checks/,$p' "$CI_FILE" | sed '1,/^        run: |$/d')"
check_gate() {
  local want="$1" got=fail
  shift
  if env "$@" bash -eu -c "$gate"; then got=pass; fi
  if [ "$got" != "$want" ]; then
    printf '[ci-static-analysis] gate %s (expected %s): %s\n' "$got" "$want" "$*" >&2
    status=1
  fi
}
full=(SECURITY=success CODE=true CONSOLE=true GO_RESULT=success FRONTEND=success SERVER=success E2E=success)
check_gate pass "${full[@]}"
check_gate pass SECURITY=success CODE=false CONSOLE=false
check_gate pass SECURITY=success CODE=true CONSOLE=false GO_RESULT=success
check_gate pass "${full[@]}" CODE= CONSOLE=
check_gate fail "${full[@]}" CONSOLE= E2E=skipped
check_gate fail SECURITY=failure CODE=false CONSOLE=false
for result in GO_RESULT FRONTEND SERVER E2E; do
  check_gate fail "${full[@]}" "$result=failure"
  check_gate fail "${full[@]}" "$result=skipped"
done

if [ "$status" -ne 0 ]; then
  exit "$status"
fi

printf '[ci-static-analysis] passed\n'
