package focuspipeline

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// The engine switch (docs/decisions/focus-first-autonomy.md, phase 4, D4).
//
// Goal mode retries a blocked step on the engine that got stuck on it. When
// the same step keeps failing — the same verification failure again, a fix
// round limit, retries that change nothing, a spent budget — a pipeline
// that opted in (SecondEngine, set by the server at create for a pipeline
// with critical stops) switches engines once before it stops: the next
// turns of that step run on a second engine, in a conversation of their own
// that starts with the goal, the plan and what failed. Once the step passes,
// the original engine takes the following steps again. If the step fails
// on the second engine too, the pipeline holds at a critical stop (C4).
//
// Whether to switch is read from facts the pipeline already records
// (EngineSwitchTrigger). No model is asked which engine is better, nothing
// carries over between the engines but the working tree, and a pipeline
// switches at most once.

// SecondEngineAuto is the opt-in that lets the server pick the second
// engine when it switches: a codex-cli tier when Codex can run, else a fresh
// conversation on the session's own engine.
const SecondEngineAuto = "auto"

// NoticeEngineSwitched is the notice a switch leaves.
const NoticeEngineSwitched = "engine switched"

// GoalEndSecondEngineFailed: the step the pipeline switched engines for
// failed again on the second engine.
const GoalEndSecondEngineFailed = "second_engine_failed"

// EngineSwitchPushes is the room a switch gives the second engine when the
// first one spent the budget: at most this many retries and pushes before
// the budget is spent again.
const EngineSwitchPushes = 5

