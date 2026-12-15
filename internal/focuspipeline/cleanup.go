package focuspipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Archiving or deleting a focus task (focus_task_cleanup.go) also takes
// away what the task left on disk and on the remote: its worktree, the
// branches it made, its temporary folders and its artifacts. What is taken
// away is decided here, from facts the server read, and shown to the
// person (or the model, through the focus_tasks tool) as a plan before
// anything happens. The plan carries a token; acting needs that token, so
// nothing is removed that was not shown. No model decides any of it.

// Cleanup actions.
const (
	CleanupArchive = "archive"
	CleanupDelete  = "delete"
)

// Cleanup item kinds.
const (
	CleanupWorktree     = "worktree"
	CleanupLocalBranch  = "local_branch"
	CleanupRemoteBranch = "remote_branch"
	CleanupTempDir      = "temp_dir"
	CleanupArtifacts    = "artifacts"
)

// Cleanup warning codes.
const (
	// WarnStillWorking: a turn runs, goal mode is on, or the pipeline is
	// active or waits at a gate. Acting stops it first, and needs force.
	WarnStillWorking = "still_working"
	// WarnUncommitted: the worktree has changes no commit holds; removing
	// it loses them.
	WarnUncommitted = "uncommitted_changes"
	// WarnUnpushed: a branch has commits no remote has; deleting it loses
	// them.
	WarnUnpushed = "unpushed_commits"
	// WarnPROpen: the pull request is open, so its remote branch is kept
	// (deleting it would close the PR).
	WarnPROpen = "pr_open"
	// WarnRemoteUnknown: whether the remote branch exists could not be read.
	WarnRemoteUnknown = "remote_unknown"
)

// CleanupBranchFact is what the server read about one branch the task may
// own.
type CleanupBranchFact struct {
	Name string `json:"name"`
	// Exists: the branch is in the local repository.
	Exists bool `json:"exists"`
	// CheckedOut: a checkout outside the task's worktree has it checked
	// out, so it cannot be deleted.
	CheckedOut bool `json:"checked_out,omitempty"`
	// Unpushed is how many of its commits no remote has.
	Unpushed int `json:"unpushed,omitempty"`
}

// CleanupRemoteFact is the remote branch of the task's pull request.
type CleanupRemoteFact struct {
	Remote string `json:"remote"`
	Name   string `json:"name"`
	// Known is false when the remote could not be asked.
	Known  bool `json:"known"`
	Exists bool `json:"exists"`
}

// CleanupDirFact is a folder the task left.
type CleanupDirFact struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Files int    `json:"files,omitempty"`
	Bytes int64  `json:"bytes,omitempty"`
}

// CleanupFacts is everything the plan is made from.
type CleanupFacts struct {
	Action string `json:"action"`
	// Phase is focusListPhase's word: active, blocked, stopped, finished.
	Phase       string `json:"phase"`
	TurnRunning bool   `json:"turn_running,omitempty"`
	GoalMode    bool   `json:"goal_mode,omitempty"`
	// Repo is the main checkout's top level ("" when unknown: no branch is
	// touched then).
	Repo string `json:"repo,omitempty"`
	// DefaultBranch is the repository's default branch; Protected adds
	// names never deleted (main, master and the like).
	DefaultBranch string `json:"default_branch,omitempty"`
	// Worktree is the task's worktree while it has one; Dirty counts its
	// uncommitted files.
	Worktree *CleanupDirFact `json:"worktree,omitempty"`
	Dirty    int             `json:"dirty,omitempty"`
	// WorktreeBranch is the branch the worktree is on.
	WorktreeBranch string `json:"worktree_branch,omitempty"`
	// Branches are the local branches the task owns: its session branch and
	// its PR's head.
	Branches []CleanupBranchFact `json:"branches,omitempty"`
	// Remote is its PR's head branch on the remote.
	Remote   *CleanupRemoteFact `json:"remote,omitempty"`
	PRNumber int                `json:"pr_number,omitempty"`
	PRState  string             `json:"pr_state,omitempty"`
	// SharedBranches are branch names another live task also uses.
	SharedBranches []string `json:"shared_branches,omitempty"`
	// Dirs are temporary folders and the artifacts folder.
	Dirs []CleanupDirFact `json:"dirs,omitempty"`
}

