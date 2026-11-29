package easyproject

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var commandSeparators = regexp.MustCompile(`&&|\|\||\|&|[;|&\n]`)
var envPrefix = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*=\S* +)+`)

// bashRuleMatches is how Claude Code's documentation says a Bash deny rule
// matches (https://code.claude.com/docs/en/permissions): any part of a
// compound command, past leading assignments, with `*` as any text, and a
// trailing " *" that is the only wildcard also matching the bare command.
// It stands in for the CLI here; it does not read quotes or subshells.
func bashRuleMatches(t *testing.T, rule, command string) bool {
	t.Helper()
	pattern, ok := strings.CutPrefix(rule, "Bash(")
	if !ok || !strings.HasSuffix(pattern, ")") {
		t.Fatalf("not a Bash rule: %q", rule)
	}
	pattern = strings.TrimSuffix(pattern, ")")
	re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `(?s:.*)`) + "$")
	for _, part := range commandSeparators.Split(command, -1) {
		part = envPrefix.ReplaceAllString(strings.TrimSpace(part), "")
		if re.MatchString(part) {
			return true
		}
		if strings.Count(pattern, "*") == 1 && strings.HasSuffix(pattern, " *") && part == strings.TrimSuffix(pattern, " *") {
			return true
		}
	}
	return false
}

func TestPublishDenyRules(t *testing.T) {
	rules := PublishDenyRules()
	denied := func(command string) string {
		for _, rule := range rules {
			if bashRuleMatches(t, rule, command) {
				return rule
			}
		}
		return ""
	}
	for _, command := range []string{
		// Deploying, however Wrangler is started.
		"wrangler deploy",
		"wrangler deploy --temporary",
		"npx wrangler deploy",
		"npx --yes wrangler@4.169.0 deploy --temporary",
		"npx wrangler@latest deploy",
		"pnpm exec wrangler deploy",
		"pnpm dlx wrangler deploy",
		"yarn wrangler deploy",
		"bunx wrangler deploy",
		"npm exec wrangler -- deploy",
		"npm exec -- wrangler deploy",
		"./node_modules/.bin/wrangler deploy",
		"node node_modules/wrangler/bin/wrangler.js deploy",
		"wrangler --config wrangler.jsonc deploy",
		"npx wrangler -c dist/app/wrangler.json deploy",
		"wrangler publish",
		"wrangler pages deploy dist",
		"wrangler pages publish dist",
		"wrangler versions upload",
		"wrangler versions deploy",
		"wrangler triggers deploy",
		"wrangler rollback",
		"wrangler preview",
		"wrangler setup",
		"wrangler init",
		// Through a package script.
		"npm run deploy",
		"npm run deploy:production",
		"npm run --silent deploy",
		"npm --prefix app run deploy",
		"npm run-script deploy",
		"pnpm run deploy",
		"pnpm deploy",
		"yarn deploy",
		"yarn run deploy",
		"bun run deploy",
		"node --run deploy",
		// As part of a longer command.
		"npm run build && npx wrangler deploy",
		"cd app; wrangler deploy | tee out.log",
		"npm run build\nnpm run deploy",
		"CLOUDFLARE_API_TOKEN=x npx wrangler deploy",
		"bash -c 'npx wrangler deploy'",
		// Signing in.
		"wrangler login",
		"npx wrangler login --device",
		"wrangler logout",
		"wrangler auth token",
		// Changing the account.
		"wrangler delete",
		"wrangler secret put KEY",
		"wrangler secrets-store store create s",
		"wrangler d1 create app-db",
		"npx wrangler d1 delete app-db",
		"wrangler d1 time-travel restore app-db",
		"wrangler d1 execute DB --remote --command 'SELECT 1'",
		"npx wrangler d1 migrations apply DB --remote",
		"wrangler d1 execute DB --remote=true --file x.sql",
		"wrangler d1 export DB --remote --output out.sql",
		"wrangler kv namespace create X",
		"wrangler r2 bucket create x",
		"wrangler queues create q",
		"wrangler tunnel quick-start http://localhost:5173",
		"wrangler dev --remote",
		"wrangler dev -r",
		"npx wrangler dev --port 8787 -r",
		// Cloudflare's other tools.
		"npm create cloudflare@latest -- app -y",
		"npx create-cloudflare@2.75.0 app -y",
		"npx cf kv namespaces list",
		"npx -y cf kv namespaces list",
		"cf",
		"cf kv namespaces list",
		"cloudflared tunnel --url http://localhost:5173",
		"curl -X PUT https://api.cloudflare.com/client/v4/accounts",
	} {
		if denied(command) == "" {
			t.Errorf("not denied: %s", command)
		}
	}
	for _, command := range []string{
		"npm install",
		"npm install -D wrangler@4",
		"npm run build",
		"npm run dev -- --host 127.0.0.1 --port 5199",
		"npm run lint && npm run build",
		"npm run cf-typegen",
		"npx vite build",
		"npx vite preview",
		"npx tsc -b",
		"bash checks/sign-up.sh",
		"curl -s http://127.0.0.1:5199/api/books",
		"cat wrangler.jsonc",
		"grep -n deploy package.json",
		"ls node_modules/wrangler",
		"wrangler --version",
		"npx wrangler --help",
		"npx wrangler types",
		"npx wrangler check startup",
		"npx wrangler build",
		"npx wrangler dev --local --port 8787",
		"npx wrangler d1 migrations create DB add_books",
		"npx wrangler d1 migrations apply DB --local",
		"npx wrangler d1 migrations list DB --local",
		"npx wrangler d1 export DB --local --output out.sql",
		// The words of a blocked command inside local SQL.
		"npx wrangler d1 execute DB --local --command 'select * from login'",
		"npx wrangler d1 execute DB --local --command 'delete from secret'",
		"./node_modules/.bin/wrangler d1 execute DB --local --file deploy-notes.sql",
		"echo conf *",
		"git status",
	} {
		if rule := denied(command); rule != "" {
			t.Errorf("%s denied by %s", command, rule)
		}
	}
	if slices.Contains(rules, "Bash(*)") || slices.Contains(rules, "Bash") {
		t.Fatal("a rule denies every command")
	}
	sorted := slices.Clone(rules)
	slices.Sort(sorted)
	if len(slices.Compact(sorted)) != len(rules) {
		t.Fatal("a rule is there twice")
	}
}

func TestWorksOn(t *testing.T) {
	base := t.TempDir()
	folder := filepath.Join(base, "book-club")
	// A record as it was written before publishing existed: one change, and
	// the first pipeline's session no longer named.
	p := Project{ID: "0123456789abcdef", Folder: folder, Status: StatusReady, SessionID: "change-2"}
	p.Changes = []Change{{Request: "a", SessionID: "change-1", At: time.Now()}, {Request: "b", SessionID: "change-2", At: time.Now()}}
	creating := Project{Folder: filepath.Join(base, "todo"), Status: StatusCreating}
	projects := []Project{{Folder: ""}, p, creating}

	for _, tc := range []struct {
		name, session string
		dirs          []string
		want          bool
	}{
		{"the current session", "change-2", nil, true},
		{"an earlier change's session", "change-1", nil, true},
		{"the first pipeline's session, by its folder", "first", []string{folder}, true},
		{"a folder inside the project", "", []string{"", filepath.Join(folder, "worker")}, true},
		{"one of several folders", "s", []string{base, folder + string(filepath.Separator)}, true},
		{"the first turn, before the session is recorded", "new", []string{creating.Folder}, true},
		{"another session", "other", []string{filepath.Join(base, "other")}, false},
		{"a folder whose name starts the same", "other", []string{folder + "-2"}, false},
		{"the folder above", "other", []string{base}, false},
		{"nothing known", "", []string{"", "  "}, false},
	} {
		if got := WorksOn(projects, tc.session, tc.dirs...); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if WorksOn(nil, "change-2", folder) {
		t.Error("no projects, but a run works on one")
	}
}
