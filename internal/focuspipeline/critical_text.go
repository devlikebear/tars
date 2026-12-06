package focuspipeline

import (
	"fmt"
	"strings"
	"unicode"
)

// The three lines of a critical stop (focus-first-autonomy.md, W4): what
// stopped, why, and the answers it takes. One function writes them, from
// the facts in Critical and fixed wording per reason, so the desk card,
// the desktop notification and the Telegram message say the same thing.
// No model writes or shortens them, and nothing from a transcript or a log
// goes in.

// Bounds of the three lines, in runes. A line never exceeds its bound:
// what varies (the task's title, a command, a question) is cut to fit and
// the facts after it (exit code, retry count) are kept.
const (
	CriticalWhatMax    = 80
	CriticalWhyMax     = 120
	CriticalButtonsMax = 60
	// criticalTitleMax, criticalCommandMax and criticalQuoteMax are the
	// room the varying part gets inside a line.
	criticalTitleMax   = 60
	criticalCommandMax = 50
	criticalQuoteMax   = 70
)

// Locales the lines are written in.
const (
	LocaleEN = "en"
	LocaleKO = "ko"
)

// CriticalLines is a critical stop in one language.
type CriticalLines struct {
	// What names the task that stopped, Why says why in one line.
	What string `json:"what"`
	Why  string `json:"why"`
	// Labels are the answers' button labels, in the order of
	// Critical.Actions.
	Labels []string `json:"labels"`
}

// Buttons is the third line: the labels in one line.
func (l CriticalLines) Buttons() string { return strings.Join(l.Labels, " · ") }

// Text is the three lines as plain text, one per line.
func (l CriticalLines) Text() string { return l.What + "\n" + l.Why + "\n" + l.Buttons() }

// CriticalText is the lines in every locale, stored with the stop so every
// surface shows the words written when it was raised.
type CriticalText struct {
	EN CriticalLines `json:"en"`
	KO CriticalLines `json:"ko"`
}

// In returns the lines for locale; anything but Korean reads English.
func (t CriticalText) In(locale string) CriticalLines {
	if locale == LocaleKO {
		return t.KO
	}
	return t.EN
}

// CriticalTextOf writes the lines of c for the task titled title.
func CriticalTextOf(c Critical, title string) CriticalText {
	return CriticalText{EN: criticalLines(c, title, LocaleEN), KO: criticalLines(c, title, LocaleKO)}
}

// CriticalLocale is the language a task's own words are in: Korean when
// they hold Hangul, English otherwise. Read by Go; no model is asked.
func CriticalLocale(text string) string {
	for _, r := range text {
		if unicode.Is(unicode.Hangul, r) {
			return LocaleKO
		}
	}
	return LocaleEN
}

func criticalLines(c Critical, title, locale string) CriticalLines {
	ko := locale == LocaleKO
	title = clip(firstLine(title), criticalTitleMax)
	if title == "" {
		title = pick(ko, "a focus task", "포커스 작업")
	}
	lines := CriticalLines{
		What: clip(pick(ko, "Stopped: ", "멈춤: ")+title, CriticalWhatMax),
		Why:  clip(criticalWhy(c, ko), CriticalWhyMax),
	}
	for _, action := range c.Actions {
		lines.Labels = append(lines.Labels, criticalLabel(c, action, ko))
	}
	return lines
}

func pick(ko bool, en, korean string) string {
	if ko {
		return korean
	}
	return en
}

