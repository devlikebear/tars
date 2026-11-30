package tarsserver

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/prompt"
	"github.com/devlikebear/tars/internal/secrets"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

var resumableKinds = []string{"claude-code-cli", "antigravity-cli"}

// instructionsFixture is a switchFixture whose session works in a project
// folder, with the workspace files a real one has.
func instructionsFixture(t *testing.T) (*switchFixture, string) {
	t.Helper()
	f := newSwitchFixture(t)
	project := t.TempDir()
	if err := f.store.SetWorkDirs(f.sessID, []string{project}, project); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(f.root, "USER.md"), "user v1")
	f.write(filepath.Join(f.root, "IDENTITY.md"), "identity v1")
	return f, project
}

func (f *switchFixture) write(path, text string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *switchFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *switchFixture) setOverride(text string) { f.must(f.store.SetPromptOverride(f.sessID, text)) }

func (f *switchFixture) setGoal(text string) {
	f.t.Helper()
	var goal *session.SessionGoal
	if text != "" {
		goal = &session.SessionGoal{Description: text, Status: session.SessionGoalStatusActive, MaxAutoContinues: 1}
	}
	_, err := f.store.SetGoal(f.sessID, goal)
	f.must(err)
}

// block is the instruction block in a call's latest message, or "".
func (c standInCall) block() string {
	i := strings.LastIndex(c.transcript, instructionsOpen)
	if i < 0 {
		return ""
	}
	return c.transcript[i:]
}

func (f *switchFixture) wantBlock(call standInCall, has, lacks []string) {
	f.t.Helper()
	block := call.block()
	if block == "" || !strings.Contains(block, instructionsClose) {
		f.t.Fatalf("turn %d has no instruction block:\n%s", f.turns, call.transcript)
	}
	for _, want := range has {
		if !strings.Contains(block, want) {
			f.t.Fatalf("turn %d block is missing %q:\n%s", f.turns, want, block)
		}
	}
	for _, bad := range lacks {
		if strings.Contains(block, bad) {
			f.t.Fatalf("turn %d block should not have %q:\n%s", f.turns, bad, block)
		}
	}
}

func (f *switchFixture) wantNoBlock(call standInCall) {
	f.t.Helper()
	if block := call.block(); block != "" {
		f.t.Fatalf("turn %d sent a block nothing called for:\n%s", f.turns, block)
	}
}