// CleanupItem is one thing the plan removes, or would have and does not
// (Skip says why).
type CleanupItem struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Detail is a short fact for the person: files, size, commits.
	Detail string `json:"detail,omitempty"`
	// Skip is why the item is not removed ("" = it is).
	Skip string `json:"skip,omitempty"`
}

// CleanupWarning is something the person should know before acting.
type CleanupWarning struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// CleanupPlan is what archiving or deleting a task does.
type CleanupPlan struct {
	Action   string           `json:"action"`
	Items    []CleanupItem    `json:"items"`
	Warnings []CleanupWarning `json:"warnings,omitempty"`
	// NeedsForce: the task is still working; acting stops it, and the
	// request must say force.
	NeedsForce bool `json:"needs_force,omitempty"`
	// Token names this plan; acting needs it.
	Token string `json:"token"`
}

// protectedBranches are never deleted, whatever the facts say.
var protectedBranches = map[string]bool{
	"main": true, "master": true, "develop": true, "trunk": true, "HEAD": true,
}

// BranchProtected says a branch name is never deleted by a cleanup.
func BranchProtected(name, defaultBranch string) bool {
	name = strings.TrimSpace(name)
	if name == "" || protectedBranches[name] {
		return true
	}
	return defaultBranch != "" && name == strings.TrimSpace(defaultBranch)
}

// PlanCleanup makes the plan from the facts. Pure.
func PlanCleanup(f CleanupFacts) CleanupPlan {
	plan := CleanupPlan{Action: f.Action, Items: []CleanupItem{}}
	shared := map[string]bool{}
	for _, b := range f.SharedBranches {
		shared[b] = true
	}
	if f.TurnRunning || f.GoalMode || f.Phase == "active" || f.Phase == "blocked" {
		var why []string
		if f.TurnRunning {
			why = append(why, "a turn is running")
		}
		if f.GoalMode {
			why = append(why, "goal mode is on")
		}
		switch f.Phase {
		case "active":
			why = append(why, "the task is still in progress")
		case "blocked":
			why = append(why, "the task waits for an answer at a gate")
		}
		plan.NeedsForce = true
		plan.Warnings = append(plan.Warnings, CleanupWarning{Code: WarnStillWorking, Detail: strings.Join(why, "; ") + " — it will be stopped first"})
	}

	if f.Worktree != nil {
		item := CleanupItem{ID: "worktree", Kind: CleanupWorktree, Target: f.Worktree.Path}
		if f.Dirty > 0 {
			item.Detail = fmt.Sprintf("%d uncommitted file(s)", f.Dirty)
			plan.Warnings = append(plan.Warnings, CleanupWarning{Code: WarnUncommitted, Detail: fmt.Sprintf("the worktree has %d uncommitted file(s); they will be lost", f.Dirty)})
		}
		plan.Items = append(plan.Items, item)
	}

	seen := map[string]bool{}
	for _, b := range f.Branches {
		name := strings.TrimSpace(b.Name)
		if name == "" || seen[name] || !b.Exists {
			continue
		}
		seen[name] = true
		item := CleanupItem{ID: "local:" + name, Kind: CleanupLocalBranch, Target: name}
		switch {
		case f.Repo == "":
			item.Skip = "repository unknown"
		case BranchProtected(name, f.DefaultBranch):
			item.Skip = "protected branch"
		case shared[name]:
			item.Skip = "another task uses this branch"
		case b.CheckedOut:
			item.Skip = "checked out in another folder"
		}
		if b.Unpushed > 0 {
			item.Detail = fmt.Sprintf("%d unpushed commit(s)", b.Unpushed)
			if item.Skip == "" {
				plan.Warnings = append(plan.Warnings, CleanupWarning{Code: WarnUnpushed, Detail: fmt.Sprintf("branch %s has %d commit(s) no remote has; they will be lost", name, b.Unpushed)})
			}
		}
		plan.Items = append(plan.Items, item)
	}

	if r := f.Remote; r != nil && strings.TrimSpace(r.Name) != "" {
		name := strings.TrimSpace(r.Name)
		item := CleanupItem{ID: "remote:" + name, Kind: CleanupRemoteBranch, Target: r.Remote + "/" + name}
		add := true
		switch {
		case f.Repo == "":
			item.Skip = "repository unknown"
		case BranchProtected(name, f.DefaultBranch):
			item.Skip = "protected branch"
		case shared[name]:
			item.Skip = "another task uses this branch"
		case strings.EqualFold(f.PRState, "OPEN"):
			item.Skip = fmt.Sprintf("pull request #%d is open", f.PRNumber)
			plan.Warnings = append(plan.Warnings, CleanupWarning{Code: WarnPROpen, Detail: fmt.Sprintf("pull request #%d is still open; its remote branch is kept (close the PR first to remove it)", f.PRNumber)})
		case !r.Known:
			item.Skip = "the remote could not be read"
			plan.Warnings = append(plan.Warnings, CleanupWarning{Code: WarnRemoteUnknown, Detail: "whether " + item.Target + " exists could not be read; it is left alone"})
		case !r.Exists:
			add = false
		}
		if add {
			plan.Items = append(plan.Items, item)
		}
	}

	for _, d := range f.Dirs {
		if strings.TrimSpace(d.Path) == "" {
			continue
		}
		kind := CleanupTempDir
		if d.Kind == CleanupArtifacts {
			kind = CleanupArtifacts
		}
		item := CleanupItem{ID: kind + ":" + d.Path, Kind: kind, Target: d.Path}
		if d.Files > 0 || d.Bytes > 0 {
			item.Detail = fmt.Sprintf("%d file(s), %s", d.Files, humanBytes(d.Bytes))
		}
		plan.Items = append(plan.Items, item)
	}
	plan.Token = cleanupToken(plan)
	return plan
}

