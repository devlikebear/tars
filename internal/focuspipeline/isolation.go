package focuspipeline

import "time"

// Isolation sources (Pipeline.Isolation, the creation response's
// isolation): who chose whether the pipeline's session works in its own
// worktree. IsolationAuto is the server's decision for a request that left
// isolate out (IsolationFor); IsolationExplicit is the request's own true
// or false.
const (
	IsolationAuto     = "auto"
	IsolationExplicit = "explicit"
)

// IsolationFacts are what the server knows about a create request when it
// decides isolation: the request's isolate (nil = left out), whether the
// folder is inside a git repository, whether the template has a pr stage,
// whether it is a release pipeline, and whether it is an easy-mode project
// that stays in its folder.
type IsolationFacts struct {
	Explicit     *bool
	InRepo       bool
	HasPR        bool
	Release      bool
	StayInFolder bool
}

// IsolationFor decides whether a new pipeline's session works in its own
// worktree, and who decided it. An explicit true or false is honoured as
// it is (a true outside a repository is refused later, by the session
// create). A request that left isolate out is isolated only when its folder
// is in a git repository and its template opens a pull request: such a
// task pushes a branch, and working in the person's own checkout would put
// its edits beside theirs (and push from whatever branch they are on).
// Release pipelines and easy-mode projects keep their own rule — release
// ships what the checkout has; an easy project is its own folder — so they
// are not isolated unless the request asks.
func IsolationFor(f IsolationFacts) (isolate bool, source string) {
	if f.Explicit != nil {
		return *f.Explicit, IsolationExplicit
	}
	if f.Release || f.StayInFolder {
		return false, IsolationAuto
	}
	return f.InRepo && f.HasPR, IsolationAuto
}

// HasPRStage reports whether the template opens a pull request (a stage
// with the fixed pr id).
func (t Template) HasPRStage() bool {
	for _, s := range t.Stages {
		if s.ID == StagePR {
			return true
		}
	}
	return false
}

// NoticeWorkingInFolder is the notice card left on a pipeline that was
// explicitly told not to isolate, runs in goal mode and opens a pull
// request, while its folder is on the repository's default branch or has
// uncommitted changes: its edits land beside the person's, and its PR
// stage would push from that branch. Facts only; creation is not refused.
const NoticeWorkingInFolder = "working in the folder directly"

// FolderState is what git says about a folder a pipeline works in
// directly: its branch, the repository's default branch ("" when it could
// not be told) and how many files have uncommitted changes.
type FolderState struct {
	Branch        string `json:"branch,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	Dirty         int    `json:"dirty_files"`
}

// OnDefault reports whether the folder is on the repository's default
// branch. An unknown branch or default is not on it.
func (s FolderState) OnDefault() bool {
	return s.Branch != "" && s.DefaultBranch != "" && s.Branch == s.DefaultBranch
}

// InFolderNoticeDue reports whether a new pipeline needs the
// NoticeWorkingInFolder card: not isolated by an explicit choice, goal mode
// (from the start or after the plan), a pr stage, and a folder on the
// default branch or with uncommitted changes.
func InFolderNoticeDue(isolate bool, source string, goalMode, hasPR bool, s FolderState) bool {
	if isolate || source != IsolationExplicit || !goalMode || !hasPR {
		return false
	}
	return s.OnDefault() || s.Dirty > 0
}

// AddInFolderNotice leaves the NoticeWorkingInFolder card with the
// folder's facts.
func AddInFolderNotice(p Pipeline, s FolderState, now time.Time) Pipeline {
	payload := struct {
		FolderState
		OnDefault bool `json:"on_default"`
	}{s, s.OnDefault()}
	p.addCard(CardNotice, 0, NoticeWorkingInFolder, payload, now)
	return p
}