// Each part, added, changed and removed on a resumed session of both CLIs.
func TestInstructions_AddChangeRemove(t *testing.T) {
	n := func(v int) *session.SessionStyleControl { return &session.SessionStyleControl{Directness: &v} }
	skill := func(project string) string { return filepath.Join(project, ".tars", "skills", "extra", "SKILL.md") }
	parts := []struct {
		name                string
		add, change, remove func(f *switchFixture, project string)
		added, changed      string // what the block says after each
		removed             string
		freshOnChange       bool
		freshOnRemove       bool
	}{
		{name: "override",
			add:    func(f *switchFixture, _ string) { f.setOverride("override v1") },
			change: func(f *switchFixture, _ string) { f.setOverride("override v2") },
			remove: func(f *switchFixture, _ string) { f.setOverride("") },
			added:  "override v1", changed: "override v2", freshOnRemove: true},
		{name: "goal",
			add:    func(f *switchFixture, _ string) { f.setGoal("goal v1") },
			change: func(f *switchFixture, _ string) { f.setGoal("goal v2") },
			remove: func(f *switchFixture, _ string) { f.setGoal("") },
			added:  "goal v1", changed: "goal v2", freshOnRemove: true},
		{name: "style",
			add:    func(f *switchFixture, _ string) { f.must(f.store.SetStyleControl(f.sessID, n(91))) },
			change: func(f *switchFixture, _ string) { f.must(f.store.SetStyleControl(f.sessID, n(12))) },
			remove: func(f *switchFixture, _ string) { f.must(f.store.SetStyleControl(f.sessID, nil)) },
			added:  "Directness 91/100", changed: "Directness 12/100", removed: "Directness 70/100"},
		{name: "mutation consent",
			add: func(f *switchFixture, _ string) {
				f.must(f.store.SetAutomationConsent(f.sessID, &session.SessionAutomationConsent{AutonomousMutations: true}))
			},
			remove: func(f *switchFixture, _ string) {
				f.must(f.store.SetAutomationConsent(f.sessID, &session.SessionAutomationConsent{}))
			},
			added: "mutation consent is enabled", freshOnRemove: true},
		{name: "critic",
			add: func(f *switchFixture, _ string) {
				_, err := f.store.SetCritic(f.sessID, &session.SessionCritic{Enabled: true, MaxIterations: 2})
				f.must(err)
			},
			change: func(f *switchFixture, _ string) {
				_, err := f.store.SetCritic(f.sessID, &session.SessionCritic{Enabled: true, MaxIterations: 3})
				f.must(err)
			},
			remove: func(f *switchFixture, _ string) { _, err := f.store.SetCritic(f.sessID, nil); f.must(err) },
			added:  "per plan transition: 2", changed: "per plan transition: 3", removed: "- " + instructionCritic},
		{name: "skills",
			add: func(f *switchFixture, project string) {
				f.write(skill(project), "---\nname: extra\ndescription: skill v1\n---\nbody")
			},
			change: func(f *switchFixture, project string) {
				f.write(skill(project), "---\nname: extra\ndescription: skill v2\n---\nbody")
			},
			remove: func(f *switchFixture, project string) { f.must(os.Remove(skill(project))) },
			added:  "skill v1", changed: "skill v2", removed: "- " + instructionSkills},
		{name: "USER.md",
			add:    func(f *switchFixture, _ string) { f.write(filepath.Join(f.root, "USER.md"), "user v2") },
			change: func(f *switchFixture, _ string) { f.write(filepath.Join(f.root, "USER.md"), "user v3") },
			// TARS writes its template again for a deleted file; an empty one
			// has no section.
			remove: func(f *switchFixture, _ string) { f.write(filepath.Join(f.root, "USER.md"), "") },
			added:  "user v2", changed: "user v3", removed: "- User"},
		{name: "working directories",
			add: func(f *switchFixture, project string) {
				f.must(f.store.SetWorkDirs(f.sessID, []string{project, f.root}, f.root))
			},
			change: func(f *switchFixture, project string) {
				f.must(f.store.SetWorkDirs(f.sessID, []string{project, f.root}, project))
			},
			added: "Current directory", changed: "Current directory"},
	}
	for _, kind := range resumableKinds {
		for _, part := range parts {
			t.Run(kind+"/"+part.name, func(t *testing.T) {
				f, project := instructionsFixture(t)
				p := &standInProvider{kind: kind}
				f.wantNoBlock(f.turn(p)) // a fresh start has the whole prompt
				f.wantNoBlock(f.turn(p)) // nothing changed

				check := func(what string, change func(*switchFixture, string), says string, fresh bool) {
					t.Helper()
					if change == nil {
						return
					}
					before := f.stored().UpstreamSessionID
					change(f, project)
					call := f.turn(p)
					if fresh {
						f.wantFresh(call, "question 1")
						f.wantNoBlock(call)
					} else {
						f.wantResume(call, before)
						f.wantBlock(call, []string{says}, []string{"identity v1"}) // only what changed
					}
					after := f.turn(p)
					if after.resumeID == "" {
						t.Fatalf("after %s: did not resume", what)
					}
					f.wantNoBlock(after) // sent once
				}
				check("add", part.add, part.added, false)
				check("change", part.change, part.changed, part.freshOnChange)
				check("remove", part.remove, part.removed, part.freshOnRemove)
			})
		}
	}
}

// A different identity is a different role: both CLIs start fresh.
func TestInstructions_RoleChangeStartsFresh(t *testing.T) {
	for _, kind := range resumableKinds {
		for name, change := range map[string]func(f *switchFixture, path string){
			"changed": func(f *switchFixture, path string) { f.write(path, "identity v2") },
			"removed": func(f *switchFixture, path string) { f.write(path, "") },
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				f, _ := instructionsFixture(t)
				p := &standInProvider{kind: kind}
				f.turn(p)
				change(f, filepath.Join(f.root, "IDENTITY.md"))
				call := f.turn(p)
				f.wantFresh(call, "question 1")
				f.wantNoBlock(call)
				f.wantResume(f.turn(p), kind+"-2")
			})
		}
	}
}

