package focuspipeline

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Template evidence (docs/decisions/focus-first-autonomy.md §7a). When a
// pipeline ends — finished, stopped by a person, or given up by goal mode —
// Go reads what happened on it into one record about the template version
// it ran (Pipeline.TemplateVersion): retries per stage, repeated failures,
// failed checks, decisions the person took back, words the person added,
// findings the person added, critical stops and how it ended. Each fact
// gets an id (E1, E2, …) a later proposal can cite (phase 3b). No model is
// asked anything.
//
// Evidence holds ids and short facts, never a turn's output, a check's log
// or a long text: a person's words and a command are clipped
// (templateEvidenceRunes), and the server redacts them before writing.
//
// CollectHarnessEvidence (harness.go) stays as it is: it feeds the harness
// lessons of a merged pipeline's repository; this feeds its template.

// Kinds of words a person added (SaidNote.Kind).
const (
	SaidInstruct = "instruct" // …/instruct, a note on a card, an answer given on reopen
	SaidGate     = "gate"     // the note with a gate's request changes, instruct or approve
)

// SaidMax and CriticalMarksMax bound what a pipeline keeps for its
// evidence; the oldest go first.
const (
	SaidMax          = 30
	CriticalMarksMax = 20
)

// templateEvidenceRunes is how much of a person's words or a command the
// evidence keeps.
const templateEvidenceRunes = 200

