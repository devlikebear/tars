#!/usr/bin/env bash
# Tests for ci_changes.sh classify. Run with `make ci-changes-test`.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/ci_changes.sh"
status=0

check() {
  local name="$1" want="$2" files="$3" got
  got="$(printf '%s' "$files" | "$script" classify | tr '\n' ' ')"
  if [ "$got" != "$want " ]; then
    printf '[ci-changes] FAIL %s: got "%s", want "%s"\n' "$name" "$got" "$want" >&2
    status=1
  fi
}

check 'docs only' 'code=false desktop=false console=false' $'docs/decisions/product-focus.md\nREADME.md\nCLAUDE.md\n'
check 'changelog and license' 'code=false desktop=false console=false' $'CHANGELOG.md\nLICENSE\n.github/pull_request_template.md\n.github/FUNDING.yml\n'
check 'api snapshot is code' 'code=true desktop=false console=true' $'docs/public-api-surface.txt\n'
check 'go source' 'code=true desktop=false console=true' $'internal/tarsserver/handler_chat.go\n'
check 'docs with one source file' 'code=true desktop=false console=true' $'docs/console.md\npkg/llm/router.go\n'
check 'nested markdown is code' 'code=true desktop=false console=true' $'internal/prompt/templates/system.md\n'
check 'version bump' 'code=true desktop=false console=true' $'VERSION.txt\nCHANGELOG.md\n'
check 'desktop module' 'code=true desktop=true console=true' $'desktop/internal/server/server.go\n'
check 'desktop readme' 'code=true desktop=true console=true' $'desktop/README.md\n'
check 'makefile' 'code=true desktop=true console=true' $'Makefile\n'
check 'ci workflow' 'code=true desktop=true console=true' $'.github/workflows/ci.yml\n'
check 'codeql workflow' 'code=true desktop=true console=true' $'.github/workflows/codeql.yml\n'
check 'empty list runs everything' 'code=true desktop=true console=true' ''

check 'Go tests only' 'code=true desktop=false console=false' $'internal/tarsserver/chat_test.go\nREADME.md'
check 'independent packages' 'code=true desktop=false console=false' $'internal/architecture/layers.go\ninternal/agentharness/evalpack/example.go'
check 'mixed change' 'code=true desktop=false console=true' $'internal/testutil/helper.go\nfrontend/console/src/App.svelte'
check 'unknown' 'code=true desktop=false console=true' 'new/package.go'
check 'shared dependencies' 'code=true desktop=false console=true' 'go.mod'

# A partial diff is unsafe, even if the part gh printed was all docs.
# Stub gh so these cases work without a token or network.
output="$(mktemp)"
trap 'rm -f "$output"' EXIT
gh() {
  case "$CI_FILES_CASE" in
    failure) echo README.md; return 1 ;;
    truncated) awk 'BEGIN { for (i=0; i<3000; i++) print "docs/" i }' ;;
    rename)
      [[ "$*" == *previous_filename* ]] || return 1
      printf 'README.md\ninternal/tarsserver/handler.go\n'
      ;;
    tests) echo internal/command/command_test.go ;;
  esac
}
export -f gh
check_event() {
  local scenario="$1" want="$2" got
  : > "$output"
  CI_FILES_CASE="$scenario" GITHUB_OUTPUT="$output" GITHUB_EVENT_NAME=pull_request \
    GITHUB_REPOSITORY=owner/repo PR_NUMBER=1 "$script" >/dev/null
  got="$(tr '\n' ' ' < "$output")"
  if [ "$got" != "$want " ]; then
    printf '[ci-changes] FAIL PR %s: got "%s", want "%s"\n' "$scenario" "$got" "$want" >&2
    status=1
  fi
}
check_event failure 'code=true desktop=true console=true'
check_event truncated 'code=true desktop=true console=true'
check_event rename 'code=true desktop=false console=true'
check_event tests 'code=true desktop=false console=false'

if [ "$status" -ne 0 ]; then
  exit "$status"
fi
printf '[ci-changes] passed\n'
