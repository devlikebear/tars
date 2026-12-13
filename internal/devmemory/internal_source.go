package devmemory

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/secrets"
)

// The internal source (Focus v3 phase 3): when a focus pipeline ends or
// stops, Go reads from the pipeline itself what a person wrote to the task
// — the note given with an approval, a gate's request changes or instruct,
// instructions, notes on cards, answers to the agent's questions, findings
// the developer added — and the plan the model wrote and a person (or goal
// mode) approved. Nothing is read from a log and nothing is sent to a
// model: the quote is the pipeline's own text, so the server checks it
// locally, and a memory's text from this source is never matched by a
// model. A person's words confirm a memory at once (OriginPerson); the
// plan's text, written by the model, follows the usual rule of distinct
// sessions, where a session is the task — a rerun or another engine on
// the same task never counts twice.

// ToolTARS names the internal source: facts read from TARS's own focus
// pipelines.
const ToolTARS Tool = "tars"

// Who wrote a memory's text, on internal memories and their sources.
const (
	OriginPerson = "person"
	OriginModel  = "model"
)

// What an internal fact is.
const (
	FactApprovalNote     = "approval_note"     // the note given with a gate's approval
	FactGateNote         = "gate_note"         // the note with request changes or instruct
	FactInstruction      = "instruction"       // an instruction sent to the task, or a note on a card
	FactReviewReason     = "review_reason"     // a note on a finding the person decided
	FactAnswer           = "answer"            // a person's answer to the agent's question
	FactDeveloperFinding = "developer_finding" // a finding the developer added
	FactPlan             = "plan"              // the approved plan's goal or a task (the model wrote it)
)

// internalTextRunes bounds an internal memory's text; the quote is the
// person's or the plan's own words, already bounded by the pipeline.
const internalTextRunes = MaxNoteText

// InternalFact is one fact read from an ended pipeline.
type InternalFact struct {
	// Fact is what it is (FactApprovalNote, …); Kind the memory kind.
	Fact   string
	Kind   string
	Origin string
	// Text is the memory's text, Quote the words it stands on (the
	// pipeline's own text, never more).
	Text  string
	Quote string
	// Ref is where in the pipeline it is: said:…, card:<id>, plan:….
	Ref   string
	Stage string
	// Context is what the fact is about: the gate, the card's title or
	// the question.
	Context string
	// By is who answered: a person (phone, desk) or goal mode; for a plan
	// fact, who approved the plan.
	By string
	At time.Time
}

// PipelineFacts reads p's internal facts. ok is false while p runs: facts
// are read when it ends or stops (focuspipeline.TemplateEvidenceEnd).
// Pure: no model, no files.
func PipelineFacts(p focuspipeline.Pipeline) ([]InternalFact, bool) {
	if end, _ := focuspipeline.TemplateEvidenceEnd(p); end == "" {
		return nil, false
	}
	var out []InternalFact
	cards := map[string]focuspipeline.Card{}
	for _, c := range p.Cards {
		cards[c.ID] = c
	}
	for _, n := range p.Said {
		if n.By == focuspipeline.AnswerGoal || strings.TrimSpace(n.Note) == "" {
			continue
		}
		f := InternalFact{
			Kind: "decision", Origin: OriginPerson, Text: n.Note, Quote: n.Note, Stage: string(n.Stage), By: n.By, At: n.At,
			Ref: fmt.Sprintf("said:%s:%s:%s", n.At.UTC().Format(time.RFC3339Nano), n.Kind, n.CardID),
		}
		switch {
		case n.Kind == focuspipeline.SaidGate && n.Action == focuspipeline.GateApprove:
			f.Fact, f.Context = FactApprovalNote, n.Gate
		case n.Kind == focuspipeline.SaidGate:
			f.Fact, f.Context = FactGateNote, n.Gate
		case n.CardID != "":
			c, ok := cards[n.CardID]
			f.Fact = FactInstruction
			if ok {
				f.Context = c.Title
				switch c.Kind {
				case focuspipeline.CardFinding:
					f.Fact = FactReviewReason
				case focuspipeline.CardDecision:
					f.Fact = FactAnswer
				}
			}
		default:
			f.Fact = FactInstruction
		}
		out = append(out, f)
	}
	for _, c := range p.Cards {
		if c.Reversed() || c.State != focuspipeline.CardDecided {
			continue
		}
		at := c.CreatedAt
		if c.DecidedAt != nil {
			at = *c.DecidedAt
		}
		switch c.Kind {
		case focuspipeline.CardDecision:
			answer := strings.TrimSpace(c.Decision)
			if !personAnswered(c.DecidedBy) || answer == "" || answer == focuspipeline.DecisionYouDecide {
				continue
			}
			out = append(out, InternalFact{
				Fact: FactAnswer, Kind: "decision", Origin: OriginPerson,
				Text: strings.TrimSpace(c.Title) + " — " + answer, Quote: answer, Ref: "card:" + c.ID,
				Stage: string(c.Stage), Context: strings.TrimSpace(c.Title), By: c.DecidedBy, At: at,
			})
		case focuspipeline.CardFinding:
			var f focuspipeline.Finding
			if c.Reopens != "" || json.Unmarshal(c.Payload, &f) != nil || f.Source != focuspipeline.FindingSourceDeveloper {
				continue
			}
			title := strings.TrimSpace(c.Title)
			if title == "" {
				continue
			}
			where := strings.TrimSpace(f.File)
			if where != "" && f.Line > 0 {
				where = fmt.Sprintf("%s:%d", where, f.Line)
			}
			out = append(out, InternalFact{
				Fact: FactDeveloperFinding, Kind: "pitfall", Origin: OriginPerson, Text: title, Quote: title,
				Ref: "card:" + c.ID, Stage: string(c.Stage), Context: where, By: c.DecidedBy, At: c.CreatedAt,
			})
		}
	}
	out = append(out, planFacts(p)...)
	return out, true
}

