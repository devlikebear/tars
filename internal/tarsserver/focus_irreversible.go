package tarsserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
)

// Irreversible actions, server side (focuspipeline/irreversible.go,
// docs/decisions/focus-first-autonomy.md phase 1b, C1).
//
// On a pipeline in goal mode with critical stops, each turn is guarded in
// three layers, none of which asks a model:
//
//  1. Claude Code deny rules (focuspipeline.IrreversibleDenyRules plus the
//     person's focus.critical.extra_commands) ride on the turn like the
//     easy-mode publish guard. A refused command is found in the turn's
//     tool records afterwards and holds goal mode at C1.
//  2. git runs TARS's own hooks for the turn in the session's worktree
//     only: its worktree-scoped config points core.hooksPath at the
//     session's hook folder while the turn runs (focusprobe.
//     ArmWorktreeHooks; extensions.worktreeConfig is turned on when it is
//     off, the one setting shared with other worktrees), and every turn's
//     end takes it out again. Nothing goes through the turn's environment,
//     so a repository a test makes in a temporary folder never runs the
//     hook, and unsetting a variable does not turn it off. A pre-push hook
//     refuses deleting a remote branch, pushing the default branch and
//     rewriting a branch other than the one checked out, and leaves a mark
//     the after-turn check turns into C1 — only when the push came from the
//     session's worktree or went to one of its remotes. It works for any
//     command that pushes, however it is spelled, and chains to the
//     repository's own hooks.
//  3. The PR poller checks a moved head after the fact: when the old head
//     is not an ancestor of the new one and the hook did not see that
//     rewrite (a push from elsewhere), goal mode holds at C1.
//
// A guardrail, not a security boundary: the agent is the same macOS user,
// can unset the environment, call git with its own config or reach the
// remote by other means. The deny rules bind claude-code-cli only; native
// providers' exec tool runs without them (git there still runs the hooks).

// focusTurnGuard is what one turn of a guarded pipeline carries. There is
// no environment: the hooks are armed in the worktree's config, and an
// environment would reach every command of the turn.
type focusTurnGuard struct {
	deny []string
}

// focusIrreversibleGuarded reports whether p's turns are guarded.
func focusIrreversibleGuarded(p focuspipeline.Pipeline) bool {
	return p.CriticalStops && p.GoalActive()
}

// pushMarksDir is where a session's pre-push hook leaves its marks. The
// folder is named by a hash of the session id, so no text a request
// carries ever becomes part of a path.
func (d *focusDriver) pushMarksDir(sessionID string) string {
	shared := d.sharedDir()
	if shared == "" || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.Join(shared, "focus-push", hex.EncodeToString(sum[:12]))
}

// irreversibleGuard is the guard for a turn about to run on sessionID in
// cwd: none unless the session's pipeline is in goal mode with critical
// stops. A one-time allowance the person gave is used up here.
func (d *focusDriver) irreversibleGuard(ctx context.Context, sessionID, cwd string) focusTurnGuard {
	if d == nil {
		return focusTurnGuard{}
	}
	store := focusStoreFor(d.sessions)
	if store == nil {
		return focusTurnGuard{}
	}
	p, ok, err := store.Get(sessionID)
	if err != nil || !ok {
		return focusTurnGuard{}
	}
	if !focusIrreversibleGuarded(p) {
		// A guard a crashed turn left armed does not outlive goal mode.
		d.disarmHooks(ctx, sessionID, cwd)
		return focusTurnGuard{}
	}
	allow := p.AllowOnce
	if allow != nil {
		if _, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			return focuspipeline.SetAllowOnce(p, nil), nil
		}); err != nil {
			d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: use up the one-time allowance")
		}
	}
	d.mu.Lock()
	if d.turnAllowed == nil {
		d.turnAllowed = map[string]focuspipeline.AllowOnce{}
	}
	if allow != nil {
		d.turnAllowed[sessionID] = *allow
	} else {
		delete(d.turnAllowed, sessionID)
	}
	d.mu.Unlock()

	g := focusTurnGuard{deny: focuspipeline.IrreversibleDenyRules(d.irreversibleExtra)}
	push := ""
	if allow != nil {
		g.deny = focuspipeline.WithoutRule(g.deny, allow.Rule)
		push = allow.Push
	}
	d.armHooks(ctx, sessionID, cwd, push)
	d.recordStartHeads(ctx, sessionID, cwd)
	return g
}

