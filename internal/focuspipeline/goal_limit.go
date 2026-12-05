package focuspipeline

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Waiting out a subscription's usage limit (focus-first-autonomy.md, A4 and
// D8). A turn the provider refused because the allowance is spent is not a
// critical stop: nothing is wrong and nobody has to decide anything. On a
// pipeline with CriticalStops goal mode stays on, waits until the limit
// lifts and retries the turn itself, without drawing on the push budget.
// Without the opt-in goal mode ends as before (GoalEndUsageLimit), which
// is what easy mode's "paused, Continue" is built on.
//
// When it lifts is read from the provider's own words on the failed turn
// ("resets 2:40pm (Asia/Seoul)", or a time given as a number). When they
// say nothing readable the retry waits goalLimitBase and doubles for each
// retry that hit the limit again, up to goalLimitMax.

const (
	goalLimitBase = 30 * time.Minute
	goalLimitMax  = 4 * time.Hour
	// goalLimitMargin is added to the provider's time: a retry sent the
	// second the limit lifts is refused as often as not.
	goalLimitMargin = time.Minute
)

// resetsClock reads "2:40pm", "2pm", "14:40" and an optional "(Zone)".
var resetsClock = regexp.MustCompile(`(?i)\b(\d{1,2})(?::(\d{2}))?\s*(am|pm)?(?:\s*\(([^)]+)\))?`)

// ResetsClock is the next time after from that the provider's words name
// ("2:40pm (Asia/Seoul)"): the clock time in the zone they give, or in
// from's own zone when they give none. ok is false when the words hold no
// clock time or a zone that cannot be loaded.
func ResetsClock(words string, from time.Time) (time.Time, bool) {
	m := resetsClock.FindStringSubmatch(strings.TrimSpace(words))
	if m == nil {
		return time.Time{}, false
	}
	hour, _ := strconv.Atoi(m[1])
	minute := 0
	if m[2] != "" {
		minute, _ = strconv.Atoi(m[2])
	}
	switch strings.ToLower(m[3]) {
	case "am":
		if hour == 12 {
			hour = 0
		}
	case "pm":
		if hour < 12 {
			hour += 12
		}
	default:
		if m[2] == "" {
			return time.Time{}, false // a bare number is not a time
		}
	}
	if hour > 23 || minute > 59 {
		return time.Time{}, false
	}
	loc := from.Location()
	if zone := strings.TrimSpace(m[4]); zone != "" {
		loaded, err := time.LoadLocation(zone)
		if err != nil {
			return time.Time{}, false
		}
		loc = loaded
	}
	local := from.In(loc)
	at := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !at.After(local) {
		at = at.AddDate(0, 0, 1)
	}
	return at, true
}

// GoalLimitResume is when goal mode retries the turn the open blocked gate
// says a subscription's usage limit refused; ok is false when the gate is
// not such a stop. Pure: the gate card's own time is where the wait starts.
func GoalLimitResume(p Pipeline) (time.Time, bool) {
	fact := p.UsageLimitStop()
	if fact == nil || SpendLimitError(fact.Error) {
		return time.Time{}, false
	}
	failed := p.UpdatedAt
	if i := p.openGateCard(); i >= 0 {
		failed = p.Cards[i].CreatedAt
	}
	if fact.ResetsAt != nil {
		return fact.ResetsAt.Add(goalLimitMargin), true
	}
	if at, ok := ResetsClock(fact.Resets, failed); ok {
		return at.Add(goalLimitMargin).UTC(), true
	}
	wait := goalLimitBase
	if g := p.GoalMode; g != nil {
		for range max(g.LimitRetries, 0) {
			if wait *= 2; wait >= goalLimitMax {
				wait = goalLimitMax
				break
			}
		}
	}
	return failed.Add(wait).UTC(), true
}

// goalLimitStep waits for the limit to lift, then retries the gate without
// drawing on the budget.
func goalLimitStep(p Pipeline, now time.Time) GoalStep {
	until, _ := GoalLimitResume(p)
	if now.Before(until) {
		return GoalStep{Kind: GoalWait, Until: until, LimitWait: true}
	}
	step := GoalStep{Kind: GoalGate, Gate: GateBlocked, Action: GateRetry, LimitRetry: true}
	if i := p.openGateCard(); i >= 0 {
		step.CardID = p.Cards[i].ID
	}
	return step
}

// SetGoalResume records when goal mode goes on by itself (a usage limit
// being waited out), for the screens. It is not a change to the pipeline's
// work: UpdatedAt stays.
func SetGoalResume(p Pipeline, at time.Time) Pipeline {
	if !p.GoalActive() {
		return p
	}
	if cur := p.GoalMode.ResumeAt; cur != nil && cur.Equal(at) {
		return p
	}
	next := p.clone()
	at = at.UTC()
	next.GoalMode.ResumeAt = &at
	return next
}