// The block goes last, after recall, so an old answer quoted there does not
// outrank it; it is never saved, and the clock or a goal's budget never
// makes one.
func TestInstructions_BlockIsLastAndNeverSaved(t *testing.T) {
	f, _ := instructionsFixture(t)
	p := &standInProvider{kind: "claude-code-cli"}
	f.setGoal("goal v1")
	f.turn(p)
	f.setOverride("the new rule")
	call := f.turn(p)
	f.wantBlock(call, []string{"the new rule", "recalled"}, nil)
	if strings.Index(call.transcript, "## Current Time") > strings.Index(call.transcript, instructionsOpen) {
		t.Fatalf("the block is not last:\n%s", call.transcript)
	}
	if !strings.HasSuffix(strings.TrimSpace(call.transcript), "</turn-context>") {
		t.Fatalf("the block is outside the hidden turn context:\n%s", call.transcript)
	}
	sess := f.stored()
	goal := *sess.Goal
	goal.AutoContinueCount++
	_, err := f.store.SetGoal(f.sessID, &goal)
	f.must(err)
	f.wantNoBlock(f.turn(p))
	messages, err := session.ReadMessages(f.store.TranscriptPath(f.sessID))
	f.must(err)
	for _, m := range messages {
		if strings.Contains(m.Content, instructionsOpen) || strings.Contains(m.Content, "the new rule") {
			t.Fatalf("saved in the transcript: %q", m.Content)
		}
	}
}

// A turn that does not succeed never counts as delivering its block, even
// when the instruction goes back to what was delivered before: the CLI may
// have read the block all the same.
func TestInstructions_NotDeliveredUntilTheTurnSucceeds(t *testing.T) {
	for _, kind := range resumableKinds {
		for name, cause := range chatFailures {
			for _, named := range []bool{true, false} {
				f, _ := instructionsFixture(t)
				p := &standInProvider{kind: kind}
				f.setOverride("version A")
				f.turn(p)
				fail := func(id string) error {
					if named {
						return &llm.UpstreamSessionError{SessionID: id, Err: cause}
					}
					return cause
				}

				f.setOverride("version B")
				p.fail = fail
				f.wantBlock(f.turn(p), []string{"version B"}, nil)
				p.fail = fail
				f.wantBlock(f.turn(p), []string{"version B"}, nil) // still owed
				f.restart(defaultChatToolingOptions())
				f.setOverride("version A")
				call := f.turn(p)
				f.wantResume(call, kind+"-1")
				f.wantBlock(call, []string{"version A"}, []string{"version B"})
				f.wantNoBlock(f.turn(p))

				// Failed, then removed: it must be gone.
				f.setOverride("version C")
				p.fail = fail
				f.turn(p)
				f.setOverride("")
				call = f.turn(p)
				f.wantFresh(call)
				f.wantNoBlock(call)
				if t.Failed() {
					t.Fatalf("%s, %s, named %v", kind, name, named)
				}
			}
		}
	}
}

// A fresh start that failed after the CLI saved its session is resumed, and
// is owed its instructions; what must be gone still starts fresh.
func TestInstructions_FailedFreshStart(t *testing.T) {
	for _, kind := range resumableKinds {
		named := func(id string) error { return &llm.UpstreamSessionError{SessionID: id, Err: errors.New("cut off")} }
		f, _ := instructionsFixture(t)
		p := &standInProvider{kind: kind, fail: named}
		f.setGoal("goal v1")
		f.turn(p)
		call := f.turn(p)
		f.wantResume(call, kind+"-1")
		f.wantBlock(call, []string{"goal v1", "identity v1"}, nil)
		f.wantNoBlock(f.turn(p))

		f, _ = instructionsFixture(t)
		p = &standInProvider{kind: kind, fail: named}
		f.setGoal("goal v1")
		f.turn(p)
		f.setGoal("")
		f.wantFresh(f.turn(p))

		f, _ = instructionsFixture(t)
		p = &standInProvider{kind: kind, fail: named}
		f.turn(p)
		f.write(filepath.Join(f.root, "IDENTITY.md"), "identity v2")
		f.wantFresh(f.turn(p))
	}
}

