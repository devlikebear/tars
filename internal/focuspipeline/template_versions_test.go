package focuspipeline

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func versionTestTemplate(id, planWords string) Template {
	return Template{ID: id, Name: "Mine", Stages: []TemplateStage{
		{ID: StagePlan, Instructions: planWords},
		{ID: "draft", Kind: StageBuild},
	}}
}

func fixedTemplateClock(t *testing.T) {
	t.Helper()
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	prev := templateNow
	templateNow = func() time.Time { at = at.Add(time.Minute); return at }
	t.Cleanup(func() { templateNow = prev })
}

func TestSaveTemplateRecordsAVersionPerChange(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	if _, err := SaveTemplate(dir, "", versionTestTemplate("mine", "one")); err != nil {
		t.Fatal(err)
	}
	// Saving the same content again makes no version.
	if _, err := SaveTemplate(dir, "mine", versionTestTemplate("mine", "one")); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveTemplate(dir, "mine", versionTestTemplate("mine", "two")); err != nil {
		t.Fatal(err)
	}
	versions, err := TemplateVersions(dir, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].N != 1 || versions[1].N != 2 || versions[1].Reason != VersionSaved {
		t.Fatalf("versions = %+v", versions)
	}
	if versions[0].Hash == versions[1].Hash || versions[0].Hash == "" {
		t.Fatalf("hashes = %q %q", versions[0].Hash, versions[1].Hash)
	}
	// The versions folder is never read as a template.
	templates, diags := LoadTemplates(dir)
	if len(diags) != 0 || len(templates) != len(BuiltinTemplates())+1 {
		t.Fatalf("templates = %d, diagnostics = %+v", len(templates), diags)
	}
	saved, _ := FindTemplate(dir, "mine")
	if got := CurrentTemplateVersion(dir, saved); got != 2 {
		t.Fatalf("current = %d, want 2", got)
	}
	old, err := TemplateAtVersion(dir, "mine", 1)
	if err != nil || old.Stages[0].Instructions != "one" {
		t.Fatalf("v1 = %+v, %v", old, err)
	}
}

func TestRestoreTemplateVersionMakesANewVersion(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	for _, words := range []string{"one", "two"} {
		if _, err := SaveTemplate(dir, "mine", versionTestTemplate("mine", words)); err != nil {
			t.Fatal(err)
		}
	}
	saved, v, err := RestoreTemplateVersion(dir, "mine", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Stages[0].Instructions != "one" || v.N != 3 || v.Reason != VersionRestored || v.RestoredFrom != 1 {
		t.Fatalf("restored %+v as %+v", saved, v)
	}
	current, _ := FindTemplate(dir, "mine")
	if current.Stages[0].Instructions != "one" || CurrentTemplateVersion(dir, current) != 3 {
		t.Fatalf("current = %+v", current)
	}
	versions, _ := TemplateVersions(dir, "mine")
	if len(versions) != 3 {
		t.Fatalf("history rewritten: %+v", versions)
	}
	if _, _, err := RestoreTemplateVersion(dir, "mine", 9, nil); !errors.Is(err, ErrTemplateVersionNotFound) {
		t.Fatalf("unknown version: %v", err)
	}
	if _, _, err := RestoreTemplateVersion(dir, DevTemplateID, 1, nil); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("built-in restore: %v", err)
	}
	if _, _, err := RestoreTemplateVersion(dir, "../x", 1, nil); !errors.Is(err, ErrTemplateVersionNotFound) {
		t.Fatalf("bad id: %v", err)
	}
}