// criticalWhy is the second line: fixed wording per reason around the
// facts the server recorded.
func criticalWhy(c Critical, ko bool) string {
	command := clip(c.Command, criticalCommandMax)
	quote := clip(c.Detail, criticalQuoteMax)
	switch c.Reason {
	case GoalEndExhausted:
		if command != "" {
			return fmt.Sprintf(pick(ko, "The same check keeps failing: %s (exit %d), %s", "같은 검사가 계속 실패함: %s (exit %d), %s"), command, c.ExitCode, retries(c.Count, ko))
		}
		return fmt.Sprintf(pick(ko, "The retry budget is spent: %s and the task is not done", "재시도 예산을 다 씀: %s 해도 끝나지 않음"), retries(c.Count, ko))
	case GoalEndNoProgress:
		return fmt.Sprintf(pick(ko, "Retries change nothing: %s (exit %d), no file changed", "재시도해도 바뀌는 것이 없음: %s (exit %d), 파일 변경 없음"), orDash(command), c.ExitCode)
	case GoalEndSecondEngineFailed:
		if command != "" {
			return fmt.Sprintf(pick(ko, "Fails on the second engine too: %s (exit %d)", "두 번째 엔진에서도 실패함: %s (exit %d)"), command, c.ExitCode)
		}
		return pick(ko, "The step fails on the second engine too", "두 번째 엔진에서도 이 단계가 실패함")
	case GoalEndE2EFailed:
		return fmt.Sprintf(pick(ko, "An end-to-end check fails: %s", "종단 검증이 실패함: %s"), orDash(clip(c.Command, criticalQuoteMax)))
	case GoalEndCheckerIncomplete:
		return fmt.Sprintf(pick(ko, "No checker gave an end-to-end verdict: %s", "종단 검증 검사자가 판정을 내지 못함: %s"), orDash(quote))
	case GoalEndRepeatedQuestion:
		return fmt.Sprintf(pick(ko, "The same question was asked again: %s", "같은 질문을 다시 물음: %s"), orDash(quote))
	case GoalEndPRClosed:
		if c.PR > 0 {
			return fmt.Sprintf(pick(ko, "PR #%d was closed without merging", "PR #%d이 머지 없이 닫혔다"), c.PR)
		}
		return pick(ko, "The pull request was closed without merging", "PR이 머지 없이 닫혔다")
	case GoalEndSpendLimit:
		if limit := spendLimitFigures(c.Detail); limit != "" {
			return fmt.Sprintf(pick(ko, "The spend limit set in TARS is reached (%s)", "TARS에 정한 금액 한도에 닿음 (%s)"), limit)
		}
		return pick(ko, "The spend limit set in TARS is reached", "TARS에 정한 금액 한도에 닿음")
	case GoalEndBotUnavailable:
		return fmt.Sprintf(pick(ko, "The bot %s cannot run: its engine is unavailable", "봇 %s을(를) 실행할 수 없다: 엔진을 쓸 수 없음"), orDash(quote))
	case GoalEndBotSessionMissing:
		return fmt.Sprintf(pick(ko, "The bot %s lost its conversation; going on starts a new one", "봇 %s의 대화가 사라졌다. 계속하면 새 대화로 시작한다"), orDash(quote))
	case GoalEndUncheckedMerge:
		if c.PR > 0 {
			return fmt.Sprintf(pick(ko, "PR #%d has no checks at all: merging it needs your go-ahead", "PR #%d에 검사가 하나도 없다: 머지하려면 확인이 필요하다"), c.PR)
		}
		return pick(ko, "The pull request has no checks at all: merging it needs your go-ahead", "PR에 검사가 하나도 없다: 머지하려면 확인이 필요하다")
	case IrreversibleRefused:
		return fmt.Sprintf(pick(ko, "Tried something that cannot be undone, refused: %s", "되돌릴 수 없는 명령을 하려 해서 막음: %s"), orDash(command))
	case IrreversibleRan:
		return fmt.Sprintf(pick(ko, "Ran something that cannot be undone: %s", "되돌릴 수 없는 명령이 실행됨: %s"), orDash(command))
	case IrreversiblePushRefused:
		switch c.Detail {
		case PushDelete:
			return fmt.Sprintf(pick(ko, "A push that deletes a remote branch was refused: %s", "원격 브랜치를 지우는 push를 막음: %s"), orDash(command))
		case PushDefaultBranch:
			return fmt.Sprintf(pick(ko, "A push straight to the default branch was refused: %s", "기본 브랜치로 바로 하는 push를 막음: %s"), orDash(command))
		}
		return fmt.Sprintf(pick(ko, "A push that rewrites another branch was refused: %s", "다른 브랜치를 덮어쓰는 push를 막음: %s"), orDash(command))
	case IrreversibleForcePushed:
		if c.PR > 0 {
			return fmt.Sprintf(pick(ko, "PR #%d's history was rewritten (a force push)", "PR #%d의 기록이 덮어써짐(강제 push)"), c.PR)
		}
		return pick(ko, "The pull request's history was rewritten (a force push)", "PR의 기록이 덮어써짐(강제 push)")
	case SecretPushRefused, SecretAtGate:
		return fmt.Sprintf(pick(ko, "What looks like a secret is about to go out: %s", "비밀로 보이는 글이 나가려 함: %s"), orDash(clip(c.Detail, criticalQuoteMax)))
	case GoalEndGHUnavailable:
		// The error text is not quoted: it may name local paths.
		return pick(ko, "gh cannot read the pull request: not installed, signed out or offline", "gh로 PR 상태를 읽을 수 없다: 없거나 로그아웃됐거나 연결이 끊김")
	}
	return pick(ko, "The task cannot go on by itself", "작업이 스스로 더 나아갈 수 없다")
}