// SaidNote is one thing a person said to the task.
type SaidNote struct {
	Kind   string    `json:"kind"`
	Stage  StageID   `json:"stage"`
	Gate   string    `json:"gate,omitempty"`
	Action string    `json:"action,omitempty"`
	CardID string    `json:"card_id,omitempty"`
	Note   string    `json:"note"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
}

// CriticalMark is one critical stop the pipeline held at (HoldGoal).
type CriticalMark struct {
	Kind   string    `json:"kind"`
	Reason string    `json:"reason"`
	Stage  StageID   `json:"stage"`
	Count  int       `json:"count,omitempty"`
	At     time.Time `json:"at"`
}

func recordSaid(p Pipeline, n SaidNote) Pipeline {
	n.Note = clipRunes(strings.TrimSpace(n.Note), templateEvidenceRunes)
	if n.Note == "" {
		return p
	}
	n.At = n.At.UTC()
	p.Said = append(p.Said, n)
	if extra := len(p.Said) - SaidMax; extra > 0 {
		p.Said = append([]SaidNote(nil), p.Said[extra:]...)
	}
	return p
}

// recordGateSaid keeps a person's note on a gate's answer — request
// changes, instruct, or the note given with an approval (often the reason
// for it). The note belongs to the stage the gate was open in (prev's),
// which an approval leaves. Goal mode's own answers are not a person's
// words.
func recordGateSaid(prev, next Pipeline, ev Event, now time.Time) Pipeline {
	if ev.Kind != EventGate || ev.By == AnswerGoal || strings.TrimSpace(ev.Note) == "" {
		return next
	}
	if ev.Action != GateRequestChanges && ev.Action != GateInstruct && ev.Action != GateApprove {
		return next
	}
	return recordSaid(next, SaidNote{Kind: SaidGate, Stage: prev.Current, Gate: ev.Gate, Action: ev.Action, Note: ev.Note, By: ev.By, At: now})
}

// How a pipeline ended, in its evidence.
const (
	EvidenceEndMerged    = "merged"     // finished with its pull request merged
	EvidenceEndFinished  = "finished"   // finished without a merge stage (or merged by hand)
	EvidenceEndStopped   = "stopped"    // a person stopped it
	EvidenceEndGoalEnded = "goal_ended" // goal mode gave up; a gate waits for a person
)

// Kinds of template evidence items.
const (
	TemplateEvidenceRetries       = "stage_retries"       // a stage retried or reran its fix round
	TemplateEvidenceRepeatedFail  = "repeated_failure"    // one command failed more than once in a stage
	TemplateEvidenceVerifyFailure = "verify_failure"      // a verification command failed
	TemplateEvidenceCIFailure     = "ci_failure"          // a pull request check failed
	TemplateEvidenceReversed      = "reversed"            // a person took a decision back
	TemplateEvidenceSaid          = "said"                // a person added words
	TemplateEvidenceDevFinding    = "developer_finding"   // a person added a finding
	TemplateEvidenceCritical      = "critical"            // goal mode held at a critical stop
	TemplateEvidenceNoProgress    = "no_progress_retries" // goal mode's retries that changed nothing
	TemplateEvidenceEngineSwitch  = "engine_switched"     // goal mode switched engines for a stage that kept failing
	TemplateEvidenceE2EFinding    = "e2e_finding"         // a delegated end-to-end check failed (e2e_delegated.go)
	TemplateEvidenceE2ENoVerdict  = "e2e_no_verdict"      // no checker answered a delegated end-to-end check
	TemplateEvidenceE2ENoScript   = "e2e_script_not_left" // a passed delegated check left no script (e2e_script.go)
	// TemplateEvidenceMemory is a confirmed development memory of the
	// pipeline's repository (devmemory.EvidenceItems, decision M9). It is
	// never recorded in an evidence file: the proposer adds it when it asks,
	// and reads it again before it checks the reply.
	TemplateEvidenceMemory = "memory"
)

// TemplateEvidenceItem is one fact about a pipeline, with the id a
// proposal cites. Only the fields of its kind are set.
type TemplateEvidenceItem struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Stage    StageID `json:"stage,omitempty"`
	CardID   string  `json:"card_id,omitempty"`
	Count    int     `json:"count,omitempty"`
	Command  string  `json:"command,omitempty"`
	ExitCode int     `json:"exit_code,omitempty"`
	TimedOut bool    `json:"timed_out,omitempty"`
	Check    string  `json:"check,omitempty"`
	Title    string  `json:"title,omitempty"`
	Decision string  `json:"decision,omitempty"`
	Severity string  `json:"severity,omitempty"`
	Text     string  `json:"text,omitempty"`
	By       string  `json:"by,omitempty"`
	Critical string  `json:"critical,omitempty"`
	Reason   string  `json:"reason,omitempty"`
}

// StageEvidence is one stage's numbers.
type StageEvidence struct {
	Stage  StageID     `json:"stage"`
	Kind   StageID     `json:"kind"`
	Status StageStatus `json:"status"`
	Rounds int         `json:"rounds"`
	// Retries counts the stage's blocked-gate retries (by anyone) and its
	// fix rounds after the first (review and pr_review kinds).
	Retries  int `json:"retries"`
	Failures int `json:"failures"`
}

// TemplateEvidence is one ended pipeline's record about its template.
type TemplateEvidence struct {
	SessionID string      `json:"session_id"`
	Template  TemplateRef `json:"template"`
	// Repo is the main checkout of the repository the pipeline worked in,
	// recorded only while development memory is on (its memories become
	// evidence, decision M9); empty otherwise.
	Repo string `json:"repo,omitempty"`
	// Goal is the task's first line, clipped.
	Goal   string    `json:"goal,omitempty"`
	End    string    `json:"end"`
	Reason string    `json:"reason,omitempty"`
	Ended  time.Time `json:"ended"`
	// Retries is the sum of the stages' retries; GoalPushes what goal mode
	// spent of its budget, counting budgets a critical stop gave back.
	Retries    int                    `json:"retries"`
	GoalPushes int                    `json:"goal_pushes,omitempty"`
	Criticals  int                    `json:"criticals,omitempty"`
	Stages     []StageEvidence        `json:"stages"`
	Items      []TemplateEvidenceItem `json:"items"`
}

// TemplateRefOf is the template a pipeline names: its recorded version, or
// for a pipeline from before versions the id alone (version 0, no hash).
func TemplateRefOf(p Pipeline) TemplateRef {
	if p.TemplateVersion != nil {
		return *p.TemplateVersion
	}
	id := p.Template
	if id == "" {
		id = DevTemplateID
	}
	return TemplateRef{ID: id, Builtin: isBuiltinTemplateID(id)}
}

// TemplateEvidenceEnd says how a pipeline ended, or "" while it has not:
// it finished, a person stopped it, or goal mode ended without finishing
// and left a gate to a person. A pipeline held at a critical stop has not
// ended: it waits for one answer.
func TemplateEvidenceEnd(p Pipeline) (end, reason string) {
	switch {
	case Finished(p):
		if p.PR != nil && p.PR.State == PRStateMerged {
			return EvidenceEndMerged, ""
		}
		return EvidenceEndFinished, ""
	case p.Stopped():
		return EvidenceEndStopped, ""
	case p.GoalMode != nil && p.GoalMode.EndedAt != nil && !p.GoalMode.Enabled &&
		p.GoalMode.EndReason != GoalEndFinished && p.GoalMode.EndReason != GoalEndDisabled:
		return EvidenceEndGoalEnded, p.GoalMode.EndReason
	}
	return "", ""
}

// CollectTemplateEvidence reads an ended pipeline's evidence. ok is false
// while the pipeline has not ended. Pure: no model, no I/O.
func CollectTemplateEvidence(p Pipeline) (TemplateEvidence, bool) {
	end, reason := TemplateEvidenceEnd(p)
	if end == "" {
		return TemplateEvidence{}, false
	}
	ev := TemplateEvidence{
		SessionID: p.SessionID, Template: TemplateRefOf(p),
		Goal: clipRunes(strings.TrimSpace(strings.SplitN(strings.TrimSpace(p.Goal), "\n", 2)[0]), 120),
		End:  end, Reason: reason, Ended: p.UpdatedAt.UTC(),
		Stages: []StageEvidence{}, Items: []TemplateEvidenceItem{},
	}
	add := func(it TemplateEvidenceItem) {
		it.ID = "E" + strconv.Itoa(len(ev.Items)+1)
		ev.Items = append(ev.Items, it)
	}

	// Per stage: rounds, retries, failures.
	retries := map[StageID]int{}
	failures := map[StageID]int{}
	type failKey struct {
		stage StageID
		key   string
	}
	repeated := map[failKey]int{}
	var failOrder []failKey
	failFact := map[failKey]FailureFact{}
	countFailure := func(stage StageID, fact FailureFact) {
		failures[stage]++
		if strings.TrimSpace(fact.Command) == "" {
			return
		}
		k := failKey{stage, fact.key()}
		if repeated[k] == 0 {
			failOrder = append(failOrder, k)
			failFact[k] = fact
		}
		repeated[k]++
	}
	for _, c := range p.Cards {
		switch c.Kind {
		case CardGate:
			if stoppedGateOf(p, c) != GateBlocked {
				continue
			}
			if c.State == CardDecided && (c.Decision == GateRetry || c.Decision == GateInstruct) {
				retries[c.Stage]++
			}
			// A failed check that reached the stage's limit is on the
			// blocked gate's card, not a failure card.
			var fact BlockedFact
			if decodePayload(c.Payload, &fact) && fact.Failure != nil && fact.Reason != BlockedCheckerIncomplete {
				countFailure(c.Stage, *fact.Failure)
			}
		case CardFailure:
			var fact FailureFact
			if decodePayload(c.Payload, &fact) {
				countFailure(c.Stage, fact)
			}
		}
	}
	for _, s := range p.Stages {
		r := retries[s.ID]
		switch s.KindOf() {
		case StageReview, StagePRReview:
			r += max(0, s.Iteration-1)
		}
		ev.Stages = append(ev.Stages, StageEvidence{
			Stage: s.ID, Kind: s.KindOf(), Status: s.Status, Rounds: s.Iteration, Retries: r, Failures: failures[s.ID],
		})
		ev.Retries += r
		if r > 0 {
			add(TemplateEvidenceItem{Kind: TemplateEvidenceRetries, Stage: s.ID, Count: r})
		}
	}
	for _, k := range failOrder {
		fact := failFact[k]
		it := TemplateEvidenceItem{
			Kind: TemplateEvidenceVerifyFailure, Stage: k.stage,
			Command: clipRunes(strings.TrimSpace(fact.Command), templateEvidenceRunes), ExitCode: fact.ExitCode, TimedOut: fact.TimedOut,
		}
		if fact.Check != nil {
			it.Check = clipRunes(strings.TrimSpace(fact.Check.Screen), 80)
		}
		if n := repeated[k]; n > 1 {
			it.Kind, it.Count = TemplateEvidenceRepeatedFail, n
		}
		add(it)
	}

	// Cards: failed CI checks, findings a person added, decisions taken back.
	seenChecks := map[string]bool{}
	for _, c := range p.Cards {
		if c.Kind == CardFinding {
			var f PRFinding
			if decodePayload(c.Payload, &f) {
				if strings.HasPrefix(f.Key, "check:") {
					name := strings.TrimPrefix(c.Title, "CI check failed: ")
					if name != "" && !seenChecks[name] {
						seenChecks[name] = true
						add(TemplateEvidenceItem{Kind: TemplateEvidenceCIFailure, Stage: c.Stage, CardID: c.ID, Check: clipRunes(name, 120)})
					}
				}
				if f.Source == FindingSourceDeveloper && c.Reopens == "" {
					add(TemplateEvidenceItem{
						Kind: TemplateEvidenceDevFinding, Stage: c.Stage, CardID: c.ID,
						Title: clipRunes(strings.TrimSpace(c.Title), 120), Severity: strings.TrimSpace(f.Severity), Decision: c.Decision,
					})
				}
			}
		}
		if c.Reversed() {
			add(TemplateEvidenceItem{
				Kind: TemplateEvidenceReversed, Stage: c.Stage, CardID: c.ID,
				Title: clipRunes(strings.TrimSpace(c.Title), 120), Decision: c.Decision, By: c.ReversedBy,
			})
		}
	}

	// Words a person added, and critical stops.
	for _, n := range p.Said {
		add(TemplateEvidenceItem{Kind: TemplateEvidenceSaid, Stage: n.Stage, CardID: n.CardID, Text: n.Note, By: n.By, Reason: n.Kind})
	}
	pushes := 0
	for _, c := range p.Criticals {
		ev.Criticals++
		if c.Reason == GoalEndExhausted {
			pushes += c.Count // ReleaseCritical gave the budget back
		}
		add(TemplateEvidenceItem{Kind: TemplateEvidenceCritical, Stage: c.Stage, Critical: c.Kind, Reason: c.Reason, Count: c.Count})
	}
	if g := p.GoalMode; g != nil {
		ev.GoalPushes = pushes + g.Pushes
		if g.EmptyRetries > 0 {
			add(TemplateEvidenceItem{Kind: TemplateEvidenceNoProgress, Stage: p.Current, Count: g.EmptyRetries})
		}
	}
	// Last, so the ids of every item above stay what they were before the
	// switch existed.
	if sw := p.EngineSwitched; sw != nil {
		add(TemplateEvidenceItem{
			Kind: TemplateEvidenceEngineSwitch, Stage: sw.Stage, Reason: sw.Reason, Count: sw.Retries,
			Command: clipRunes(sw.Command, 200), ExitCode: sw.ExitCode, Title: engineSwitchLabel(*sw),
		})
	}
	// Delegated end-to-end checks, after everything older for the same
	// reason: a failed check, and a check no checker answered.
	for _, c := range p.Cards {
		switch c.Kind {
		case CardFinding:
			var f Finding
			if decodePayload(c.Payload, &f) && f.Source == FindingSourceE2E && c.Reopens == "" {
				add(TemplateEvidenceItem{
					Kind: TemplateEvidenceE2EFinding, Stage: c.Stage, CardID: c.ID,
					Title: clipRunes(strings.TrimPrefix(strings.TrimSpace(c.Title), E2EFindingTitlePrefix), 120), Decision: c.Decision,
				})
			}
		case CardGate:
			var fact BlockedFact
			if stoppedGateOf(p, c) == GateBlocked && decodePayload(c.Payload, &fact) && fact.Reason == BlockedCheckerIncomplete {
				it := TemplateEvidenceItem{Kind: TemplateEvidenceE2ENoVerdict, Stage: c.Stage, CardID: c.ID, Decision: c.Decision}
				if fact.Failure != nil {
					it.Command = clipRunes(strings.TrimSpace(fact.Failure.Command), templateEvidenceRunes)
				}
				add(it)
			}
		}
	}
	// A passed delegated check that left no script, last for the same
	// reason.
	for _, c := range p.Cards {
		if c.Kind != CardNotice || c.Title != NoticeE2EScriptNotLeft {
			continue
		}
		var n struct {
			Goal   string `json:"goal"`
			Reason string `json:"reason"`
		}
		if decodePayload(c.Payload, &n) {
			add(TemplateEvidenceItem{Kind: TemplateEvidenceE2ENoScript, Stage: c.Stage, CardID: c.ID, Title: clipRunes(strings.TrimSpace(n.Goal), 120), Reason: n.Reason})
		}
	}
	return ev, true
}

// Redacted is ev with the free text of its items — a person's words, a
// command, a title — passed through redact (the server's secret
// redaction).
func (ev TemplateEvidence) Redacted(redact func(string) string) TemplateEvidence {
	if redact == nil {
		return ev
	}
	out := ev
	out.Goal = redact(ev.Goal)
	out.Items = make([]TemplateEvidenceItem, len(ev.Items))
	for i, it := range ev.Items {
		it.Text, it.Command, it.Title = redact(it.Text), redact(it.Command), redact(it.Title)
		out.Items[i] = it
	}
	return out
}

// TemplateVersionStats are one template version's numbers, from the
// evidence of the pipelines that ran it.
type TemplateVersionStats struct {
	Version int    `json:"version"`
	Hash    string `json:"hash,omitempty"`
	Tasks   int    `json:"tasks"`
	Merged  int    `json:"merged"`
	// Finished counts finished pipelines, merged ones included.
	Finished    int     `json:"finished"`
	Stopped     int     `json:"stopped"`
	GoalEnded   int     `json:"goal_ended"`
	MeanRetries float64 `json:"mean_retries"`
	Criticals   int     `json:"criticals"`
}

// TemplateStats groups evidence by version: for a user template by its
// version number, for a built-in one (always version 0) by hash, since a
// new build may change its content. Rows are newest version first; rows
// of a built-in template keep the order their hashes were first seen in,
// newest first.
func TemplateStats(evidence []TemplateEvidence) []TemplateVersionStats {
	type key struct {
		n    int
		hash string
	}
	rows := map[key]*TemplateVersionStats{}
	retries := map[key]int{}
	var order []key
	latest := map[key]time.Time{}
	for _, ev := range evidence {
		k := key{n: ev.Template.Version}
		if ev.Template.Version == 0 {
			k.hash = ev.Template.Hash
		}
		row := rows[k]
		if row == nil {
			row = &TemplateVersionStats{Version: k.n, Hash: k.hash}
			if k.n > 0 {
				row.Hash = ev.Template.Hash
			}
			rows[k] = row
			order = append(order, k)
		}
		row.Tasks++
		switch ev.End {
		case EvidenceEndMerged:
			row.Merged++
			row.Finished++
		case EvidenceEndFinished:
			row.Finished++
		case EvidenceEndStopped:
			row.Stopped++
		case EvidenceEndGoalEnded:
			row.GoalEnded++
		}
		row.Criticals += ev.Criticals
		retries[k] += ev.Retries
		if ev.Ended.After(latest[k]) {
			latest[k] = ev.Ended
		}
	}
	out := make([]TemplateVersionStats, 0, len(order))
	for _, k := range order {
		row := *rows[k]
		row.MeanRetries = float64(retries[k]) / float64(row.Tasks)
		out = append(out, row)
	}
	// Newest first: by version, then (version 0) by the latest task.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Version != out[j].Version {
			return out[i].Version > out[j].Version
		}
		return latest[key{0, out[i].Hash}].After(latest[key{0, out[j].Hash}])
	})
	return out
}
