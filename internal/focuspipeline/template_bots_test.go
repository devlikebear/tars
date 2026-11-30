package focuspipeline

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestTemplateBotField(t *testing.T) {
	for id, ok := range map[string]bool{"": true, "coder": true, " coder ": true, "leader": true, "checker": false, "Bad Id": false, "../x": false, "con": false} {
		raw := "id: mine\nname: Mine\nstages:\n  - id: plan\n  - id: build\n    bot: \"" + id + "\"\n"
		tpl, err := ParseTemplate([]byte(raw), ".yaml", "")
		if (err == nil) != ok {
			t.Errorf("bot %q: %v", id, err)
		}
		if ok && tpl.Stages[1].Bot != strings.TrimSpace(id) {
			t.Errorf("bot %q read as %q", id, tpl.Stages[1].Bot)
		}
	}
	for _, tpl := range BuiltinTemplates() {
		if tpl.NamesBots() {
			t.Errorf("built-in template %s names a bot", tpl.ID)
		}
	}
	raw, err := RenderTemplateYAML(botTemplate().WithoutBots())
	if err != nil || strings.Contains(string(raw), "bot:") {
		t.Fatalf("a template without bots is saved with the field: %v\n%s", err, raw)
	}
	if got := botTemplate().BotIDs(); !reflect.DeepEqual(got, []string{"planner", "coder"}) {
		t.Fatalf("BotIDs = %v", got)
	}
}

func TestKeepBotsAndBotChanges(t *testing.T) {
	base := botTemplate() // plan=planner make=coder polish=planner check=none
	stages := func(s ...TemplateStage) Template { return Template{ID: "team", Name: "Team", Stages: s} }
	plan := TemplateStage{ID: StagePlan}
	cases := []struct {
		name  string
		draft Template
		want  string // stage=bot for each stage of the result
		diff  []BotChange
	}{
		{
			name:  "text edits and a new order keep every bot",
			draft: stages(plan, TemplateStage{ID: "polish", Kind: StageBuild, Label: "New"}, TemplateStage{ID: "make", Kind: StageBuild}, TemplateStage{ID: "check", Kind: StageReview}),
			want:  "plan=planner polish=planner make=coder check=",
		},
		{
			name:  "the draft's own bots are ignored",
			draft: stages(TemplateStage{ID: StagePlan, Bot: "evil"}, TemplateStage{ID: "make", Kind: StageBuild}, TemplateStage{ID: "polish", Kind: StageBuild, Bot: "evil"}, TemplateStage{ID: "check", Kind: StageReview, Bot: "evil"}),
			want:  "plan=planner make=coder polish=planner check=",
		},
		{
			name:  "a removed stage",
			draft: stages(plan, TemplateStage{ID: "make", Kind: StageBuild}),
			want:  "plan=planner make=coder",
			diff:  []BotChange{{Stage: "polish", Before: "planner", Reason: BotStageRemoved}},
		},
		{
			name:  "a renamed stage is a new one",
			draft: stages(plan, TemplateStage{ID: "build2", Kind: StageBuild}, TemplateStage{ID: "polish", Kind: StageBuild}),
			want:  "plan=planner build2= polish=planner",
			diff:  []BotChange{{Stage: "make", Before: "coder", Reason: BotStageRemoved}},
		},
		{
			name:  "another kind on the same id is a new stage",
			draft: stages(plan, TemplateStage{ID: "make", Kind: StageReview}, TemplateStage{ID: "polish", Kind: StageBuild}),
			want:  "plan=planner make= polish=planner",
			diff:  []BotChange{{Stage: "make", Before: "coder", Reason: BotKindChanged}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.draft.KeepBots(base)
			var parts []string
			for _, s := range got.Stages {
				parts = append(parts, string(s.ID)+"="+s.Bot)
			}
			if text := strings.Join(parts, " "); text != tc.want {
				t.Errorf("bots = %s, want %s", text, tc.want)
			}
			if diff := BotChanges(base, got); !reflect.DeepEqual(diff, tc.diff) {
				t.Errorf("changes = %+v, want %+v", diff, tc.diff)
			}
		})
	}
	if base.Stages[0].Bot != "planner" {
		t.Fatal("KeepBots changed the base")
	}

	edited := botTemplate()
	edited.Stages[0].Bot, edited.Stages[1].Bot, edited.Stages[3].Bot = "", "other", "coder"
	edited.Stages[2].Kind = StageReview // keeps its bot on a new kind
	want := []BotChange{
		{Stage: StagePlan, Before: "planner", Reason: BotCleared},
		{Stage: "make", Before: "coder", After: "other", Reason: BotReplaced},
		{Stage: "polish", Before: "planner", After: "planner", Reason: BotKindChanged},
		{Stage: "check", After: "coder", Reason: BotAdded},
	}
	if diff := BotChanges(base, edited); !reflect.DeepEqual(diff, want) {
		t.Fatalf("changes = %+v", diff)
	}
	// The same kind written out, or left for the id to say, is no change.
	implied := stages(TemplateStage{ID: StageBuild, Bot: "coder"})
	written := stages(TemplateStage{ID: StageBuild, Kind: StageBuild, Bot: "coder"})
	if diff := BotChanges(implied, written); diff != nil {
		t.Fatalf("changes = %+v", diff)
	}
}