func TestRestoreBringsBackADeletedTemplate(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	if _, err := SaveTemplate(dir, "", versionTestTemplate("mine", "one")); err != nil {
		t.Fatal(err)
	}
	if err := DeleteTemplate(dir, "mine"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RestoreTemplateVersion(dir, "mine", 1, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := FindTemplate(dir, "mine"); !ok {
		t.Fatal("restored template not found")
	}
}

func TestEnsureTemplateVersionRecordsAFileChangedByHand(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	// A file written before versions existed (or by the hub installer).
	raw, err := RenderTemplateYAML(versionTestTemplate("hand", "one"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hand.yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	tpl, _ := FindTemplate(dir, "hand")
	if got := CurrentTemplateVersion(dir, tpl); got != 0 {
		t.Fatalf("unrecorded current = %d", got)
	}
	ref, err := EnsureTemplateVersion(dir, tpl, templateNow())
	if err != nil {
		t.Fatal(err)
	}
	if ref.ID != "hand" || ref.Version != 1 || ref.Hash != TemplateHash(tpl) || ref.Builtin {
		t.Fatalf("ref = %+v", ref)
	}
	versions, _ := TemplateVersions(dir, "hand")
	if len(versions) != 1 || versions[0].Reason != VersionFound {
		t.Fatalf("versions = %+v", versions)
	}
	// The same content again is the same version.
	again, _ := EnsureTemplateVersion(dir, tpl, templateNow())
	if again != ref {
		t.Fatalf("again = %+v", again)
	}
	// The template file itself is untouched (the hub compares its sha256).
	after, _ := os.ReadFile(filepath.Join(dir, "hand.yaml"))
	if string(after) != string(raw) {
		t.Fatal("the template file was rewritten")
	}
}

func TestEnsureTemplateVersionOfABuiltinTemplate(t *testing.T) {
	dir := t.TempDir()
	ref, err := EnsureTemplateVersion(dir, DevTemplate(), templateNow())
	if err != nil {
		t.Fatal(err)
	}
	if ref.ID != DevTemplateID || ref.Version != 0 || !ref.Builtin || ref.Hash != TemplateHash(DevTemplate()) || len(ref.Hash) != 64 {
		t.Fatalf("ref = %+v", ref)
	}
	if _, err := os.Stat(filepath.Join(dir, TemplateVersionsDirName)); !os.IsNotExist(err) {
		t.Fatalf("a built-in template stored a version: %v", err)
	}
	// An unnamed template is the development one.
	if ref, _ := EnsureTemplateVersion("", Template{}, templateNow()); ref.ID != DevTemplateID || !ref.Builtin {
		t.Fatalf("empty ref = %+v", ref)
	}
}

func TestPipelineCloneCopiesTheTemplateRef(t *testing.T) {
	p := New("s1", "goal", t0)
	p.TemplateVersion = &TemplateRef{ID: "mine", Version: 2, Hash: "h"}
	c := p.clone()
	c.TemplateVersion.Version = 3
	if p.TemplateVersion.Version != 2 {
		t.Fatal("clone shares the template ref")
	}
}

func TestTemplateVersionsErrorPaths(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	if _, err := SaveTemplate(dir, "", versionTestTemplate("mine", "one")); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, TemplateVersionsDirName, "mine", "index.json")
	if err := os.WriteFile(index, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := TemplateVersions(dir, "mine"); err == nil {
		t.Fatal("a broken index read as none")
	}
	tpl, _ := FindTemplate(dir, "mine")
	if got := CurrentTemplateVersion(dir, tpl); got != 0 {
		t.Fatalf("current with a broken index = %d", got)
	}
	if _, err := TemplateAtVersion(dir, "mine", 1); err == nil {
		t.Fatal("a version read through a broken index")
	}
	ref, err := EnsureTemplateVersion(dir, tpl, templateNow())
	if err == nil || ref.Version != 0 || ref.Hash == "" || ref.ID != "mine" {
		t.Fatalf("ensure with a broken index = %+v, %v", ref, err)
	}
	if _, _, err := RestoreTemplateVersion(dir, "mine", 1, nil); err == nil {
		t.Fatal("restore through a broken index")
	}
	// A version listed whose file is gone.
	_ = os.WriteFile(index, []byte(`{"id":"mine","versions":[{"n":1,"hash":"x","reason":"saved"}]}`), 0o600)
	_ = os.Remove(filepath.Join(dir, TemplateVersionsDirName, "mine", "v1.yaml"))
	if _, err := TemplateAtVersion(dir, "mine", 1); !errors.Is(err, ErrTemplateVersionNotFound) {
		t.Fatalf("missing file: %v", err)
	}
	// A version file of another template.
	raw, _ := RenderTemplateYAML(versionTestTemplate("other", "x"))
	_ = os.WriteFile(filepath.Join(dir, TemplateVersionsDirName, "mine", "v1.yaml"), raw, 0o600)
	if _, err := TemplateAtVersion(dir, "mine", 1); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("other template: %v", err)
	}
	if _, err := TemplateAtVersion(dir, "mine", 0); !errors.Is(err, ErrTemplateVersionNotFound) {
		t.Fatalf("version 0: %v", err)
	}
	if _, _, err := RestoreTemplateVersion("", "mine", 1, nil); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("no dir: %v", err)
	}
	if ref, err := EnsureTemplateVersion("", versionTestTemplate("mine", "x"), templateNow()); err != nil || ref.Version != 0 {
		t.Fatalf("no dir ensure = %+v %v", ref, err)
	}
	if v, err := TemplateVersions(dir, "../bad"); err != nil || v != nil {
		t.Fatalf("bad id = %v %v", v, err)
	}
	if _, err := recordTemplateVersionLocked(dir, Template{ID: "../bad"}, VersionSaved, 0, templateNow()); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("bad id record: %v", err)
	}
}

func TestTemplateVersionsCannotBeWritten(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	// A file where the versions folder should be.
	if err := os.WriteFile(filepath.Join(dir, TemplateVersionsDirName), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The save itself stands.
	if _, err := SaveTemplate(dir, "", versionTestTemplate("mine", "one")); err != nil {
		t.Fatal(err)
	}
	tpl, _ := FindTemplate(dir, "mine")
	if _, err := EnsureTemplateVersion(dir, tpl, templateNow()); err == nil {
		t.Fatal("ensure wrote into a file")
	}
	if err := writeFileAtomic(filepath.Join(dir, "missing", "x"), []byte("x")); err == nil {
		t.Fatal("wrote into a missing folder")
	}
}

func TestRestoreRefusesABotChangeWithoutAllow(t *testing.T) {
	fixedTemplateClock(t)
	dir := t.TempDir()
	withBot := versionTestTemplate("mine", "one")
	withBot.Stages[1].Bot = "maker"
	if _, err := SaveTemplateWith(dir, "", withBot, func(BotEdit) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveTemplateWith(dir, "mine", versionTestTemplate("mine", "two"), func(BotEdit) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RestoreTemplateVersion(dir, "mine", 1, nil); !errors.Is(err, ErrBotAssignments) {
		t.Fatalf("restore without allow: %v", err)
	}
}