// A session resumed without a fingerprint (saved by an older TARS) gets
// everything once, and is told which optional parts are not set.
func TestInstructions_NoFingerprintYet(t *testing.T) {
	for _, kind := range resumableKinds {
		f, _ := instructionsFixture(t)
		p := &standInProvider{kind: kind}
		f.turn(p)
		f.must(f.store.SetUpstreamSession(f.sessID, kind, kind+"-1", nil))
		p.fail = func(string) error { return errors.New("boom") }
		f.turn(p) // a failed turn does not settle it
		call := f.turn(p)
		f.wantResume(call, kind+"-1")
		f.wantBlock(call, []string{
			"identity v1", "user v1", "Memory Tool Policy", "Response Formatting",
			"- " + instructionOverride, "- " + instructionGoal, "- " + instructionCritic,
		}, []string{"Current time:"})
		f.wantNoBlock(f.turn(p))
	}
}

func TestInstructions_FailedResumeSwitchAndRestart(t *testing.T) {
	for _, kind := range resumableKinds {
		f, _ := instructionsFixture(t)
		p, native := &standInProvider{kind: kind}, &standInProvider{kind: "anthropic"}
		f.turn(p)
		f.setOverride("version A")
		f.restart(defaultChatToolingOptions())
		f.wantBlock(f.turn(p), []string{"version A"}, nil)
		f.restart(defaultChatToolingOptions())
		f.wantNoBlock(f.turn(p))

		// The CLI lost the session and started another with the new prompt.
		f.setOverride("version B")
		p.lost = map[string]bool{kind + "-1": true}
		f.wantBlock(f.turn(p), []string{"version B"}, nil)
		call := f.turn(p)
		f.wantResume(call, kind+"-2")
		f.wantNoBlock(call)

		// A native provider always has the prompt; coming back starts fresh.
		f.setOverride("version C")
		f.wantNoBlock(f.turn(native))
		call = f.turn(p)
		f.wantFresh(call)
		f.wantNoBlock(call)
		call = f.turn(p)
		f.wantResume(call, kind+"-3")
		f.wantNoBlock(call)
	}
}

// A block's delivery never brings back a session dropped while it ran.
func TestInstructions_DeliveryKeepsADroppedSessionDropped(t *testing.T) {
	f, _ := instructionsFixture(t)
	p := &standInProvider{kind: "claude-code-cli"}
	f.turn(p)
	f.setOverride("version A")
	p.fail = func(string) error { return leaveUpstreamSession(f.store, f.sessID) } // succeeds
	f.wantBlock(f.turn(p), []string{"version A"}, nil)
	if sess := f.stored(); sess.UpstreamSessionID != "" || sess.UpstreamInstructions != nil {
		t.Fatalf("stored %q with %v", sess.UpstreamSessionID, sess.UpstreamInstructions)
	}
	f.wantFresh(f.turn(p))
}

// When a role change turns a resume into a fresh start, the hidden note about
// TARS's own message goes too: the transcript already has that message.
func TestInstructions_FreshStartDropsTheInitiativeNote(t *testing.T) {
	f, _ := instructionsFixture(t)
	p := &standInProvider{kind: "claude-code-cli"}
	f.turn(p)
	f.must(session.AppendMessage(f.store.TranscriptPath(f.sessID), session.Message{
		Role: "assistant", Content: "Welcome back!", Timestamp: time.Now(),
		Initiative: &session.MessageInitiative{Intent: "greet"},
	}))
	f.write(filepath.Join(f.root, "IDENTITY.md"), "identity v2")
	call := f.turn(p)
	f.wantFresh(call, "Welcome back!", "question 2")
	messages, err := session.ReadMessages(f.store.TranscriptPath(f.sessID))
	f.must(err)
	for _, text := range []string{call.transcript, messages[len(messages)-2].Content} {
		if strings.Contains(text, initiativeContextOpen) {
			t.Fatalf("the note was kept:\n%s", text)
		}
	}
}

