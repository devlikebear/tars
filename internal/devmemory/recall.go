package devmemory

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Recall answers "why did we …?" from a repository's memory with Go alone
// (Focus v3 phase 3): the question's words are matched against the
// memories' text and what they are about; a person's own words that match
// are the reason, quoted with where they were written. When only a
// decision matches (a plan the model wrote, a note from a log), the answer
// says the decision is on record but no reason was written down — it
// never makes one up. No model is called.

// Recall answer kinds.
const (
	RecallReason       = "reason"
	RecallDecisionOnly = "decision_only"
	RecallNone         = "none"
)

// recallHits bounds the hits an answer carries.
const recallHits = 3

// RecallHit is one matching memory and the source it is answered from.
type RecallHit struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Text       string    `json:"text"`
	State      string    `json:"state"`
	Revalidate bool      `json:"revalidate,omitempty"`
	Quote      string    `json:"quote"`
	Origin     string    `json:"origin,omitempty"`
	Fact       string    `json:"fact,omitempty"`
	Tool       Tool      `json:"tool"`
	SessionID  string    `json:"session_id"`
	Task       string    `json:"task,omitempty"`
	Context    string    `json:"context,omitempty"`
	By         string    `json:"by,omitempty"`
	At         time.Time `json:"at"`
	score      int
}

// RecallAnswer is what Recall found.
type RecallAnswer struct {
	Kind string      `json:"kind"`
	Hits []RecallHit `json:"hits"`
}

// recallStop are question words that say nothing about the topic.
var recallStop = map[string]bool{
	"왜": true, "뭐": true, "무엇": true, "어떻게": true, "언제": true, "누가": true, "우리": true, "우리가": true, "내가": true, "그거": true, "그": true, "이": true, "저": true, "이유": true, "했지": true, "했어": true,
	"why": true, "what": true, "when": true, "how": true, "who": true, "did": true, "do": true, "does": true, "we": true, "i": true, "you": true,
	"the": true, "a": true, "an": true, "to": true, "of": true, "is": true, "was": true, "were": true, "it": true, "that": true, "this": true, "our": true,
}

// recallEndings are Korean particles and verb endings cut from a word's
// end, longest first.
var recallEndings = []string{
	"했을까", "했는지", "했던가", "되었지", "했었지", "에서는", "으로는",
	"했지", "했어", "했나", "했던", "했다", "하자", "하는", "됐지", "됐어", "인가", "인지", "이지", "에서", "으로", "까지", "부터",
	"했", "한", "할", "해", "을", "를", "이", "가", "은", "는", "의", "에", "로", "와", "과", "도", "만", "지",
}

