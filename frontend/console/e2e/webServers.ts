// Shared `webServer` entries for playwright.config.ts (console E2E) and
// playwright.capture.config.ts (README/tars-site media capture). Both drive
// the same mock LLM + `tars serve` pair against a throwaway workspace,
// differing only in ports and workspace path — kept in one place so the
// two configs don't carry a second, drifting copy of the same server
// definitions (flagged by SonarCloud as duplicated code).

import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { previewPidDir } from './teardown.ts'

// isolateGitConfig keeps every git the harness runs — the specs' own and
// the server's (worktrees, commits) — away from the machine's global and
// system git config: a global core.hooksPath would otherwise run the
// developer's own hooks, and a global signing setting would ask for a key.
// It sets the variables once in this process; workers and the web servers
// inherit them. HOME is left alone so `go run` keeps its build cache.
export function isolateGitConfig() {
  if (process.env.TARS_E2E_GIT_ISOLATED) return
  const dir = mkdtempSync(join(tmpdir(), 'tars-e2e-git-'))
  const global = join(dir, 'gitconfig')
  writeFileSync(global, '[user]\n\tname = E2E\n\temail = e2e@example.com\n[commit]\n\tgpgSign = false\n[tag]\n\tgpgSign = false\n[init]\n\tdefaultBranch = main\n')
  process.env.GIT_CONFIG_GLOBAL = global
  process.env.GIT_CONFIG_NOSYSTEM = '1'
  process.env.XDG_CONFIG_HOME = join(dir, 'xdg')
  process.env.TARS_E2E_GIT_ISOLATED = dir
}

export function mockLLMWebServer(mockPort: number) {
  return {
    command: 'node e2e/mock-llm.mjs',
    url: `http://127.0.0.1:${mockPort}/health`,
    env: { TARS_E2E_MOCK_LLM_PORT: String(mockPort) },
    reuseExistingServer: false,
    timeout: 15_000,
  }
}

export function tarsServeWebServer(opts: { repoRoot: string; workspace: string; tarsPort: number }) {
  const { repoRoot, workspace, tarsPort } = opts
  // CI shards share the same tagged binary, each with its own workspace.
  const server = process.env.TARS_E2E_PREBUILT === '1' ? './bin/tars-e2e' : 'go run -tags e2e ./cmd/tars'
  return {
    // `-tags e2e` builds in POST /v1/e2e/events (internal/tarsserver
    // e2e_events.go), the only way a spec can make the real server emit
    // an arbitrary notification — e.g. a companion expression/line
    // (#1192) — on the real /v1/events/stream. A production build never
    // has this tag, so that route does not exist outside this harness.
    command: `${server} serve --workspace-dir "${workspace}" --config "${join(workspace, 'config', 'tars.config.yaml')}" --api-addr 127.0.0.1:${tarsPort}`,
    cwd: repoRoot,
    url: `http://127.0.0.1:${tarsPort}/console`,
    env: {
      TARS_API_AUTH_MODE: 'off',
      TARS_DASHBOARD_AUTH_MODE: 'off',
      TARS_API_ALLOW_INSECURE_LOCAL_AUTH: 'true',
      // Serve the embedded build, never a Vite dev proxy.
      TARS_CONSOLE_DEV_URL: '',
      // The workbench and vibe mode exist only with "Show all screens"
      // (console_expert_mode, off by default: focus mode only). The specs
      // drive them, so the server turns it on; focus-only.spec.ts covers it
      // off by answering /v1/healthz without it.
      TARS_CONSOLE_EXPERT_MODE: 'true',
      // Focus PR stages probe this stub, never the host's gh or the
      // network (GitHub runners have an authenticated gh; a capture run
      // has no PR to look at either way).
      TARS_FOCUS_GH_PATH: join(repoRoot, 'frontend', 'console', 'e2e', 'fake-gh.sh'),
      // A plan's end-to-end goals drive this stub, never a cua-driver
      // installed on the host — that one reads the real screen.
      CUA_DRIVER_PATH: join(repoRoot, 'frontend', 'console', 'e2e', 'fake-cua-driver.sh'),
      TARS_E2E_CUA_LOG: join(workspace, 'e2e-cua-driver.log'),
      // New tasks ask for delegated web screen checks by default; an
      // @Browser goal runs this stub, never an Aside installed on the host.
      ASIDE_CLI_PATH: join(repoRoot, 'frontend', 'console', 'e2e', 'fake-aside.sh'),
      TARS_E2E_ASIDE_LOG: join(workspace, 'e2e-aside.log'),
      // Easy-mode projects are made under the workspace, scaffolded by this
      // stub (no npm, no network), never in the host's ~/TARS Projects.
      TARS_EASY_PROJECTS_DIR: join(workspace, 'easy-projects'),
      TARS_EASY_SCAFFOLD_PATH: join(repoRoot, 'frontend', 'console', 'e2e', 'fake-scaffold.sh'),
      TARS_EASY_PREVIEW_PATH: join(repoRoot, 'frontend', 'console', 'e2e', 'fake-preview.sh'),
      // Each preview stand-in leaves its pid here, so the teardown can stop
      // any the server did not (a server killed before it stopped them).
      TARS_E2E_PREVIEW_PIDS: previewPidDir(workspace),
      // The New task form goes through the task queue (focus-first phase
      // 6). Specs on this one server create many tasks, and those left in
      // goal mode keep their running slots: the most the queue allows keeps
      // a spec's new task from waiting behind an earlier spec's.
      TARS_FOCUS_MAX_RUNNING: '4',
      // The board's input line (focus.main_enabled, off by default):
      // focus-main.spec.ts drives it, and every other focus spec runs with
      // it on the home screen.
      TARS_FOCUS_MAIN_ENABLED: 'true',
    },
    reuseExistingServer: false,
    // The first `go run` compiles the binary.
    timeout: 240_000,
    stdout: 'ignore' as const,
    stderr: 'pipe' as const,
  }
}
