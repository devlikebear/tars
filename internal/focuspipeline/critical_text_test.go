package focuspipeline

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// criticalReasons are the reasons that raise a stop in this phase.
var criticalReasons = []string{
	GoalEndExhausted, GoalEndNoProgress, GoalEndE2EFailed, GoalEndRepeatedQuestion, GoalEndPRClosed,
	GoalEndSpendLimit, GoalEndBotUnavailable, GoalEndBotSessionMissing, GoalEndGHUnavailable, GoalEndUncheckedMerge, GoalEndSecondEngineFailed,
}

// The three lines stay inside their bounds whatever the task says: the
// longest title, command, question and counts the pipeline can hold.
func TestCriticalLinesStayInsideTheirBounds(t *testing.T) {
	long := strings.Repeat("아주 긴 제목과 very long words ", 40)
	for _, reason := range criticalReasons {
		for _, withGate := range []bool{true, false} {
			c := Critical{
				Kind: CriticalRepetition, Reason: reason, Command: long, ExitCode: 255, Count: MaxGoalPushes, PR: 123456, Detail: long,
				Actions: []string{CriticalInstruct, CriticalRetry, CriticalStop},
			}
			if !withGate {
				c.Command, c.Actions = "", []string{CriticalRetry, CriticalStop}
			}
			for _, kind := range []string{CriticalRepetition, CriticalPRClosed, CriticalNoMeans, CriticalSpendLimit} {
				c.Kind = kind
				text := CriticalTextOf(c, long)
				for locale, lines := range map[string]CriticalLines{LocaleEN: text.EN, LocaleKO: text.KO} {
					name := reason + "/" + kind + "/" + locale
					if n := utf8.RuneCountInString(lines.What); n == 0 || n > CriticalWhatMax {
						t.Errorf("%s: what is %d runes: %q", name, n, lines.What)
					}
					if n := utf8.RuneCountInString(lines.Why); n == 0 || n > CriticalWhyMax {
						t.Errorf("%s: why is %d runes: %q", name, n, lines.Why)
					}
					if n := utf8.RuneCountInString(lines.Buttons()); n == 0 || n > CriticalButtonsMax {
						t.Errorf("%s: buttons are %d runes: %q", name, n, lines.Buttons())
					}
					if len(lines.Labels) != len(c.Actions) || len(lines.Labels) < 2 || len(lines.Labels) > 3 {
						t.Errorf("%s: %d labels for %d answers", name, len(lines.Labels), len(c.Actions))
					}
					if strings.ContainsAny(lines.Text(), "\r\t") || strings.Count(lines.Text(), "\n") != 2 {
						t.Errorf("%s: not three lines: %q", name, lines.Text())
					}
				}
			}
		}
	}
}

// What is cut is the part that varies; the facts after it stay readable.
func TestCriticalWhyKeepsTheFactsAfterALongCommand(t *testing.T) {
	c := Critical{
		Kind: CriticalRepetition, Reason: GoalEndExhausted, Count: 20, ExitCode: 2,
		Command: "go test ./internal/... -run " + strings.Repeat("TestSomethingVeryLong|", 20),
		Actions: []string{CriticalInstruct, CriticalRetry, CriticalStop},
	}
	text := CriticalTextOf(c, "Add two-factor sign-in")
	if text.EN.What != "Stopped: Add two-factor sign-in" || text.KO.What != "멈춤: Add two-factor sign-in" {
		t.Fatalf("what = %q / %q", text.EN.What, text.KO.What)
	}
	if !strings.HasSuffix(text.EN.Why, "(exit 2), 20 retries") || !strings.HasPrefix(text.EN.Why, "The same check keeps failing: go test ./internal/...") {
		t.Fatalf("why = %q", text.EN.Why)
	}
	if !strings.HasSuffix(text.KO.Why, "(exit 2), 재시도 20번") {
		t.Fatalf("why (ko) = %q", text.KO.Why)
	}
	if text.EN.Buttons() != "Send instructions · Try again · Stop" || text.KO.Buttons() != "지시 보내기 · 한 번 더 · 중지" {
		t.Fatalf("buttons = %q / %q", text.EN.Buttons(), text.KO.Buttons())
	}
	if got := text.In("fr"); got.What != text.EN.What {
		t.Fatalf("unknown locale reads %q", got.What)
	}
	if got := text.In(LocaleKO); got.What != text.KO.What {
		t.Fatalf("ko reads %q", got.What)
	}
}

