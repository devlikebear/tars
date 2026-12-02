package focuspipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/bots"
)

const secretInstructions = "PRIVATE-MARKER do not show"

func botRecord(id string) bots.Record {
	return bots.Record{ID: id, Name: "Name " + id, Role: "Role " + id, Tier: "light", Instructions: secretInstructions}
}

func botTemplate() Template {
	return Template{ID: "team", Name: "Team", Stages: []TemplateStage{
		{ID: StagePlan, Bot: "planner"},
		{ID: "make", Kind: StageBuild, Bot: "coder"},
		{ID: "polish", Kind: StageBuild, Bot: "planner"},
		{ID: "check", Kind: StageReview},
	}}
}

func botPipeline(t *testing.T, id string) Pipeline {
	t.Helper()
	p, err := WithDefaultBots(NewFromTemplate(id, "goal", botTemplate(), time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	p, err = WithBots(p, []bots.Record{botRecord("planner"), botRecord("coder"), botRecord("reviewer")})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pipelineFile(dir, id string) string { return filepath.Join(dir, id+fileSuffix) }

func TestWithBots(t *testing.T) {
	p := botPipeline(t, "s1")
	if stage, _ := p.Stage("polish"); stage.Bot != "planner" {
		t.Fatalf("stage = %+v", stage)
	}
	if len(p.Bots) != 3 || p.Bots[1] != (PipelineBot{ID: "coder", Name: "Name coder", Role: "Role coder", Tier: "light"}) {
		t.Fatalf("bots = %+v", p.Bots)
	}
	if r, ok := p.BotRecord("coder"); !ok || r.Instructions != secretInstructions {
		t.Fatalf("record = %+v, %v", r, ok)
	}
	if _, ok := p.BotRecord("someone"); ok {
		t.Fatal("a bot the pipeline does not name has a record")
	}
	if _, ok := New("s", "g", time.Now()).BotRecord("coder"); ok {
		t.Fatal("a pipeline without bots has a record")
	}

	plain := NewFromTemplate("s1", "g", botTemplate(), time.Now())
	for name, records := range map[string][]bots.Record{
		"none":        nil,
		"one missing": {botRecord("planner")},
		"other order": {botRecord("coder"), botRecord("planner")},
		"one extra":   {botRecord("planner"), botRecord("coder"), botRecord("extra")},
		"twice":       {botRecord("planner"), botRecord("planner")},
	} {
		if got, err := WithBots(plain, records); !errors.Is(err, ErrBotData) || got.botSnapshot != nil {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := WithBots(New("s1", "g", time.Now()), nil); !errors.Is(err, ErrBotData) {
		t.Errorf("a pipeline that names no bot: %v", err)
	}
	checker := plain.clone()
	checker.Stages[0].Bot = bots.CheckerID
	if _, err := WithBots(checker, []bots.Record{{ID: bots.CheckerID}, botRecord("coder"), botRecord("planner")}); !errors.Is(err, ErrBotData) {
		t.Errorf("the checker on a stage: %v", err)
	}
	many := plain.clone()
	many.Stages = nil
	var records []bots.Record
	for i := range MaxBots + 1 {
		id := fmt.Sprintf("b%d", i)
		many.Stages = append(many.Stages, Stage{ID: StageID(id), Bot: id})
		records = append(records, botRecord(id))
	}
	if _, err := WithBots(many, records); !errors.Is(err, ErrBotData) {
		t.Errorf("too many bots: %v", err)
	}
}

func TestStore_BotFileRoundTripAndPrivacy(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	p := plainFilePipeline()
	p.SessionID = "s1"
	for i := range p.Stages {
		p.Stages[i].Bot = "coder"
	}
	withLists := botRecord("coder")
	withLists.Skills, withLists.Tools = bots.NewList(), bots.NewList("read_file")
	p, err := WithBots(p, []bots.Record{withLists})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pipelineFile(dir, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte(`["tars-focus-bots-2",{`)) || !bytes.Contains(raw, []byte(secretInstructions)) {
		t.Fatalf("file = %s", raw)
	}

	got, ok, err := s.Get("s1")
	if err != nil || !ok {
		t.Fatalf("Get: %v %v", ok, err)
	}
	want, _ := json.Marshal(p)
	if public, _ := json.Marshal(got); !bytes.Equal(public, want) {
		t.Fatalf("public part changed:\n%s\nwant\n%s", public, want)
	}
	record, _ := got.BotRecord("coder")
	if record.Version() != withLists.Version() || !record.Skills.IsSet() || record.MCPServers.IsSet() {
		t.Fatalf("record = %+v", record)
	}

	// Changes through every kind of step keep the copies, in the file only.
	steps := []func(Pipeline) (Pipeline, error){
		func(p Pipeline) (Pipeline, error) { return AddNotice(p, "n", nil, time.Now()), nil },
		func(p Pipeline) (Pipeline, error) {
			next, _, err := Apply(p, Event{Kind: EventStop}, time.Now())
			return next, err
		},
		func(p Pipeline) (Pipeline, error) {
			next, _, err := Apply(p, Event{Kind: EventResume}, time.Now())
			return next, err
		},
		func(p Pipeline) (Pipeline, error) {
			next, _ := EndGoal(p, GoalEndDisabled, time.Now())
			return next, nil
		},
	}
	for i, step := range steps {
		updated, _, err := s.Update("s1", step)
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		list, err := s.List()
		if err != nil || len(list) != 1 {
			t.Fatalf("list = %d, %v", len(list), err)
		}
		for _, seen := range []Pipeline{updated, list[0], updated.clone()} {
			if r, ok := seen.BotRecord("coder"); !ok || r.Instructions != secretInstructions {
				t.Fatalf("step %d lost the copy", i)
			}
			public, err := json.Marshal(map[string]any{"pipeline": seen, "pointer": &seen})
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(public, []byte("PRIVATE-MARKER")) || bytes.Contains(public, []byte("records")) {
				t.Fatalf("step %d: private data in %s", i, public)
			}
			if text := fmt.Sprintf("%+v", seen); strings.Contains(text, "PRIVATE-MARKER") {
				t.Fatalf("step %d: private data in %%+v", i)
			}
		}
	}
}

func TestPipelineCloneSharesNoBotData(t *testing.T) {
	p := botPipeline(t, "s1")
	c := p.clone()
	c.Bots[0].Name = "changed"
	c.botSnapshot.Records[0].Name = "changed"
	if p.Bots[0].Name != "Name planner" || p.botSnapshot.Records[0].Name != "Name planner" {
		t.Fatal("a clone shares its bot data")
	}
}

// A pipeline keeps the bots it was created with, however the write comes.
func TestStore_NeverChangesAPipelinesBots(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := s.Save(botPipeline(t, "s1")); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(pipelineFile(dir, "s1"))

	var fromAPI Pipeline // what a client has: no copies
	public, _ := json.Marshal(botPipeline(t, "s1"))
	if err := json.Unmarshal(public, &fromAPI); err != nil {
		t.Fatal(err)
	}
	otherRecord := botPipeline(t, "s1")
	otherRecord.botSnapshot.Records[0].Instructions = "other"
	movedBot := botPipeline(t, "s1")
	movedBot.Stages[1].Bot, movedBot.Stages[2].Bot = "planner", "coder"
	lostStage := botPipeline(t, "s1")
	lostStage.Stages = lostStage.Stages[:3]
	renamedStage := botPipeline(t, "s1")
	renamedStage.Stages[3].ID = "other"
	for name, next := range map[string]Pipeline{
		"decoded from a response": fromAPI,
		"without bots":            New("s1", "g", time.Now()),
		"another copy":            otherRecord,
		"another stage":           movedBot,
		"a stage fewer":           lostStage,
		"another stage id":        renamedStage,
	} {
		if err := s.Save(next); !errors.Is(err, ErrBotData) {
			t.Errorf("Save %s: %v", name, err)
		}
		if _, _, err := s.Update("s1", func(Pipeline) (Pipeline, error) { return next, nil }); !errors.Is(err, ErrBotData) {
			t.Errorf("Update %s: %v", name, err)
		}
	}
	if after, _ := os.ReadFile(pipelineFile(dir, "s1")); !bytes.Equal(before, after) {
		t.Fatal("a refused write changed the file")
	}

	if err := s.Save(New("s2", "g", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(botPipeline(t, "s2")); !errors.Is(err, ErrBotData) {
		t.Errorf("a plain pipeline became one with bots: %v", err)
	}
}

func TestStore_UnreadableBotFilesAreLeftAlone(t *testing.T) {
	good, err := encodePipeline(botPipeline(t, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(good, &parts); err != nil {
		t.Fatal(err)
	}
	build := func(parts ...any) []byte {
		raw, err := json.Marshal(parts)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	replace := func(raw []byte, old, new string) json.RawMessage {
		t.Helper()
		if !bytes.Contains(raw, []byte(old)) {
			t.Fatalf("%q is not in %s", old, raw)
		}
		return bytes.Replace(raw, []byte(old), []byte(new), 1)
	}
	cases := map[string][]byte{
		"another tag":                 build("tars-focus-bots-1", parts[1], parts[2]),
		"another tag and shape":       []byte(`["tars-focus-bots-9",{"secret":"PRIVATE-MARKER"}]`),
		"not a tag":                   build(7, parts[1], parts[2]),
		"empty array":                 []byte(" \n\t[]"),
		"a part missing":              build(botFileTag, parts[1]),
		"a part too many":             build(botFileTag, parts[1], parts[2], "PRIVATE-MARKER"),
		"cut off":                     good[:len(good)-4],
		"unknown pipeline field":      build(botFileTag, replace(parts[1], `{"version"`, `{"from_later":1,"version"`), parts[2]),
		"unknown stage field":         build(botFileTag, replace(parts[1], `"bot":"coder"`, `"bot":"coder","x":1`), parts[2]),
		"unknown private field":       build(botFileTag, parts[1], replace(parts[2], `{"records"`, `{"from_later":1,"records"`)),
		"unknown record field":        build(botFileTag, parts[1], replace(parts[2], `"tier":"light"`, `"tier":"light","PRIVATE-MARKER":1`)),
		"wrong type in a record":      build(botFileTag, parts[1], replace(parts[2], `"tier":"light"`, `"tier":12345`)),
		"no copies":                   build(botFileTag, parts[1], nil),
		"copies of other bots":        build(botFileTag, parts[1], replace(parts[2], `"id":"coder"`, `"id":"other"`)),
		"public list does not match":  build(botFileTag, replace(parts[1], `"name":"Name coder"`, `"name":"Someone"`), parts[2]),
		"a stage's bot has no copy":   build(botFileTag, replace(parts[1], `"bot":"coder"`, `"bot":"other"`), parts[2]),
		"another session's pipeline":  build(botFileTag, replace(parts[1], `"session_id":"s1"`, `"session_id":"s9"`), parts[2]),
		"plain file that names a bot": parts[1],
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := pipelineFile(dir, "s1")
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			s := NewStore(dir)
			_, ok, err := s.Get("s1")
			if err == nil || ok {
				t.Fatalf("Get: ok=%v err=%v", ok, err)
			}
			if strings.Contains(err.Error(), "PRIVATE-MARKER") || strings.Contains(err.Error(), "12345") {
				t.Fatalf("the error quotes the file: %v", err)
			}
			called := false
			if _, _, err := s.Update("s1", func(p Pipeline) (Pipeline, error) { called = true; return p, nil }); err == nil || called {
				t.Fatalf("Update: called=%v err=%v", called, err)
			}
			if list, err := s.List(); err != nil || len(list) != 0 {
				t.Fatalf("List: %v %v", list, err)
			}
			if ids, err := s.Unreadable(); err != nil || len(ids) != 1 || ids[0] != "s1" {
				t.Fatalf("Unreadable: %v %v", ids, err)
			}
			if exists, err := s.Exists("s1"); err != nil || !exists {
				t.Fatalf("Exists: %v %v", exists, err)
			}
			if err := s.Save(botPipeline(t, "s1")); err == nil {
				t.Fatal("Save wrote over the file")
			}
			if isBotFile(raw) {
				if err := s.Save(New("s1", "g", time.Now())); err == nil {
					t.Fatal("Save of a plain pipeline wrote over the file")
				}
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(after, raw) {
				t.Fatal("the file changed")
			}
		})
	}
}

func TestStore_ExistsAndUnreadable(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := s.Save(New("plain", "g", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(botPipeline(t, "team")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"broken" + fileSuffix, "empty" + fileSuffix, "spaces" + fileSuffix, "plain.tasks.json"} {
		content := map[string]string{"broken" + fileSuffix: "{", "spaces" + fileSuffix: strings.Repeat(" ", 200) + "["}[name]
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]bool{"plain": true, "team": true, "broken": true, "empty": true, "none": false, "": false, "../x": false} {
		if got, err := s.Exists(id); err != nil || got != want {
			t.Errorf("Exists(%q) = %v, %v", id, got, err)
		}
	}
	ids, err := s.Unreadable()
	if err != nil || strings.Join(ids, " ") != "broken empty spaces" {
		t.Fatalf("Unreadable = %v, %v", ids, err)
	}
	if err := s.Save(New("spaces", "g", time.Now())); err == nil {
		t.Error("a bot file behind spaces was written over")
	}
	// As before bots: a plain file that does not parse can be replaced.
	for _, id := range []string{"broken", "empty"} {
		if err := s.Save(New(id, "g", time.Now())); err != nil {
			t.Errorf("Save over %s: %v", id, err)
		}
	}

	if ids, err := NewStore(filepath.Join(dir, "missing")).Unreadable(); err != nil || ids != nil {
		t.Errorf("missing folder: %v %v", ids, err)
	}
	file := NewStore(filepath.Join(dir, "plain.tasks.json"))
	if _, err := file.Unreadable(); err == nil {
		t.Error("a folder that cannot be read is not an error")
	}
}