// personAnswered reports whether by is a person (phone or desk).
func personAnswered(by string) bool {
	return by == focuspipeline.AnswerDesk || by == focuspipeline.AnswerPhone
}

// planFacts are the approved plan's goal and task titles. The model wrote
// them; By is who approved the plan.
func planFacts(p focuspipeline.Pipeline) []InternalFact {
	if p.Plan == nil {
		return nil
	}
	approval := -1
	for i, c := range p.Cards {
		stage, _ := p.Stage(c.Stage)
		if c.Kind == focuspipeline.CardGate && stage.KindOf() == focuspipeline.StagePlan && c.Title == focuspipeline.PlanGateTitle &&
			c.State == focuspipeline.CardDecided && c.Decision == focuspipeline.GateApprove && !c.Reversed() {
			approval = i
		}
	}
	if approval < 0 {
		return nil
	}
	card := p.Cards[approval]
	at := card.CreatedAt
	if card.DecidedAt != nil {
		at = *card.DecidedAt
	}
	fact := func(ref, text string) InternalFact {
		return InternalFact{
			Fact: FactPlan, Kind: "decision", Origin: OriginModel, Text: text, Quote: text, Ref: ref,
			Stage: string(card.Stage), Context: focuspipeline.GatePlan, By: card.DecidedBy, At: at,
		}
	}
	var out []InternalFact
	if goal := planLine(p.Plan.Goal); goal != "" {
		out = append(out, fact("plan:goal", goal))
	}
	for i, task := range p.Plan.Tasks {
		if title := planLine(task.Title); title != "" {
			out = append(out, fact(fmt.Sprintf("plan:task:%d", i+1), title))
		}
	}
	return out
}

func planLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// TaskInfo is the task an ended pipeline's facts come from.
type TaskInfo struct {
	// SessionID is the pipeline's session: the task id.
	SessionID string
	// Title is the task's title as the board shows it.
	Title string
	// Commit is the repository's HEAD now and Files what the task changed
	// (MaxTaskFiles at most), for CheckRevalidation; empty when unknown.
	Commit string
	Files  []string
}

// MaxTaskFiles bounds the files recorded with a task's facts.
const MaxTaskFiles = 50

// RecordResult counts what one recording changed.
type RecordResult struct {
	Added     int `json:"added"`
	Removed   int `json:"removed"`
	Confirmed int `json:"confirmed"`
}

// prepared is a fact ready to store: redacted, clipped, its note id and
// version.
type prepared struct {
	fact    InternalFact
	noteID  string
	version string
}