// cleanupToken hashes what the plan shows, so a plan that changed since it
// was shown is refused.
func cleanupToken(p CleanupPlan) string {
	shown := struct {
		Action   string           `json:"a"`
		Items    []CleanupItem    `json:"i"`
		Warnings []CleanupWarning `json:"w"`
		Force    bool             `json:"f"`
	}{p.Action, p.Items, p.Warnings, p.NeedsForce}
	raw, _ := json.Marshal(shown)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// CleanupSelected is the plan's items that act: not skipped by the facts
// and not left out by the request.
func CleanupSelected(p CleanupPlan, leaveOut []string) []CleanupItem {
	out := map[string]bool{}
	for _, id := range leaveOut {
		out[strings.TrimSpace(id)] = true
	}
	var items []CleanupItem
	for _, it := range p.Items {
		if it.Skip == "" && !out[it.ID] {
			items = append(items, it)
		}
	}
	// Worktree first (it holds the session branch), then branches, then
	// folders: the order the server removes them in.
	order := map[string]int{CleanupWorktree: 0, CleanupLocalBranch: 1, CleanupRemoteBranch: 2, CleanupTempDir: 3, CleanupArtifacts: 4}
	sort.SliceStable(items, func(i, j int) bool { return order[items[i].Kind] < order[items[j].Kind] })
	return items
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// Archive marks the pipeline archived: it leaves the focus board (listed
// again with ?archived=1) and nothing runs for it.
func Archive(p Pipeline, now time.Time) Pipeline {
	next := p.clone()
	at := now.UTC()
	next.ArchivedAt = &at
	next.UpdatedAt = at
	return next
}

// Unarchive puts an archived pipeline back on the board.
func Unarchive(p Pipeline, now time.Time) Pipeline {
	next := p.clone()
	next.ArchivedAt = nil
	next.UpdatedAt = now.UTC()
	return next
}

// Archived says the pipeline was archived.
func (p Pipeline) Archived() bool { return p.ArchivedAt != nil }
