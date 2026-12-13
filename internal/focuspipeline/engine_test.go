package focuspipeline

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEngineChoiceOfANewTask(t *testing.T) {
	if NewEngineChoice("  ", EngineSourceTask, t0) != nil {
		t.Fatal("an empty ref is a choice")
	}
	c := NewEngineChoice(" codex:gpt-5.5 ", EngineSourceDefault, t0)
	if c.Ref != "codex:gpt-5.5" || c.SessionRef != c.Ref || c.Gen != 0 || c.Source != EngineSourceDefault || !c.At.Equal(t0) {
		t.Fatalf("choice = %+v", c)
	}
	var p Pipeline
	if ref, own := p.TurnEngine(); ref != "" || own || p.SessionEngine() != "" {
		t.Fatal("a task on Auto names an engine")
	}
	p.Engine = c
	if ref, own := p.TurnEngine(); ref != "codex:gpt-5.5" || own || p.SessionEngine() != "codex:gpt-5.5" {
		t.Fatalf("gen 0: %q %v", ref, own)
	}
	// A later generation runs in its own conversation; the task's session
	// stays on the engine it started on.
	p.Engine = &EngineChoice{Ref: "claude:opus", SessionRef: "codex:gpt-5.5", Gen: 2}
	if ref, own := p.TurnEngine(); ref != "claude:opus" || !own || p.SessionEngine() != "codex:gpt-5.5" {
		t.Fatalf("gen 2: %q %v", ref, own)
	}
	// clone does not share the choice or the log.
	p.EngineLog = []EngineSwitch{{Kind: EngineSwitchManual}}
	q := p.clone()
	q.Engine.Ref, q.EngineLog[0].Kind = "x", "y"
	if p.Engine.Ref != "claude:opus" || p.EngineLog[0].Kind != EngineSwitchManual {
		t.Fatal("clone shares the engine")
	}
}

func TestSwitchEngineRecordsRefsInTheLog(t *testing.T) {
	p := switchable(t)
	at := t0.Add(2 * time.Hour)
	next := SwitchEngine(p, EngineSwitch{Reason: BlockedRepeated, From: "claude-code-cli", To: "codex-cli", FromRef: "claude:opus", ToRef: "codex:gpt-5.5"}, at)
	if len(next.EngineLog) != 1 || next.EngineLog[0] != *next.EngineSwitched || next.EngineSwitched.Kind != EngineSwitchStuck {
		t.Fatalf("log = %+v, switch = %+v", next.EngineLog, next.EngineSwitched)
	}
	var payload map[string]any
	_ = json.Unmarshal(next.Cards[len(next.Cards)-1].Payload, &payload)
	if payload["kind"] != EngineSwitchStuck || payload["from_ref"] != "claude:opus" || payload["to_ref"] != "codex:gpt-5.5" || payload["to_tier"] != nil {
		t.Fatalf("payload = %v", payload)
	}
	if got := engineSwitchLabel(*next.EngineSwitched); got != "claude-code-cli → codex:gpt-5.5" {
		t.Fatalf("label = %q", got)
	}
	// A switch recorded before refs still reads by its tier.
	if got := engineSwitchLabel(EngineSwitch{To: "codex-cli", ToTier: "codex"}); got != "→ codex-cli (codex)" {
		t.Fatalf("old label = %q", got)
	}
}