// Two turns of an unchanged session a day apart have the same fingerprints
// and a block is never due, whatever the question recalls.
func TestInstructions_StableFromTurnToTurn(t *testing.T) {
	root := writePromptCacheWorkspace(t)
	build := func(query string) []instructionSection {
		t.Helper()
		details, err := prepareChatContextDetailsWithCache(root, "s", query, extensions.Snapshot{}, nil,
			newMemoryCache(time.Minute), memory.SemanticConfig{}, []string{root}, root, "smart")
		if err != nil {
			t.Fatal(err)
		}
		if got := instructionsPrompt(details.Instructions); got != details.SystemPrompt {
			t.Fatalf("the sections do not make up the system prompt:\n%q\n%q", got, details.SystemPrompt)
		}
		if strings.Contains(details.SystemPrompt, "Current time:") {
			t.Fatal("the clock is in the system prompt")
		}
		return details.Instructions
	}
	key := []byte("test key")
	stored := instructionFingerprints(key, build("what coffee do i prefer?"))
	later := build("something else entirely")
	plan := planInstructions(stored, later, instructionFingerprints(key, later))
	if plan.fresh || plan.block != "" || !maps.Equal(plan.pending, stored) {
		t.Fatalf("an unchanged prompt planned %+v", plan)
	}
}

// Text the redactor would touch never goes in a block, whole or in part: the
// session starts fresh. A change to it is still noticed, and fingerprints
// hold no text and differ between workspaces.
func TestInstructions_NoSecretsInTheBlock(t *testing.T) {
	secrets.ResetForTests()
	t.Cleanup(secrets.ResetForTests)
	registered := "made-up-" + strings.Repeat("a", 24)
	secrets.RegisterNamed("TEST_API_KEY", registered)
	for _, kind := range resumableKinds {
		for _, text := range []string{"Use " + registered + " at the desk.", "password: made-up", "Keyboard: Dvorak"} {
			f, _ := instructionsFixture(t)
			p := &standInProvider{kind: kind}
			f.turn(p)
			f.setOverride(text)
			call := f.turn(p)
			f.wantFresh(call)
			f.wantNoBlock(call)
			call = f.turn(p)
			f.wantResume(call, kind+"-2") // once
			f.wantNoBlock(call)
			f.setOverride(text + "x") // a change inside what is masked
			f.wantFresh(f.turn(p))
			for name, fp := range f.stored().UpstreamInstructions {
				if len(fp) != 32 || strings.Contains(name+fp, "made-up") {
					t.Fatalf("fingerprint %q: %q", name, fp)
				}
			}
		}
	}
	sections := []instructionSection{{name: "User", text: "the same"}}
	one := instructionFingerprints(instructionKey(t.TempDir(), zerolog.Nop()), sections)
	two := instructionFingerprints(instructionKey(t.TempDir(), zerolog.Nop()), sections)
	if one["User"] == two["User"] {
		t.Fatal("fingerprints are not keyed")
	}
}

// The key survives a restart, is private, and one that is lost or cannot be
// saved only costs a fresh start.
func TestInstructionKey(t *testing.T) {
	forget := func() {
		instructionKeysMu.Lock()
		defer instructionKeysMu.Unlock()
		clear(instructionKeys)
	}
	f, _ := instructionsFixture(t)
	p := &standInProvider{kind: "claude-code-cli"}
	f.turn(p)
	path := filepath.Join(f.root, "_shared", "instruction-fingerprint.key")
	info, err := os.Stat(path)
	f.must(err)
	if info.Mode().Perm() != 0o600 || info.Size() != instructionKeyBytes {
		t.Fatalf("key file: %v, %d bytes", info.Mode(), info.Size())
	}
	forget() // a restart
	call := f.turn(p)
	f.wantResume(call, "claude-code-cli-1")
	f.wantNoBlock(call)

	f.write(path, "damaged")
	forget()
	f.wantFresh(f.turn(p))
	f.wantResume(f.turn(p), "claude-code-cli-2")

	blocked := t.TempDir()
	f.write(filepath.Join(blocked, "_shared"), "a file where the folder should be")
	key := instructionKey(blocked, zerolog.Nop())
	if len(key) != instructionKeyBytes || !bytes.Equal(key, instructionKey(blocked, zerolog.Nop())) {
		t.Fatal("a key that cannot be saved must still last for the process")
	}
	taken := filepath.Join(t.TempDir(), "taken")
	f.write(filepath.Join(taken, "inside"), "x")
	if err := writeInstructionKey(taken, key); err == nil {
		t.Fatal("replaced a folder")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(taken), ".instruction-key-*")); len(left) != 0 {
		t.Fatalf("left %v behind", left)
	}
}