// sessionHooksDir is the folder of one session's hook scripts, named like
// its marks folder.
func (d *focusDriver) sessionHooksDir(sessionID string) string {
	shared := d.sharedDir()
	if shared == "" || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.Join(shared, "focus-hooks", hex.EncodeToString(sum[:12]))
}

// armHooks turns TARS's git hooks on for one turn in the session's own
// worktree (its worktree-scoped config, never the turn's environment), or
// does nothing when they cannot be (no server binary, no workspace, not a
// repository).
func (d *focusDriver) armHooks(ctx context.Context, sessionID, cwd, allow string) {
	if d.hookBin == nil || strings.TrimSpace(cwd) == "" {
		return
	}
	bin, err := d.hookBin()
	marks := d.pushMarksDir(sessionID)
	hooks := d.sessionHooksDir(sessionID)
	if err != nil || bin == "" || marks == "" || hooks == "" {
		return
	}
	if err := os.MkdirAll(marks, 0o700); err != nil {
		return
	}
	// The repository's own hooks, as git finds them without TARS's (a
	// setting left armed is taken out first): they still run, after
	// TARS's check.
	d.disarmHooks(ctx, sessionID, cwd)
	// Never another session's TARS hooks (two tasks in one checkout).
	chain := focusprobe.ChainHooksDir(ctx, cwd, filepath.Dir(hooks))
	if chain == "" {
		return // not a repository: nothing can push from here
	}
	if _, err := focusprobe.InstallSessionHooks(hooks, focusprobe.HookSettings{Bin: bin, Chain: chain, Marks: marks, Allow: allow}); err != nil {
		d.logger.Warn().Err(err).Msg("focus: install git hooks")
		return
	}
	if err := focusprobe.ArmWorktreeHooks(ctx, cwd, hooks); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: arm git hooks")
		return
	}
	d.mu.Lock()
	if d.turnArmed == nil {
		d.turnArmed = map[string]string{}
	}
	d.turnArmed[sessionID] = cwd
	d.mu.Unlock()
}

// disarmHooks takes the session's hooks out of dir's worktree config.
func (d *focusDriver) disarmHooks(ctx context.Context, sessionID, dir string) {
	hooks := d.sessionHooksDir(sessionID)
	if hooks == "" || strings.TrimSpace(dir) == "" {
		return
	}
	if err := focusprobe.DisarmWorktreeHooks(ctx, dir, hooks); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: disarm git hooks")
	}
}

// sessionRefusals keeps the refusals a push of this session made: from its
// worktree, or to one of that worktree's remotes. Any other (a repository
// a test made in a temporary folder) is not the task's push.
func (d *focusDriver) sessionRefusals(ctx context.Context, sessionID, dir string, refused []focusprobe.PushMark) []focusprobe.PushMark {
	if len(refused) == 0 {
		return nil
	}
	if dir == "" {
		dir = d.sessionDir(sessionID)
	}
	top := focusprobe.RepoTopLevel(ctx, dir)
	urls := focusprobe.RemoteURLs(ctx, dir)
	kept := refused[:0]
	for _, m := range refused {
		if focusprobe.MarkFromSession(m, top, urls) {
			kept = append(kept, m)
			continue
		}
		d.logger.Info().Str("session_id", sessionID).Str("ref", m.Ref).Str("kind", m.Kind).Msg("focus: ignored a refused push from another repository")
		d.noteNotRaised(sessionID, map[string]string{"ref": m.Ref, "kind": m.Kind, "at": m.At.UTC().Format(time.RFC3339)}, focuspipeline.NotRaisedForeignPush, "")
	}
	return kept
}