// EngineSwitch is the one switch a pipeline made.
type EngineSwitch struct {
	At time.Time `json:"at"`
	// Stage is the stage it switched for: the second engine works while
	// that stage is current.
	Stage StageID `json:"stage"`
	// Reason is what made it switch: a blocked gate's reason (repeated,
	// limit, pr_fix_limit, no_progress) or the goal-mode end it replaced
	// (no_progress, exhausted).
	Reason string `json:"reason"`
	// Kind is what switched: stuck (this automatic switch), manual (a
	// person's handoff) or limit (a usage limit); "" on a record written
	// before kinds, which is stuck.
	Kind string `json:"kind,omitempty"`
	// FromRef and ToRef are the engines (engine refs), Gen the generation
	// the switch started. A switch made on a tier records the engine that
	// tier was bound to.
	FromRef string `json:"from_ref,omitempty"`
	ToRef   string `json:"to_ref,omitempty"`
	Gen     int    `json:"gen,omitempty"`
	// From and To are the provider kinds. Fresh says To is the same
	// engine in a new conversation (no other engine could be used).
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// FromTier and ToTier are read only: switches recorded before engine
	// refs named tiers, and such a pipeline still runs on ToTier.
	FromTier string `json:"from_tier,omitempty"`
	ToTier   string `json:"to_tier,omitempty"`
	Fresh    bool   `json:"fresh,omitempty"`
	// Retries is how many retries and pushes goal mode had spent when it
	// switched; Command and ExitCode the failed check, when one failed.
	Retries  int    `json:"retries,omitempty"`
	Command  string `json:"command,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
}

// engineSwitchBlocked are the blocked gate reasons a repeated failure of
// one step leaves.
var engineSwitchBlocked = []string{BlockedRepeated, BlockedLimit, BlockedPRFixLimit, BlockedNoProgress}

// EngineSwitchTrigger is why goal mode's step on p calls for the engine
// switch, "" when it does not: the pipeline opted in, has no bots (their
// engines are their own), never switched, holds at no stop, and step is
// either the retry of a blocked gate a repeated failure raised or the end
// goal mode would reach at such a gate (no progress, a spent budget).
// Pure.
func EngineSwitchTrigger(p Pipeline, step GoalStep) string {
	if p.SecondEngine == "" || !p.CriticalStops || !p.GoalActive() || p.GoalMode.Held || p.EngineSwitched != nil || p.HasBots() {
		return ""
	}
	if p.EngineReservation.Pending() {
		// The person's handoff comes first: the blocked gate's retry is its
		// boundary (HandoffDue), and no automatic switch is spent.
		return ""
	}
	return engineFailureReason(p, step)
}

// EngineSwitchDue reports whether the step calls for the engine switch.
func EngineSwitchDue(p Pipeline, step GoalStep) bool { return EngineSwitchTrigger(p, step) != "" }

// engineFailureReason is the repeated failure of one step that step stands
// on, "" for any other step.
func engineFailureReason(p Pipeline, step GoalStep) string {
	if p.OpenGate != GateBlocked {
		return ""
	}
	fact := p.openBlockedFact()
	if fact.UsageLimit || fact.BotUnavailable || fact.BotSessionMissing != "" || fact.Reason == BlockedCheckerIncomplete || (fact.Failure != nil && fact.Failure.E2E && !p.DelegatedE2E()) {
		return ""
	}
	switch {
	case step.Kind == GoalEnd && (step.Reason == GoalEndNoProgress || step.Reason == GoalEndExhausted):
		return step.Reason
	case step.Kind == GoalGate && step.Gate == GateBlocked && step.Action == GateRetry && slices.Contains(engineSwitchBlocked, fact.Reason):
		return fact.Reason
	}
	return ""
}

// EngineActive reports whether p's turns run on the second engine: it
// switched, and the stage it switched for is still current.
func (p Pipeline) EngineActive() bool {
	sw := p.EngineSwitched
	return sw != nil && p.Current == sw.Stage && !Finished(p)
}

// SwitchEngine records the switch sw on p: the notice, and room for the
// second engine — the run of empty retries starts over and a spent budget
// gets EngineSwitchPushes back. The blocked gate stays open; goal mode's
// next step retries it, on the second engine.
func SwitchEngine(p Pipeline, sw EngineSwitch, now time.Time) Pipeline {
	if p.EngineSwitched != nil || !p.GoalActive() {
		return p
	}
	next := p.clone()
	at := now.UTC()
	sw.At, sw.Stage = at, next.Current
	g := next.GoalMode
	sw.Retries = g.Pushes
	if f := next.openBlockedFact().Failure; f != nil {
		sw.Command, sw.ExitCode = clip(firstLine(f.Command), maxCriticalDetail), f.ExitCode
	}
	if sw.Kind == "" {
		sw.Kind = EngineSwitchStuck
	}
	next.EngineSwitched = &sw
	next.EngineLog = append(next.EngineLog, sw)
	g.LastRetry, g.EmptyRetries = nil, 0
	if room := g.MaxPushes - EngineSwitchPushes; g.Pushes > room {
		g.Pushes = max(room, 0)
	}
	next.addCard(CardNotice, 0, NoticeEngineSwitched, engineSwitchPayload(sw), at)
	next.UpdatedAt = at
	return next
}

// EngineSwitchStep is step for a pipeline whose second engine works: a
// repeated failure of the step it switched for — on a gate raised after
// the switch — ends goal mode there (GoalEndSecondEngineFailed), which a
// pipeline with critical stops holds as C4. Any other step is returned as
// it is. Pure.
func EngineSwitchStep(p Pipeline, step GoalStep) GoalStep {
	if !p.EngineActive() || engineFailureReason(p, step) == "" {
		return step
	}
	if i := p.openGateCard(); i < 0 || !p.Cards[i].CreatedAt.After(p.EngineSwitched.At) {
		return step // the gate the switch was made for: its retry is the second engine's first turn
	}
	return GoalStep{Kind: GoalEnd, Reason: GoalEndSecondEngineFailed}
}

// engineHandoffExcerpt bounds the failure output the second engine's first
// turn quotes.
const engineHandoffExcerpt = 1500

// EngineHandoff is what the second engine's first turn is told: it takes
// over a task another engine got stuck on, in a new conversation, with the
// goal, the plan, the checks and what failed — all of it read from the
// pipeline, nothing from the other engine's conversation. "" when p is not
// on its second engine.
func EngineHandoff(p Pipeline) string {
	sw := p.EngineSwitched
	if sw == nil || !p.EngineActive() {
		return ""
	}
	var b strings.Builder
	b.WriteString("<focus-engine-switch>\n")
	fmt.Fprintf(&b, "Another engine worked on this task until now and kept failing at the %s stage (%s). You take this stage over in a new conversation: none of its conversation is here. The working tree holds everything it changed; read it before changing anything. When this stage passes, the other engine takes the next stages again.\n", sw.Stage, engineSwitchReasonText(sw.Reason))
	goal := ""
	if p.Plan != nil {
		goal = strings.TrimSpace(p.Plan.Goal)
	}
	if goal != "" {
		fmt.Fprintf(&b, "\nGoal:\n%s\n", goal)
	}
	if p.Plan != nil {
		if tasks := p.stageTasks(sw.Stage); len(tasks) > 0 {
			b.WriteString("\nApproved tasks for this stage:\n")
			for _, t := range tasks {
				fmt.Fprintf(&b, "- %s", strings.TrimSpace(t.Title))
				if done := strings.TrimSpace(t.Done); done != "" {
					fmt.Fprintf(&b, " (done when: %s)", done)
				}
				b.WriteString("\n")
			}
		}
		if len(p.Plan.Verify) > 0 {
			b.WriteString("\nChecks that must pass (exit code 0):\n")
			for _, v := range p.Plan.Verify {
				fmt.Fprintf(&b, "- %s\n", v)
			}
		}
	}
	if f := p.openBlockedFact().Failure; f != nil {
		b.WriteString("\nWhat failed last:\n")
		fmt.Fprintf(&b, "- command: %s (exit %d", strings.TrimSpace(f.Command), f.ExitCode)
		if f.TimedOut {
			b.WriteString(", timed out")
		}
		b.WriteString(")\n")
		if c := f.Check; c != nil {
			fmt.Fprintf(&b, "- check: %s: expected %s, but saw %s\n", c.Screen, c.Expected, c.Seen)
		}
		if ex := strings.TrimSpace(f.Excerpt); ex != "" {
			fmt.Fprintf(&b, "- output (end):\n%s\n", clipTail(ex, engineHandoffExcerpt))
		}
	}
	fmt.Fprintf(&b, "\nRetries and pushes the other engine spent: %d.\n", sw.Retries)
	b.WriteString("Do not repeat what it tried: find why the step keeps failing, fix that, and run the checks yourself before you finish.\n")
	b.WriteString("</focus-engine-switch>")
	return b.String()
}

// engineSwitchReasonText words a switch's reason for the handoff.
func engineSwitchReasonText(reason string) string {
	switch reason {
	case BlockedRepeated:
		return "the same failure came back"
	case BlockedLimit, BlockedPRFixLimit:
		return "the fix rounds reached their limit"
	case BlockedNoProgress:
		return "retries changed nothing"
	case GoalEndExhausted:
		return "the retry budget was spent"
	}
	return reason
}

// clipTail keeps the last n runes of s.
func clipTail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

// engineSwitchPayload is a switch's notice card payload.
func engineSwitchPayload(sw EngineSwitch) map[string]any {
	payload := map[string]any{
		"kind": sw.Kind, "reason": sw.Reason, "stage": string(sw.Stage),
		"from": sw.From, "from_ref": sw.FromRef, "to": sw.To, "to_ref": sw.ToRef,
		"fresh": sw.Fresh, "retries": sw.Retries, "new_conversation": true,
	}
	if sw.Gen > 0 {
		payload["gen"] = sw.Gen
	}
	return payload
}

// engineSwitchLabel names a switch's engines: "claude-code-cli → codex-cli
// (codex)", or "same engine, new conversation".
func engineSwitchLabel(sw EngineSwitch) string {
	if sw.Fresh {
		return "same engine, new conversation"
	}
	to := sw.To
	switch {
	case sw.ToRef != "":
		to = sw.ToRef
	case sw.ToTier != "":
		to += " (" + sw.ToTier + ")"
	}
	if sw.From == "" {
		return "→ " + to
	}
	return sw.From + " → " + to
}