func TestPlanInstructions_UnknownThatFailed(t *testing.T) {
	sections := func(identity string, goal bool) []instructionSection {
		out := []instructionSection{{name: prompt.SectionIdentity, text: identity}}
		if goal {
			out = append(out, instructionSection{name: instructionGoal, text: "goal"})
		}
		return out
	}
	plan := func(stored map[string]string, current []instructionSection) instructionPlan {
		return planInstructions(stored, current, instructionFingerprints([]byte("test key"), current))
	}
	owed := plan(nil, sections("me", true)).pending
	if got := plan(owed, sections("me", true)); got.fresh || !strings.Contains(got.block, "These are all") {
		t.Fatalf("still owed everything, got %+v", got)
	}
	if !plan(owed, sections("me", false)).fresh {
		t.Fatal("a goal that may have been given and is withdrawn must start fresh")
	}
	if !plan(owed, sections("someone else", true)).fresh {
		t.Fatal("a role that may have been given and changed must start fresh")
	}
	// A role appearing where there was none is a role change.
	if !plan(map[string]string{prompt.SectionGeneral: "x"}, sections("me", false)).fresh {
		t.Fatal("a new role must start fresh")
	}
}

func TestAppendToTurnContext(t *testing.T) {
	if got := appendToTurnContext("hi", ""); got != "hi" {
		t.Fatalf("no block: %q", got)
	}
	want := "hi" + turnContextOpen + "clock\n\nBLOCK\n</turn-context>"
	if got := appendToTurnContext("hi"+turnContextOpen+"clock\n</turn-context>", "BLOCK"); got != want {
		t.Fatalf("got %q", got)
	}
	if got := appendToTurnContext("hi", "BLOCK"); got != "hi"+turnContextOpen+"BLOCK\n</turn-context>" {
		t.Fatalf("got %q", got)
	}
	if got := withoutTurnContext(llm.ChatMessage{Content: want}).Content; got != "hi" {
		t.Fatalf("reviewers see %q", got)
	}
}

// A subagent restart from a checkpoint follows the same rules.
func TestInstructions_SubagentRestart(t *testing.T) {
	cfg := config.Config{LLMConfig: config.LLMConfig{
		LLMProviders:   map[string]config.LLMProviderSettings{"p": {Kind: "antigravity-cli"}},
		LLMTiers:       map[string]config.LLMTierBinding{"standard": {Provider: "p", Model: "m"}},
		LLMDefaultTier: "standard",
	}}
	for _, kind := range resumableKinds {
		for _, label := range []string{"spawn:run", "cron:run"} {
			root := t.TempDir()
			// run makes one run, resuming given when it is set, and returns
			// the fingerprints it recorded.
			run := func(plan *agentruntime.RecoveryExecutionPlan, role string) (resumeID, message string, recorded map[string]string) {
				t.Helper()
				client := &captureToolsLLMClient{responses: []llm.ChatResponse{{
					Message: llm.ChatMessage{Role: "assistant", Content: "done"}, SessionID: "up-1",
				}}}
				runner := newAgentPromptRunnerWithToolsAndMemory(cfg, root, nil, &fakeKindRouter{client: client, kind: kind},
					nil, 4, zerolog.Nop(), memory.SemanticConfig{})
				ctx := agentruntime.WithSystemPromptAppend(context.Background(), role)
				if plan != nil {
					plan.Mode, plan.ContinuationID, plan.ContinuationProvider = agentruntime.RecoveryModeResumeFromCheckpoint, "up-1", kind
					ctx = agentruntime.WithRecoveryExecution(ctx, plan)
				}
				ctx = agentruntime.WithRuntimeExecutionRecorder(ctx, func(call agentruntime.RuntimeToolCall) error {
					if call.Phase == agentruntime.RuntimeToolPhaseAfterLLM {
						recorded = call.ContinuationInstructions
					}
					return nil
				})
				if _, err := runner(ctx, label, "continue", nil, "standard", nil); err != nil {
					t.Fatal(err)
				}
				sent := client.seenInputs[0]
				return client.seenResumeIDs[0], sent[len(sent)-1].Content, recorded
			}
			check := func(what string, plan *agentruntime.RecoveryExecutionPlan, role, wantID string, wantBlock bool) {
				t.Helper()
				id, message, _ := run(plan, role)
				if id != wantID || strings.Contains(message, instructionsOpen) != wantBlock || !strings.HasPrefix(message, "continue") {
					t.Fatalf("%s %s, %s: resumed %q with %q", kind, label, what, id, message)
				}
			}
			_, _, given := run(nil, "role v1")
			if len(given) == 0 {
				t.Fatal("no fingerprints recorded")
			}
			check("unchanged", &agentruntime.RecoveryExecutionPlan{ContinuationInstructions: given}, "role v1", "up-1", false)
			check("not known", &agentruntime.RecoveryExecutionPlan{}, "role v1", "up-1", true)
			check("restarted before", &agentruntime.RecoveryExecutionPlan{ContinuationInstructions: given, ContinuationReused: true}, "role v1", "up-1", true)
			check("another role", &agentruntime.RecoveryExecutionPlan{ContinuationInstructions: given}, "role v2", "", false)
			check("no role", &agentruntime.RecoveryExecutionPlan{ContinuationInstructions: given}, "", "", false)

			changed := maps.Clone(given)
			changed[prompt.SectionGeneral] = "an older version"
			check("changed rules", &agentruntime.RecoveryExecutionPlan{ContinuationInstructions: changed}, "role v1", "up-1", true)
		}
	}
}

