package focuspipeline

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestIrreversibleMatchRefusesWhatCannotBeUndone(t *testing.T) {
	refused := []string{
		"git push --force origin feat/x",
		"git push -f",
		"git push origin -f",
		"git push origin +feat/x",
		"git push origin --delete feat/x",
		"git push origin -d feat/x",
		"git push origin :feat/x",
		"git push --no-verify origin feat/x",
		"git push origin main",
		"git push origin HEAD:main",
		"git push origin HEAD:refs/heads/master",
		"git push --mirror",
		"cd repo && git push --force",
		"gh pr close 12",
		"gh release create v1.2.3",
		"gh api -X DELETE repos/o/r/git/refs/heads/x",
		"gh api --method DELETE repos/o/r",
		"npm publish",
		"npm run deploy",
		"make deploy",
		"vercel --prod",
		"terraform apply -auto-approve",
	}
	for _, command := range refused {
		if _, ok := IrreversibleMatch(command, nil); !ok {
			t.Errorf("%q should be refused", command)
		}
	}
	allowed := []string{
		"git push --force-with-lease origin tars/session-1",
		"git push --force-with-lease --force-if-includes origin feat/x",
		"git push -u origin feat/x",
		"git push origin feat/main-menu",
		"git push --follow-tags origin feat/x",
		"git status",
		"gh pr view 12 --json state",
		"gh pr create --title x --body y",
		"gh pr merge 12 --squash",
		"npm run build",
		"go test ./...",
		"git commit -m 'fix -f flag'",
	}
	for _, command := range allowed {
		if rule, ok := IrreversibleMatch(command, nil); ok {
			t.Errorf("%q should pass, matched %s", command, rule)
		}
	}
}

// A person's own patterns join the list, with or without Bash(…) around
// them; empty ones are dropped.
func TestIrreversibleDenyRulesTakeThePersonsPatterns(t *testing.T) {
	extra := []string{"*psql*prod*", " Bash(*aws s3 rm*) ", "", "   "}
	rules := IrreversibleDenyRules(extra)
	if !slices.Contains(rules, "Bash(*psql*prod*)") || !slices.Contains(rules, "Bash(*aws s3 rm*)") {
		t.Fatalf("extra patterns missing: %v", rules[len(rules)-3:])
	}
	if slices.Contains(rules, "Bash()") {
		t.Fatal("an empty pattern became a rule")
	}
	if rule, ok := IrreversibleMatch("aws s3 rm s3://bucket --recursive", extra); !ok || rule != "Bash(*aws s3 rm*)" {
		t.Fatalf("match = %q, %v", rule, ok)
	}
	for _, rule := range rules {
		if !strings.HasPrefix(rule, "Bash(") || !strings.HasSuffix(rule, ")") {
			t.Fatalf("not a Bash rule: %q", rule)
		}
	}
}

func TestWithoutRuleDropsOnlyThatRule(t *testing.T) {
	rules := []string{"Bash(a)", "Bash(b)", "Bash(c)"}
	if got := WithoutRule(rules, "Bash(b)"); !slices.Equal(got, []string{"Bash(a)", "Bash(c)"}) {
		t.Fatalf("got %v", got)
	}
	if got := WithoutRule(rules, ""); !slices.Equal(got, rules) {
		t.Fatalf("got %v", got)
	}
}

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		pattern, s string
		want       bool
	}{
		{"abc", "abc", true},
		{"abc", "abcd", false},
		{"*", "", true},
		{"a*", "abc", true},
		{"*c", "abc", true},
		{"*b*", "abc", true},
		{"a*b*c", "aXbYc", true},
		{"a*b*c", "aXcYb", false},
		{"*git push*--force", "git push origin --force", true},
		{"*git push*--force", "git push --force-with-lease", false},
	}
	for _, c := range cases {
		if got := globMatch(c.pattern, c.s); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.pattern, c.s, got)
		}
	}
}

func TestIrreversibleCriticalAnswers(t *testing.T) {
	p := Pipeline{PR: &PRInfo{Number: 7}}
	cases := []struct {
		reason, detail string
		want           []string
	}{
		{IrreversibleRefused, "Bash(*gh pr close*)", []string{CriticalAllowOnce, CriticalRetry, CriticalStop}},
		{IrreversiblePushRefused, PushDefaultBranch, []string{CriticalAllowOnce, CriticalRetry, CriticalStop}},
		{IrreversibleRan, "Bash(*npm publish*)", []string{CriticalRetry, CriticalStop}},
		{IrreversibleForcePushed, "", []string{CriticalRetry, CriticalStop}},
	}
	for _, c := range cases {
		got := IrreversibleCritical(p, c.reason, "git push origin main", c.detail)
		if got.Kind != CriticalIrreversible || got.PR != 7 || !slices.Equal(got.Actions, c.want) {
			t.Errorf("%s: %+v", c.reason, got)
		}
	}
}

