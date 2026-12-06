#!/bin/sh
# Stand-in for the Aside CLI in the console E2E (the server's ASIDE_CLI_PATH,
# set by webServers.ts): new tasks ask for delegated web screen checks by
# default, and the server would otherwise find an Aside installed on the
# host and drive the developer's own browser. No spec opens a real browser.
# The server runs `aside exec --incognito --json --permission guard
# --timeout <d> <prompt>`; the answer is a fixed PASS verdict, or FAIL when
# the prompt carries [e2e:check-fail]. Steps go to stderr like the real CLI.
# Every call's arguments are appended to $TARS_E2E_ASIDE_LOG.
[ -n "$TARS_E2E_ASIDE_LOG" ] && echo "$*" >> "$TARS_E2E_ASIDE_LOG" 2>/dev/null
for last; do :; done
echo "• opened the page" >&2
case "$last" in
  *"[e2e:check-fail]"*)
    printf '{"outcome":"completed","answer":"The heading is missing.\\nVERDICT: FAIL: the heading is missing"}\n'
    ;;
  *)
    printf '{"outcome":"completed","answer":"The page shows the heading.\\nVERDICT: PASS"}\n'
    ;;
esac