// The real provider clients, over a stub program: what each CLI is given on
// the turn after a change.
func TestInstructions_ReachTheCLIArguments(t *testing.T) {
	results := map[string]string{
		"claude-code-cli": `{"type":"result","subtype":"success","is_error":false,"session_id":"up-1","usage":{"input_tokens":1,"output_tokens":1},"result":"ok"}`,
		"antigravity-cli": `{"event":"result","result":{"conversation_id":"up-1","status":"SUCCESS","response":"ok","num_turns":1,"usage":{"input_tokens":1,"output_tokens":1}}}`,
	}
	for kind, result := range results {
		t.Run(kind, func(t *testing.T) {
			f, _ := instructionsFixture(t)
			dir := t.TempDir()
			argsPath, stub := filepath.Join(dir, "args"), filepath.Join(dir, "cli")
			f.write(stub, "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\036' \"$a\"; done > '"+argsPath+"'\nprintf '%s\\n' '"+result+"'\n")
			f.must(os.Chmod(stub, 0o755))
			t.Setenv("CLAUDE_CODE_CLI_PATH", stub)
			t.Setenv("AGY_CLI_PATH", stub)
			client, err := llm.NewProvider(llm.ProviderOptions{Provider: kind, Model: "stub", WorkDir: f.root})
			f.must(err)
			handler := newChatAPIHandlerWithRuntimeConfig(f.root, f.store, nil, &fakeKindRouter{client: client, kind: kind},
				zerolog.Nop(), 1, nil, "", defaultChatToolingOptions())
			// turn returns the CLI's arguments; the last one is the message.
			turn := func() (args []string, message string) {
				t.Helper()
				postChatTo(t, handler, `{"session_id":"`+f.sessID+`","message":"a question"}`)
				raw, err := os.ReadFile(argsPath)
				f.must(err)
				args = strings.Split(strings.TrimSuffix(string(raw), "\036"), "\036")
				return args, args[len(args)-1]
			}
			turn()
			f.setOverride("the new rule")
			args, message := turn()
			if !slices.Contains(args, "up-1") || !strings.Contains(message, instructionsOpen) || !strings.Contains(message, "the new rule") {
				t.Fatalf("args = %q", args)
			}
			if args, message = turn(); !slices.Contains(args, "up-1") || strings.Contains(message, instructionsOpen) {
				t.Fatalf("sent again: %q", args)
			}
			f.setOverride("") // must be gone: a fresh start
			if args, message = turn(); slices.Contains(args, "up-1") || strings.Contains(strings.Join(args, "\n"), "the new rule") ||
				strings.Contains(message, instructionsOpen) || slices.Contains(args, "--system-prompt-snapshot") {
				t.Fatalf("args = %q", args)
			}
		})
	}
}