// irreversibleAfterTurn looks at what a guarded turn did and holds goal
// mode at C1 when it tried something irreversible: a command the deny
// rules refused (or one that ran), or a push the hook refused.
func (d *focusDriver) irreversibleAfterTurn(sessionID string, calls []ToolCallRecord) {
	if d == nil {
		return
	}
	d.mu.Lock()
	allowed := d.turnAllowed[sessionID]
	delete(d.turnAllowed, sessionID)
	armed := d.turnArmed[sessionID]
	delete(d.turnArmed, sessionID)
	startHeads := d.turnHeads[sessionID]
	delete(d.turnHeads, sessionID)
	d.mu.Unlock()
	// Every turn's end takes the hooks out again: between turns (the
	// server's verify commands, a person at the desk) git runs as it would
	// without TARS.
	ctx := context.Background()
	if armed != "" {
		d.disarmHooks(ctx, sessionID, armed)
	}
	store := focusStoreFor(d.sessions)
	if store == nil {
		return
	}
	p, ok, err := store.Get(sessionID)
	if err != nil || !ok {
		return
	}
	refused := d.sessionRefusals(ctx, sessionID, armed, focusprobe.TakePushRefusals(d.pushMarksDir(sessionID)))
	if !focusIrreversibleGuarded(p) || p.GoalHeld() {
		return
	}
	if len(refused) > 0 {
		r := refused[0]
		if r.Kind == focuspipeline.PushSecret {
			d.secretPushRefused(sessionID, p, r)
			return
		}
		d.holdGoal(sessionID, focuspipeline.IrreversibleCritical(p, focuspipeline.IrreversiblePushRefused, r.Ref, r.Kind))
		return
	}
	pc := d.pushContext(ctx, sessionID, armed)
	for _, call := range calls {
		command, ok := focusShellCommand(call)
		if !ok {
			continue
		}
		hit, found := focuspipeline.IrreversibleMatchIn(command, d.irreversibleExtra, pc(command))
		rule := hit.Rule
		if !found || (allowed.Rule != "" && rule == allowed.Rule) {
			continue
		}
		reason := focuspipeline.IrreversibleRan
		if call.upstream && call.ToolIsError && focusDeniedResult(call.ToolResult) {
			reason = focuspipeline.IrreversibleRefused
		}
		fingerprint := ""
		if reason == focuspipeline.IrreversibleRan && len(hit.Pushes) > 0 {
			var stands bool
			rule, fingerprint, stands = d.confirmPushes(ctx, sessionID, armed, startHeads, p, hit, command)
			if !stands {
				continue
			}
		}
		if _, held := d.holdGoal(sessionID, focuspipeline.IrreversibleCritical(p, reason, command, rule)); held && fingerprint != "" {
			d.markCriticalSeen(sessionID, fingerprint)
		}
		return
	}
}

// confirmPushes checks every irreversible push of a command that ran,
// in order, against the facts. The stop stands (with the rule it stands
// on) at the first push the facts do not clear: a force, delete, mirror or
// --no-verify push (no fact clears those), or a push to the default branch
// whose remote head moved or could not be read. When every push is
// cleared, each gets its `critical stop not raised` notice, and the stop
// still stands on a non-push rule the command falls under. fingerprint is
// set for a stop that stands on read facts, so the same facts raise it
// once.
func (d *focusDriver) confirmPushes(ctx context.Context, sessionID, armed string, start map[string]map[string]string, p focuspipeline.Pipeline, hit focuspipeline.IrreversibleHit, command string) (rule, fingerprint string, stands bool) {
	var cleared []map[string]string
	for _, push := range hit.Pushes {
		if push.Kind != focuspipeline.PushKindDefaultBranch {
			return focuspipeline.PushRule(push), "", true
		}
		facts, outcome := d.confirmDefaultPush(ctx, sessionID, armed, start, push)
		switch outcome {
		case pushUnmoved:
			cleared = append(cleared, facts)
			continue
		case pushMoved:
			fingerprint = focuspipeline.CriticalFingerprint(focuspipeline.IrreversibleRan, facts)
			if focuspipeline.CriticalFactsSeen(p, fingerprint) {
				d.logger.Info().Str("session_id", sessionID).Msg("focus: irreversible stop for the same facts was already raised")
				return "", "", false
			}
		}
		return focuspipeline.PushRule(push), fingerprint, true
	}
	for _, facts := range cleared {
		d.noteNotRaised(sessionID, facts, focuspipeline.NotRaisedDefaultUnmoved, command)
	}
	if hit.Other != "" {
		return hit.Other, "", true
	}
	return "", "", false
}