func TestAllowOnceForKeepsWhatRefused(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	rule := IrreversibleCritical(Pipeline{}, IrreversibleRefused, "gh pr close 3", "Bash(*gh pr close*)")
	if a := AllowOnceFor(rule, now); a == nil || a.Rule != "Bash(*gh pr close*)" || a.Push != "" || a.Command != "gh pr close 3" {
		t.Fatalf("rule allow-once = %+v", a)
	}
	push := IrreversibleCritical(Pipeline{}, IrreversiblePushRefused, "refs/heads/main", PushDefaultBranch)
	if a := AllowOnceFor(push, now); a == nil || a.Push != PushDefaultBranch || a.Rule != "" {
		t.Fatalf("push allow-once = %+v", a)
	}
	if a := AllowOnceFor(IrreversibleCritical(Pipeline{}, IrreversibleForcePushed, "", ""), now); a != nil {
		t.Fatalf("a rewrite that happened has nothing to allow: %+v", a)
	}
	p := SetAllowOnce(Pipeline{}, AllowOnceFor(rule, now))
	if q := p.clone(); q.AllowOnce == p.AllowOnce || *q.AllowOnce != *p.AllowOnce {
		t.Fatal("clone shares or loses the allow-once")
	}
}

func TestIrreversibleGoOnPromptSaysWhatThePersonDecided(t *testing.T) {
	c := IrreversibleCritical(Pipeline{}, IrreversibleRefused, "gh pr close 3", "Bash(*gh pr close*)")
	if got := IrreversibleGoOnPrompt(c, true); !strings.Contains(got, "allowed this once") || !strings.Contains(got, "gh pr close 3") {
		t.Fatalf("allow once: %q", got)
	}
	if got := IrreversibleGoOnPrompt(c, false); !strings.Contains(got, "did not allow") {
		t.Fatalf("keep going: %q", got)
	}
	done := IrreversibleCritical(Pipeline{}, IrreversibleForcePushed, "abc..def", "")
	if got := IrreversibleGoOnPrompt(done, false); !strings.Contains(got, "already happened") {
		t.Fatalf("after the fact: %q", got)
	}
}

func TestIrreversibleLinesStayInsideTheirBounds(t *testing.T) {
	long := strings.Repeat("git push --force origin 아주-긴-브랜치 ", 20)
	for _, reason := range []string{IrreversibleRefused, IrreversibleRan, IrreversiblePushRefused, IrreversibleForcePushed} {
		for _, detail := range []string{"", PushDelete, PushDefaultBranch, PushRewrite} {
			c := IrreversibleCritical(Pipeline{PR: &PRInfo{Number: 123456}}, reason, long, detail)
			text := CriticalTextOf(c, long)
			for locale, lines := range map[string]CriticalLines{LocaleEN: text.EN, LocaleKO: text.KO} {
				name := reason + "/" + detail + "/" + locale
				if n := utf8.RuneCountInString(lines.Why); n == 0 || n > CriticalWhyMax {
					t.Errorf("%s: why is %d runes: %q", name, n, lines.Why)
				}
				if n := utf8.RuneCountInString(lines.Buttons()); n == 0 || n > CriticalButtonsMax {
					t.Errorf("%s: buttons are %d runes: %q", name, n, lines.Buttons())
				}
				if len(lines.Labels) != len(c.Actions) {
					t.Errorf("%s: %d labels for %d answers", name, len(lines.Labels), len(c.Actions))
				}
				for _, label := range lines.Labels {
					if label == CriticalAllowOnce || label == CriticalRetry {
						t.Errorf("%s: bare action as a label: %q", name, label)
					}
				}
			}
		}
	}
	en := CriticalTextOf(IrreversibleCritical(Pipeline{}, IrreversibleRefused, "gh pr close 3", "x"), "t").EN
	if en.Buttons() != "Allow once · Don't, keep going · Stop" {
		t.Fatalf("buttons = %q", en.Buttons())
	}
}