func prepareFact(f InternalFact, sessionID string) (prepared, bool) {
	f.Text = clipRunesText(oneLineText(secrets.RedactText(f.Text)), internalTextRunes)
	f.Quote = clipRunesText(strings.TrimSpace(secrets.RedactText(f.Quote)), MaxQuoteLen)
	f.Context = clipRunesText(oneLineText(secrets.RedactText(f.Context)), internalTextRunes)
	if f.Text == "" || f.Quote == "" || f.Ref == "" {
		return prepared{}, false
	}
	// The version only tells a changed text from the same one: a plain
	// checksum, not a secure hash (the text is the task's own words).
	h := fnv.New64a()
	_, _ = h.Write([]byte(f.Quote + "\x00" + f.Text))
	return prepared{
		fact:    f,
		noteID:  NoteID(ToolTARS, sessionID, f.Ref+"\x00"+f.Text),
		version: strconv.FormatUint(h.Sum64(), 16),
	}, true
}

func clipFiles(files []string) []string {
	if len(files) > MaxTaskFiles {
		files = files[:MaxTaskFiles]
	}
	return append([]string(nil), files...)
}

func clipRunesText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// RecordPipeline stores task's facts in root's memory, under the memory
// lock. They replace what the same task gave before: a source the task no
// longer has (a corrected note, a reversed decision) is dropped, and a
// memory with no source left is removed. A fact whose text is forgotten
// (forgotten.json) is never stored. A new fact joins a memory of the same
// kind, origin and text from this source, else it starts one. Then every
// internal memory touched is settled: confirmed by a person's words, a pin,
// or confirmSessions distinct tasks (≤ 0: DefaultConfirmSessions); else a
// candidate. Seen is now.
func RecordPipeline(workspace, root string, task TaskInfo, facts []InternalFact, confirmSessions int, now time.Time) (RecordResult, error) {
	var res RecordResult
	if strings.TrimSpace(root) == "" || strings.TrimSpace(task.SessionID) == "" {
		return res, nil
	}
	key := RepoKey(root)
	err := WithMemoryLock(workspace, func() error {
		forgotten, err := LoadForgotten(workspace)
		if err != nil {
			return err
		}
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return err
		}
		wanted := map[string]prepared{}
		var order []string
		for _, fact := range facts {
			p, ok := prepareFact(fact, task.SessionID)
			if !ok || forgotten[Fingerprint(p.fact.Text)] {
				continue
			}
			if _, dup := wanted[p.noteID]; !dup {
				order = append(order, p.noteID)
			}
			wanted[p.noteID] = p
		}
		changed := false
		touched := map[string]bool{}
		have := map[string]bool{}
		kept := f.Memories[:0]
		for _, m := range f.Memories {
			sources := m.Sources[:0]
			for _, s := range m.Sources {
				if s.Tool == ToolTARS && s.SessionID == task.SessionID && wanted[s.NoteID].noteID == "" {
					res.Removed++
					touched[m.ID] = true
					changed = true
					continue
				}
				if s.Tool == ToolTARS && s.SessionID == task.SessionID {
					have[s.NoteID] = true
					if task.Title != "" && s.Task != task.Title {
						s.Task = task.Title
						changed = true
					}
				}
				sources = append(sources, s)
			}
			m.Sources = sources
			if len(m.Sources) == 0 {
				continue
			}
			kept = append(kept, m)
		}
		f.Memories = kept
		for _, id := range order {
			if have[id] {
				continue
			}
			p := wanted[id]
			src := MemorySource{
				NoteID: p.noteID, Tool: ToolTARS, SessionID: task.SessionID, SessionEnd: p.fact.At.UTC(), Quote: p.fact.Quote,
				Origin: p.fact.Origin, Fact: p.fact.Fact, Ref: p.fact.Ref, Version: p.version, Context: p.fact.Context,
				Task: task.Title, By: p.fact.By, Stage: p.fact.Stage,
				Root: root, Commit: task.Commit, Files: clipFiles(task.Files),
			}
			if i := findInternal(f.Memories, p.fact); i >= 0 {
				MergeSource(&f.Memories[i], src, "", now)
				touched[f.Memories[i].ID] = true
			} else {
				m := NewMemory(MemoryID(key, p.noteID), p.fact.Kind, p.fact.Text, src, now)
				m.TextTool, m.TextOrigin = ToolTARS, p.fact.Origin
				f.Memories = append(f.Memories, m)
				touched[m.ID] = true
			}
			res.Added++
			changed = true
		}
		for i := range f.Memories {
			m := &f.Memories[i]
			if !touched[m.ID] || m.TextTool != ToolTARS {
				continue
			}
			if settleInternal(m, confirmSessions, now) {
				res.Confirmed++
			}
		}
		if !changed {
			return nil
		}
		return SaveMemory(workspace, key, f)
	})
	return res, err
}