// pushContext builds, lazily, what a `git push` in a command is read
// against: the branch the session's checkout is on and the default branch
// names of its remotes. Nothing is run for a command that has no push.
func (d *focusDriver) pushContext(ctx context.Context, sessionID, armed string) func(command string) focuspipeline.PushContext {
	var (
		built bool
		pc    focuspipeline.PushContext
	)
	return func(command string) focuspipeline.PushContext {
		if !strings.Contains(command, "push") {
			return focuspipeline.PushContext{}
		}
		if !built {
			built = true
			if dir := d.guardDir(sessionID, armed); dir != "" {
				pc.Current = focusprobe.CurrentBranch(ctx, dir)
				for _, remote := range focusRemotes(ctx, dir) {
					for _, name := range focusprobe.DefaultBranchNames(ctx, dir, remote) {
						if !slices.Contains(pc.Defaults, name) {
							pc.Defaults = append(pc.Defaults, name)
						}
					}
				}
			}
		}
		return pc
	}
}

// guardDir is the folder a guarded turn ran in.
func (d *focusDriver) guardDir(sessionID, armed string) string {
	if strings.TrimSpace(armed) != "" {
		return armed
	}
	return d.sessionDir(sessionID)
}

// maxGuardedRemotes bounds the remotes whose default branch is read at a
// turn's start: each read reaches the network.
const maxGuardedRemotes = 3

func focusRemotes(ctx context.Context, dir string) []string {
	names := focusprobe.RemoteNames(ctx, dir)
	if len(names) > maxGuardedRemotes {
		names = names[:maxGuardedRemotes]
	}
	return names
}

// recordStartHeads remembers where each remote's default branch points as a
// guarded turn starts. A remote that cannot be read is left out: a push to
// it is then confirmed by nothing and stops as before.
func (d *focusDriver) recordStartHeads(ctx context.Context, sessionID, cwd string) {
	dir := d.guardDir(sessionID, cwd)
	d.mu.Lock()
	delete(d.turnHeads, sessionID)
	d.mu.Unlock()
	if dir == "" {
		return
	}
	heads := map[string]map[string]string{}
	for _, remote := range focusRemotes(ctx, dir) {
		got, err := focusprobe.RemoteBranchHeads(ctx, dir, remote, focusprobe.DefaultBranchNames(ctx, dir, remote))
		if err != nil {
			d.logger.Info().Str("session_id", sessionID).Msg("focus: could not read the remote's default branch at the turn start")
			continue
		}
		heads[remote] = got
	}
	if len(heads) == 0 {
		return
	}
	d.mu.Lock()
	if d.turnHeads == nil {
		d.turnHeads = map[string]map[string]map[string]string{}
	}
	d.turnHeads[sessionID] = heads
	d.mu.Unlock()
}

// Outcomes of confirming a push to the default branch from facts.
const (
	pushUnknown = iota // the facts could not be read: stop as before
	pushUnmoved        // the remote's default branch is where the turn found it
	pushMoved          // it moved
)

// confirmDefaultPush compares the remote default branch's head now with the
// one recorded as the turn started. facts are what was compared.
func (d *focusDriver) confirmDefaultPush(ctx context.Context, sessionID, armed string, start map[string]map[string]string, hit focuspipeline.PushHit) (map[string]string, int) {
	remote := strings.TrimSpace(hit.Push.Remote)
	if remote == "" {
		remote = "origin"
	}
	facts := map[string]string{"remote": remote, "branch": hit.Branch}
	before, recorded := start[remote][hit.Branch]
	if !recorded {
		return facts, pushUnknown
	}
	dir := d.guardDir(sessionID, armed)
	if dir == "" {
		return facts, pushUnknown
	}
	now, err := focusprobe.RemoteBranchHeads(ctx, dir, remote, []string{hit.Branch})
	if err != nil {
		return facts, pushUnknown
	}
	facts["head_before"], facts["head_after"] = shortOID(before), shortOID(now[hit.Branch])
	if before == now[hit.Branch] {
		return facts, pushUnmoved
	}
	return facts, pushMoved
}