// RecallTerms are the question's topic words: lower case, split on
// anything but letters and digits, question words dropped, one Korean
// particle or ending cut. Pure.
func RecallTerms(question string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(question), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if recallStop[w] {
			continue
		}
		for _, end := range recallEndings {
			if strings.HasSuffix(w, end) && utf8.RuneCountInString(w) > utf8.RuneCountInString(end) {
				w = strings.TrimSuffix(w, end)
				break
			}
		}
		if recallStop[w] || seen[w] || (isASCII(w) && len(w) < 2) {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// reasonFacts are the internal facts that carry a person's reason.
var reasonFacts = map[string]bool{
	FactApprovalNote: true, FactGateNote: true, FactReviewReason: true, FactAnswer: true, FactInstruction: true, FactDeveloperFinding: true,
}

// Recall answers question from root's memory (candidates included). A
// memory matches when its text, quotes and what its sources are about hold
// every topic word (at least two thirds of them for a long question).
func Recall(workspace, root, question string) (RecallAnswer, error) {
	terms := RecallTerms(question)
	if len(terms) == 0 || strings.TrimSpace(root) == "" {
		return RecallAnswer{Kind: RecallNone, Hits: []RecallHit{}}, nil
	}
	f, err := LoadMemory(workspace, RepoKey(root))
	if err != nil {
		return RecallAnswer{}, err
	}
	need := len(terms)
	if need > 2 {
		need = (2*len(terms) + 2) / 3
	}
	var reasons, decisions []RecallHit
	for _, m := range f.Memories {
		hay := strings.ToLower(m.Text)
		for _, s := range m.Sources {
			hay += "\n" + strings.ToLower(s.Quote+"\n"+s.Context)
		}
		score := 0
		for _, t := range terms {
			if strings.Contains(hay, t) {
				score++
			}
		}
		if score < need {
			continue
		}
		src := recallSource(m)
		hit := RecallHit{
			ID: m.ID, Kind: m.Kind, Text: m.Text, State: m.State, Revalidate: m.Revalidate, Quote: src.Quote, Origin: src.Origin,
			Fact: src.Fact, Tool: src.Tool, SessionID: src.SessionID, Task: src.Task, Context: src.Context, By: src.By, At: src.SessionEnd, score: score,
		}
		if src.Origin == OriginPerson && reasonFacts[src.Fact] {
			reasons = append(reasons, hit)
		} else {
			decisions = append(decisions, hit)
		}
	}
	order := func(hits []RecallHit) []RecallHit {
		sort.SliceStable(hits, func(i, j int) bool {
			if hits[i].score != hits[j].score {
				return hits[i].score > hits[j].score
			}
			if hits[i].Revalidate != hits[j].Revalidate {
				return !hits[i].Revalidate
			}
			return hits[i].At.After(hits[j].At)
		})
		if len(hits) > recallHits {
			hits = hits[:recallHits]
		}
		return hits
	}
	switch {
	case len(reasons) > 0:
		return RecallAnswer{Kind: RecallReason, Hits: order(reasons)}, nil
	case len(decisions) > 0:
		return RecallAnswer{Kind: RecallDecisionOnly, Hits: order(decisions)}, nil
	}
	return RecallAnswer{Kind: RecallNone, Hits: []RecallHit{}}, nil
}

// recallSource is the source a memory is answered from: a person's own
// words first, then the newest.
func recallSource(m Memory) MemorySource {
	best := -1
	for i, s := range m.Sources {
		switch {
		case best < 0:
			best = i
		case (s.Origin == OriginPerson) != (m.Sources[best].Origin == OriginPerson):
			if s.Origin == OriginPerson {
				best = i
			}
		case s.SessionEnd.After(m.Sources[best].SessionEnd):
			best = i
		}
	}
	if best < 0 {
		return MemorySource{}
	}
	return m.Sources[best]
}

// factWhere names where a person wrote a reason, per locale.
var factWhere = map[string][2]string{
	FactApprovalNote:     {"your approval note", "승인 메모"},
	FactGateNote:         {"your gate note", "게이트 메모"},
	FactReviewReason:     {"your note on the review decision", "리뷰 결정 메모"},
	FactAnswer:           {"your answer", "질문 답"},
	FactInstruction:      {"your instruction", "지시"},
	FactDeveloperFinding: {"your finding", "직접 남긴 지적"},
}

// RecallText is the answer as one or two plain sentences in locale ("ko"
// or English): the quote and its source, or that the reason is not
// recorded, or that nothing was found; a hit marked Revalidate adds that
// the code changed since. Pure.
func RecallText(a RecallAnswer, locale string) string {
	ko := strings.HasPrefix(strings.ToLower(locale), "ko")
	var b strings.Builder
	switch {
	case a.Kind == RecallReason && len(a.Hits) > 0:
		h := a.Hits[0]
		where := factWhere[h.Fact]
		if ko {
			fmt.Fprintf(&b, "%s에 “%s”라고 남겼어요.", where[1], h.Quote)
		} else {
			fmt.Fprintf(&b, "You wrote in %s: “%s”.", where[0], h.Quote)
		}
		if src := recallSourceLine(h, ko); src != "" {
			b.WriteString(" (" + src + ")")
		}
	case a.Kind == RecallDecisionOnly && len(a.Hits) > 0:
		h := a.Hits[0]
		if ko {
			fmt.Fprintf(&b, "“%s” — 결정은 확인되지만 이유는 기록되지 않았어요.", h.Text)
		} else {
			fmt.Fprintf(&b, "“%s” — the decision is on record, but no reason was written down.", h.Text)
		}
	default:
		if ko {
			return "관련된 기록을 찾지 못했어요."
		}
		return "Nothing on record answers that."
	}
	if a.Hits[0].Revalidate {
		if ko {
			b.WriteString(" 그 뒤로 관련 코드가 바뀌어 재검증이 필요해요.")
		} else {
			b.WriteString(" The code it was about has changed since: it needs checking again.")
		}
	}
	return b.String()
}

// recallSourceLine is "task · context · your note" for a person's words.
func recallSourceLine(h RecallHit, ko bool) string {
	var parts []string
	if h.Task != "" {
		parts = append(parts, h.Task)
	}
	if h.Context != "" && h.Fact != FactApprovalNote && h.Fact != FactGateNote {
		parts = append(parts, h.Context)
	} else if h.Context == "plan" {
		if ko {
			parts = append(parts, "계획")
		} else {
			parts = append(parts, "plan")
		}
	}
	if ko {
		parts = append(parts, "사용자 메모")
	} else {
		parts = append(parts, "your note")
	}
	return strings.Join(parts, " · ")
}