func allowAll(BotEdit) error { return nil }

func TestSaveTemplate_AsksBeforeChangingBots(t *testing.T) {
	dir := t.TempDir()
	if _, err := SaveTemplate(dir, "", botTemplate()); !errors.Is(err, ErrBotAssignments) {
		t.Fatalf("SaveTemplate added bots: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a refused save wrote %v", entries)
	}
	var asked BotEdit
	if _, err := SaveTemplateWith(dir, "", botTemplate(), func(e BotEdit) error { asked = e; return nil }); err != nil {
		t.Fatal(err)
	}
	if asked.Version != "" || len(asked.Changes) != 3 || asked.Changes[0].Reason != BotAdded {
		t.Fatalf("asked = %+v", asked)
	}
	_, version, err := SavedTemplate(dir, "team")
	if err != nil || version == "" {
		t.Fatalf("SavedTemplate: %q %v", version, err)
	}

	// An edit and a rename that keep the bots ask nothing.
	never := func(BotEdit) error { t.Error("asked about a save that changes no bot"); return nil }
	edited := botTemplate()
	edited.Name = "Renamed"
	if _, err := SaveTemplateWith(dir, "team", edited, never); err != nil {
		t.Fatal(err)
	}
	if _, next, _ := SavedTemplate(dir, "team"); next == version {
		t.Fatal("the version did not change with the content")
	}
	edited.ID = "team2"
	if _, err := SaveTemplate(dir, "team", edited); err != nil {
		t.Fatal(err)
	}

	// One that leaves them out is refused, and its error comes back as is.
	stop := errors.New("no")
	before, _ := os.ReadFile(filepath.Join(dir, "team2.yaml"))
	_, version, _ = SavedTemplate(dir, "team2")
	if _, err := SaveTemplateWith(dir, "team2", edited.WithoutBots(), func(e BotEdit) error { asked = e; return stop }); !errors.Is(err, stop) {
		t.Fatalf("err = %v", err)
	}
	if asked.Version != version || len(asked.Changes) != 3 || asked.Changes[0].Reason != BotCleared {
		t.Fatalf("asked = %+v", asked)
	}
	if err := DeleteTemplate(dir, "team2"); !errors.Is(err, ErrBotAssignments) {
		t.Fatalf("DeleteTemplate: %v", err)
	}
	if err := DeleteTemplateWith(dir, "team2", func(e BotEdit) error { asked = e; return stop }); !errors.Is(err, stop) || len(asked.Changes) != 3 {
		t.Fatalf("DeleteTemplateWith: %v %+v", err, asked)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "team2.yaml")); string(after) != string(before) {
		t.Fatal("a refused save or delete changed the file")
	}
	if err := DeleteTemplateWith(dir, "team2", allowAll); err != nil {
		t.Fatal(err)
	}
	if _, version, err := SavedTemplate(dir, "team2"); version != "" || err != nil {
		t.Fatalf("deleted template: %q %v", version, err)
	}

	// Templates without bots are saved and deleted as before.
	if _, err := SaveTemplate(dir, "", botTemplate().WithoutBots()); err != nil {
		t.Fatal(err)
	}
	if err := DeleteTemplate(dir, "team"); err != nil {
		t.Fatal(err)
	}
}