// noteNotRaised records, once per set of facts, that a critical stop was
// checked and not raised, and logs it.
func (d *focusDriver) noteNotRaised(sessionID string, facts map[string]string, reason, command string) {
	d.logger.Info().Str("session_id", sessionID).Str("reason", reason).Interface("facts", facts).Msg("focus: critical stop not raised, the facts do not bear it out")
	store := focusStoreFor(d.sessions)
	if store == nil {
		return
	}
	fp := focuspipeline.CriticalFingerprint(reason, facts)
	if _, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.NoteCriticalNotRaised(p, fp, reason, command, facts, d.now()), nil
	}); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: record that a critical stop was not raised")
	}
}

// markCriticalSeen records a raised stop's facts so the same ones do not
// raise it again.
func (d *focusDriver) markCriticalSeen(sessionID, fingerprint string) {
	store := focusStoreFor(d.sessions)
	if store == nil {
		return
	}
	if _, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.MarkCriticalFactsSeen(p, fingerprint), nil
	}); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: remember a raised critical stop")
	}
}

// focusShellCommand is the command line of a shell tool call: Claude
// Code's Bash, or TARS's own exec.
func focusShellCommand(call ToolCallRecord) (string, bool) {
	switch call.ToolName {
	case "Bash", "exec":
	default:
		return "", false
	}
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(call.ToolArgs), &args); err != nil {
		return "", false
	}
	command := strings.TrimSpace(args.Command)
	return command, command != ""
}

// focusDeniedResult reports whether a tool result is Claude Code refusing
// the call by a permission rule.
func focusDeniedResult(result string) bool {
	lower := strings.ToLower(result)
	return strings.Contains(lower, "denied") || strings.Contains(lower, "permission")
}

// irreversibleProbe checks a PR head the poller saw move: a head whose old
// commit is not an ancestor of the new one was rewritten, and unless the
// task's own hook saw it (a --force-with-lease of the task's branch) goal
// mode holds at C1. An unknown answer (the old commit is not here) is no
// stop.
func (d *focusDriver) irreversibleProbe(ctx context.Context, sessionID string, prev focuspipeline.Pipeline, probe focuspipeline.PRProbe) {
	if d == nil || prev.PR == nil || !focusIrreversibleGuarded(prev) || prev.GoalHeld() {
		return
	}
	old, head := prev.PR.HeadOID, probe.HeadOID
	if old == "" || head == "" || old == head || probe.State != focuspipeline.PRStateOpen {
		return
	}
	if focusprobe.PushRewriteSeen(d.pushMarksDir(sessionID), head) {
		return
	}
	dir := d.sessionDir(sessionID)
	if dir == "" {
		return
	}
	ancestor, known := focusprobe.IsAncestor(ctx, dir, old, head)
	if !known || ancestor {
		return
	}
	command := shortOID(old) + ".." + shortOID(head)
	d.holdGoal(sessionID, focuspipeline.IrreversibleCritical(prev, focuspipeline.IrreversibleForcePushed, command, ""))
}

func shortOID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// irreversibleAnswer applies "allow once" or "don't, keep going" to a C1
// stop: the allowance (if any) is stored for the next turn, the stop is
// released and a turn tells the agent what the person decided.
func (d *focusDriver) irreversibleAnswer(sessionID string, c focuspipeline.Critical, action, role string) (focuspipeline.Pipeline, focuspipeline.Action, error) {
	store := focusStoreFor(d.sessions)
	allowOnce := action == focuspipeline.CriticalAllowOnce
	p, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if allowOnce {
			p = focuspipeline.SetAllowOnce(p, focuspipeline.AllowOnceFor(c, d.now()))
		}
		return p, nil
	})
	if err != nil {
		return p, focuspipeline.Action{}, err
	}
	if released, ok := d.releaseCritical(sessionID, action); ok {
		p = released
	}
	act := focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: focuspipeline.IrreversibleGoOnPrompt(c, allowOnce)}
	d.start(sessionID, act, role)
	return p, act, nil
}

// focusHookBin is the running server's own binary, which git's hooks call
// back into as `tars focus pre-push`.
func focusHookBin() (string, error) { return os.Executable() }