// retries words a retry count.
func retries(n int, ko bool) string {
	switch {
	case ko:
		return fmt.Sprintf("재시도 %d번", n)
	case n == 1:
		return "1 retry"
	}
	return fmt.Sprintf("%d retries", n)
}

// spendLimitFigures is the "daily: 12.40 >= 10.00 USD" inside TARS's own
// spend limit error, with the amounts cut to cents; "" when absent.
func spendLimitFigures(errText string) string {
	open := strings.LastIndex(errText, "(")
	if open < 0 {
		return ""
	}
	inner := errText[open+1:]
	if i := strings.Index(inner, ")"); i >= 0 {
		inner = inner[:i]
	}
	if !strings.Contains(strings.ToLower(inner), "usd") {
		return ""
	}
	fields := strings.Fields(inner)
	for i, f := range fields {
		if dot := strings.Index(f, "."); dot >= 0 && len(f) > dot+3 && strings.Trim(f, "0123456789.") == "" {
			fields[i] = f[:dot+3]
		}
	}
	return clip(strings.Join(fields, " "), criticalCommandMax)
}

// criticalLabel is one answer's button label. The label depends on what
// the answer does at this stop: "retry" opens a new pull request after a
// closed one, checks again after gh was fixed.
func criticalLabel(c Critical, action string, ko bool) string {
	switch action {
	case CriticalInstruct:
		return pick(ko, "Send instructions", "지시 보내기")
	case CriticalApprove:
		return pick(ko, "Merge", "머지")
	case CriticalAllowOnce:
		return pick(ko, "Allow once", "이번만 허용")
	case CriticalNotSecret:
		return pick(ko, "Not a secret", "비밀 아님")
	case CriticalSkipCheck:
		return pick(ko, "Go on without it", "검사 없이 계속")
	case CriticalStop:
		if c.Kind == CriticalPRClosed {
			return pick(ko, "End the task", "여기서 끝냄")
		}
		return pick(ko, "Stop", "중지")
	case CriticalRetry:
		switch c.Kind {
		case CriticalPRClosed:
			return pick(ko, "New PR, continue", "새 PR로 다시")
		case CriticalNoMeans:
			return pick(ko, "Fixed, continue", "고쳤어, 계속")
		case CriticalSpendLimit:
			return pick(ko, "Continue", "계속")
		case CriticalSecret:
			return pick(ko, "Remove it, go on", "지우고 계속")
		case CriticalChecker:
			return pick(ko, "Check again", "다시 검사")
		case CriticalIrreversible:
			if c.CriticalTakes(CriticalAllowOnce) {
				return pick(ko, "Don't, keep going", "하지 말고 계속")
			}
			return pick(ko, "Keep going", "계속")
		}
		if !c.CriticalTakes(CriticalInstruct) {
			return pick(ko, "Keep going", "계속")
		}
		return pick(ko, "Try again", "한 번 더")
	}
	return action
}