// findInternal is the internal memory fact joins: same kind, origin and
// text; -1 when none.
func findInternal(memories []Memory, fact InternalFact) int {
	want := Fingerprint(fact.Text)
	for i, m := range memories {
		if m.TextTool == ToolTARS && m.TextOrigin == fact.Origin && m.Kind == fact.Kind && Fingerprint(m.Text) == want {
			return i
		}
	}
	return -1
}

// hasPersonSource reports whether a person's own words stand behind a
// memory.
func hasPersonSource(sources []MemorySource) bool {
	for _, s := range sources {
		if s.Origin == OriginPerson {
			return true
		}
	}
	return false
}

// settleInternal decides an internal memory's state from its sources as
// they are now (they can be dropped, unlike a log's): confirmed by a
// person's words, a pin or confirmSessions distinct tasks, else a
// candidate. It reports whether m was confirmed just now.
func settleInternal(m *Memory, confirmSessions int, now time.Time) bool {
	if confirmSessions <= 0 {
		confirmSessions = DefaultConfirmSessions
	}
	if m.Pinned || hasPersonSource(m.Sources) || DistinctSessions(m.Sources) >= confirmSessions {
		if m.State == StateConfirmed {
			return false
		}
		m.State, m.ConfirmedAt = StateConfirmed, now.UTC()
		return true
	}
	m.State, m.ConfirmedAt = StateCandidate, time.Time{}
	return false
}

// DropPipeline removes every source the task sessionID gave, from every
// repository's memory (its pipeline was deleted: the quotes can no longer
// be checked), settles what is left and removes memories left with none.
// It returns how many sources it removed.
func DropPipeline(workspace, sessionID string) (int, error) {
	if strings.TrimSpace(sessionID) == "" {
		return 0, nil
	}
	removed := 0
	err := WithMemoryLock(workspace, func() error {
		s, err := loadStore(workspace)
		if err != nil {
			return err
		}
		now := time.Now()
		for key, f := range s.files {
			if key == DeveloperKey {
				continue
			}
			kept := f.Memories[:0]
			for _, m := range f.Memories {
				sources := m.Sources[:0]
				for _, src := range m.Sources {
					if src.Tool == ToolTARS && src.SessionID == sessionID && src.TaskRemovedAt == nil {
						removed++
						s.dirty[key] = true
						continue
					}
					sources = append(sources, src)
				}
				m.Sources = sources
				if len(m.Sources) == 0 {
					continue
				}
				if m.TextTool == ToolTARS {
					settleInternal(&m, 0, now)
				}
				kept = append(kept, m)
			}
			f.Memories = kept
		}
		return s.save()
	})
	return removed, err
}

// MarkTaskRemoved records that session retention removed task sessionID
// at: its sources keep their quotes and stay, and no later drop of the
// task takes them (a person deleting or correcting a task still does,
// through DropPipeline and RecordPipeline). Nothing is written, not even
// the lock, when no memory names the task.
func MarkTaskRemoved(workspace, sessionID string, at time.Time) (int, error) {
	tasks, err := InternalTasks(workspace)
	if err != nil || !slices.Contains(tasks, sessionID) {
		return 0, err
	}
	marked := 0
	err = WithMemoryLock(workspace, func() error {
		s, err := loadStore(workspace)
		if err != nil {
			return err
		}
		for key, f := range s.files {
			for i := range f.Memories {
				for j := range f.Memories[i].Sources {
					src := &f.Memories[i].Sources[j]
					if src.Tool != ToolTARS || src.SessionID != sessionID || src.TaskRemovedAt != nil {
						continue
					}
					when := at.UTC()
					src.TaskRemovedAt = &when
					marked++
					s.dirty[key] = true
				}
			}
		}
		return s.save()
	})
	return marked, err
}

// InternalTasks lists the tasks (pipeline sessions) behind any internal
// source in a repository's memory, sorted; a task retention removed is
// not one of them (MarkTaskRemoved).
func InternalTasks(workspace string) ([]string, error) {
	keys, err := memoryKeys(workspace)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, key := range keys {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return nil, err
		}
		for _, m := range f.Memories {
			for _, s := range m.Sources {
				if s.Tool == ToolTARS && s.SessionID != "" && s.TaskRemovedAt == nil && !seen[s.SessionID] {
					seen[s.SessionID] = true
					out = append(out, s.SessionID)
				}
			}
		}
	}
	sort.Strings(out)
	return out, nil
}