// A file that LoadTemplates skips has no template to compare with, so its
// bots cannot be shown to anyone before it is replaced or removed.
func TestSaveAndDelete_FilesThatAreNotLoaded(t *testing.T) {
	plain := botTemplate().WithoutBots()
	for name, tc := range map[string]struct {
		file, content string
		refused       bool
	}{
		"invalid, names a bot":         {"team.yaml", "id: team\nstages:\n  - id: plan\n    bot: coder\n", true},
		"invalid, names none":          {"team.yaml", "id: team\nstages:\n  - id: plan\n", false},
		"does not parse, has the key":  {"team.yaml", "stages:\n  - id: plan\n    bot: coder\n  bad: [", true},
		"does not parse, has no key":   {"team.yaml", "stages: [", false},
		"another template's file":      {"team.yaml", "id: other\nname: Other\nstages:\n  - id: plan\n    bot: coder\n  - id: build\n", true},
		"a bot of the wrong type":      {"team.yaml", "id: team\nname: T\nstages:\n  - id: plan\n    bot: [coder]\n  - id: build\n", true},
		"an unrelated file with a bot": {"else.yaml", "id: else\nstages:\n  - id: plan\n    bot: coder\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := DeleteTemplateWith(dir, "team", allowAll); errors.Is(err, ErrTemplateInTheWay) != tc.refused {
				t.Errorf("delete: %v", err)
			}
			if tc.refused {
				if after, _ := os.ReadFile(path); string(after) != tc.content {
					t.Fatal("a refused delete changed the file")
				}
			}
			if _, err := SaveTemplateWith(dir, "", plain, allowAll); errors.Is(err, ErrTemplateInTheWay) != tc.refused {
				t.Errorf("save: %v", err)
			}
			if tc.refused {
				if after, _ := os.ReadFile(path); string(after) != tc.content {
					t.Fatal("a refused save changed the file")
				}
			}
		})
	}

	// A rename whose old template is not loaded removes files by name.
	dir := t.TempDir()
	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(`{"id":"old","stages":[{"id":"plan","bot":"coder"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveTemplateWith(dir, "old", plain, allowAll); !errors.Is(err, ErrTemplateInTheWay) {
		t.Fatalf("rename: %v", err)
	}
	if !TemplateFileMayNameBots(dir, "old.json") || TemplateFileMayNameBots(dir, "gone.json") || !TemplateFileMayNameBots(dir, "../gone.json") {
		t.Fatal("TemplateFileMayNameBots")
	}
}

// Two people save at once: each is asked about the template that its save
// would replace, so one of them sees the other's change.
func TestSaveTemplateWith_AsksAboutWhatItReplaces(t *testing.T) {
	dir := t.TempDir()
	if _, err := SaveTemplateWith(dir, "", botTemplate(), allowAll); err != nil {
		t.Fatal(err)
	}
	_, seen, _ := SavedTemplate(dir, "team")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next := botTemplate()
			next.Stages[1].Bot = "other" + string(rune('a'+i))
			_, errs[i] = SaveTemplateWith(dir, "team", next, func(e BotEdit) error {
				if e.Version != seen {
					return errors.New("changed since it was shown")
				}
				return nil
			})
		}()
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		if err == nil {
			saved++
		}
	}
	if saved != 1 {
		t.Fatalf("%d saves of the same shown version went through", saved)
	}
}