func TestCriticalLinesPerReason(t *testing.T) {
	cases := []struct {
		c       Critical
		why     string
		buttons string
	}{
		{Critical{Kind: CriticalPRClosed, Reason: GoalEndPRClosed, PR: 1481, Actions: []string{CriticalRetry, CriticalStop}},
			"PR #1481 was closed without merging", "New PR, continue · End the task"},
		{Critical{Kind: CriticalPRClosed, Reason: GoalEndPRClosed, Actions: []string{CriticalRetry, CriticalStop}},
			"The pull request was closed without merging", "New PR, continue · End the task"},
		{Critical{Kind: CriticalNoMeans, Reason: GoalEndGHUnavailable, Detail: "exec: \"gh\": not found in a local folder", Actions: []string{CriticalRetry, CriticalStop}},
			"gh cannot read the pull request: not installed, signed out or offline", "Fixed, continue · Stop"},
		{Critical{Kind: CriticalSpendLimit, Reason: GoalEndSpendLimit, Detail: "usage limit exceeded (daily: 12.400000 >= 10.000000 USD)", Actions: []string{CriticalRetry, CriticalStop}},
			"The spend limit set in TARS is reached (daily: 12.40 >= 10.00 USD)", "Continue · Stop"},
		{Critical{Kind: CriticalSpendLimit, Reason: GoalEndSpendLimit, Actions: []string{CriticalRetry, CriticalStop}},
			"The spend limit set in TARS is reached", "Continue · Stop"},
		{Critical{Kind: CriticalRepetition, Reason: GoalEndRepeatedQuestion, Detail: "Add a migration?", Actions: []string{CriticalInstruct, CriticalStop}},
			"The same question was asked again: Add a migration?", "Send instructions · Stop"},
		{Critical{Kind: CriticalRepetition, Reason: GoalEndExhausted, Count: 20, Actions: []string{CriticalRetry, CriticalStop}},
			"The retry budget is spent: 20 retries and the task is not done", "Keep going · Stop"},
		{Critical{Kind: CriticalRepetition, Reason: GoalEndNoProgress, Command: "make test", ExitCode: 1, Actions: []string{CriticalInstruct, CriticalRetry, CriticalStop}},
			"Retries change nothing: make test (exit 1), no file changed", "Send instructions · Try again · Stop"},
		{Critical{Kind: CriticalRepetition, Reason: GoalEndSecondEngineFailed, Command: "make test", ExitCode: 2, Actions: []string{CriticalInstruct, CriticalRetry, CriticalStop}},
			"Fails on the second engine too: make test (exit 2)", "Send instructions · Try again · Stop"},
		{Critical{Kind: CriticalRepetition, Reason: GoalEndE2EFailed, Command: "@Notes the note is saved", Actions: []string{CriticalInstruct, CriticalRetry, CriticalStop}},
			"An end-to-end check fails: @Notes the note is saved", "Send instructions · Try again · Stop"},
		{Critical{Kind: CriticalNoMeans, Reason: GoalEndBotUnavailable, Detail: "maker", Actions: []string{CriticalRetry, CriticalStop}},
			"The bot maker cannot run: its engine is unavailable", "Fixed, continue · Stop"},
		{Critical{Kind: CriticalNoMeans, Reason: GoalEndBotSessionMissing, Detail: "reviewer", Actions: []string{CriticalRetry, CriticalStop}},
			"The bot reviewer lost its conversation; going on starts a new one", "Fixed, continue · Stop"},
		{Critical{Kind: CriticalUncheckedMerge, Reason: GoalEndUncheckedMerge, PR: 7, Actions: []string{CriticalApprove, CriticalStop}},
			"PR #7 has no checks at all: merging it needs your go-ahead", "Merge · Stop"},
		{Critical{Kind: CriticalUncheckedMerge, Reason: GoalEndUncheckedMerge, Actions: []string{CriticalApprove, CriticalStop}},
			"The pull request has no checks at all: merging it needs your go-ahead", "Merge · Stop"},
		{Critical{Kind: CriticalIrreversible, Reason: "later", Actions: []string{CriticalStop}},
			"The task cannot go on by itself", "Stop"},
	}
	for _, tc := range cases {
		got := CriticalTextOf(tc.c, "")
		if got.EN.Why != tc.why || got.EN.Buttons() != tc.buttons {
			t.Errorf("%s: %q / %q", tc.c.Reason, got.EN.Why, got.EN.Buttons())
		}
		if got.EN.What != "Stopped: a focus task" || got.KO.What != "멈춤: 포커스 작업" {
			t.Errorf("untitled what = %q / %q", got.EN.What, got.KO.What)
		}
		if got.KO.Why == "" || got.KO.Why == got.EN.Why || slices.Equal(got.KO.Labels, got.EN.Labels) {
			t.Errorf("%s: Korean lines missing: %+v", tc.c.Reason, got.KO)
		}
	}
	if label := criticalLabel(Critical{}, "other", false); label != "other" {
		t.Fatalf("unknown answer label = %q", label)
	}
}

func TestCriticalLocale(t *testing.T) {
	if CriticalLocale("로그인 화면에 2단계 인증 추가") != LocaleKO || CriticalLocale("Fix the cron bug in 한글 too") != LocaleKO {
		t.Fatal("Hangul not read as Korean")
	}
	if CriticalLocale("Fix the cron timezone bug") != LocaleEN || CriticalLocale("") != LocaleEN {
		t.Fatal("no Hangul not read as English")
	}
}

func TestCriticalAlertIsDueOnce(t *testing.T) {
	p := blockedInGoal(t)
	p.CriticalStops = true
	if CriticalAlertDue(p) {
		t.Fatal("due with nothing held")
	}
	c, _ := HoldFor(p, GoalStep{Kind: GoalEnd, Reason: GoalEndNoProgress})
	held := HoldGoal(p, c, t0)
	if !CriticalAlertDue(held) {
		t.Fatal("a new stop is not due")
	}
	told := MarkCriticalNotified(held, later)
	if CriticalAlertDue(told) || told.Critical.NotifiedAt == nil || !told.UpdatedAt.Equal(held.UpdatedAt) || held.Critical.NotifiedAt != nil {
		t.Fatalf("told = %+v", told.Critical)
	}
	again := MarkCriticalNotified(told, later.Add(later.Sub(t0)))
	if !again.Critical.NotifiedAt.Equal(*told.Critical.NotifiedAt) {
		t.Fatal("marked twice")
	}
	// A copy does not share the mark.
	copied := told.clone()
	*copied.Critical.NotifiedAt = t0
	if told.Critical.NotifiedAt.Equal(t0) {
		t.Fatal("clone shares notified_at")
	}
}
