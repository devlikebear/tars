package bots

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/devlikebear/tars/internal/atomicwrite"
)

func full() Catalog {
	return Catalog{
		Skills:     []Choice{{Name: "docs", Description: "Writes documents"}},
		Tools:      []Choice{{Name: "exec"}, {Name: "read_file"}},
		MCPServers: []Choice{{Name: "notes"}},
	}
}

type desk struct {
	*Store
	workspace string
}

func newDesk(t *testing.T) desk {
	t.Helper()
	workspace := t.TempDir()
	return desk{Store: NewStore(workspace), workspace: workspace}
}

func (d desk) file(id string) string { return filepath.Join(d.workspace, DirName, id+".yaml") }

func (d desk) approvals() string {
	return filepath.Join(d.workspace, "_shared", "bots", "approvals.json")
}

func (d desk) put(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(d.workspace, DirName, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (d desk) save(t *testing.T, r Record, version string) Bot {
	t.Helper()
	bot, err := d.Save(r, version, full)
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func (d desk) want(t *testing.T, id string, status Status, reason Code) Bot {
	t.Helper()
	bot, err := d.Get(id, full)
	if err != nil {
		t.Fatal(err)
	}
	if bot.Status != status || bot.Reason != reason {
		t.Fatalf("%s is %s (%s), want %s (%s)", id, bot.Status, bot.Reason, status, reason)
	}
	if bot.Assignable != (status == StatusReady) {
		t.Fatalf("%s assignable = %v while %s", id, bot.Assignable, status)
	}
	record, err := d.Resolve(id, full)
	if status == StatusReady {
		if err != nil || record.Version() != bot.Version {
			t.Fatalf("resolve: %v", err)
		}
	} else {
		wantCode(t, err, reason)
		if record.ID != "" {
			t.Fatalf("a refused bot came with content: %+v", record)
		}
	}
	return bot
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("no permission to make a symlink: %v", err)
		}
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestSaveApprovesExactlyWhatWasSaved(t *testing.T) {
	d := newDesk(t)
	r := sample()
	r.Skills, r.Tools, r.PermissionCeiling = NewList("docs"), NewList(), ModeManual
	saved := d.save(t, r, "")
	if saved.Version != r.Version() || saved.Status != StatusReady {
		t.Fatalf("%+v", saved)
	}
	got, err := NewStore(d.workspace).Resolve("writer", full)
	if err != nil || got.Version() != r.Version() || !got.Tools.IsSet() || got.MCPServers.IsSet() {
		t.Fatalf("%+v %v", got, err)
	}
	// Comments and layout are not content.
	d.put(t, "writer.yaml", "# mine\n"+mustRead(t, d.file("writer"))+"\n")
	d.want(t, "writer", StatusReady, "")

	r.Role = "Edits"
	second := d.save(t, r, saved.Version)
	if second.Record.Role != "Edits" {
		t.Fatalf("%+v", second.Record)
	}
	d.want(t, "writer", StatusReady, "")
}

func TestSaveChecksTheVersion(t *testing.T) {
	d := newDesk(t)
	first := d.save(t, sample(), "")
	changed := sample()
	changed.Role = "Second"
	for _, version := range []string{"", "old"} {
		_, err := d.Save(changed, version, full)
		wantCode(t, err, CodeVersionConflict)
	}
	d.save(t, changed, first.Version)
	third := sample()
	third.Role = "Third, from an old screen"
	_, err := d.Save(third, first.Version, full)
	wantCode(t, err, CodeVersionConflict)
	if got := d.want(t, "writer", StatusReady, ""); got.Record.Role != "Second" {
		t.Fatalf("role = %s", got.Record.Role)
	}
	// A version for a bot that is not there is not a new bot.
	other := sample()
	other.ID = "other"
	_, err = d.Save(other, first.Version, full)
	wantCode(t, err, CodeVersionConflict)
}

func TestSaveRefusesBadRecordsAndWritesNothing(t *testing.T) {
	d := newDesk(t)
	for name, tc := range map[string]struct {
		change func(*Record)
		code   Code
		field  string
	}{
		"invalid":            {func(r *Record) { r.Tier = "" }, CodeInvalidField, "tier"},
		"built in":           {func(r *Record) { r.ID = "maker" }, CodeBuiltin, ""},
		"secret":             {func(r *Record) { r.Instructions = "token: abc123" }, CodeSecret, "instructions"},
		"missing skill":      {func(r *Record) { r.Skills = NewList("gone") }, CodeMissingNames, "skills"},
		"missing tool":       {func(r *Record) { r.Tools = NewList("gone") }, CodeMissingNames, "tools"},
		"missing MCP server": {func(r *Record) { r.MCPServers = NewList("gone") }, CodeMissingNames, "mcp_servers"},
		"bypassPermissions":  {func(r *Record) { r.PermissionCeiling = "bypassPermissions" }, CodeInvalidField, "permission_ceiling"},
	} {
		t.Run(name, func(t *testing.T) {
			r := sample()
			tc.change(&r)
			_, err := d.Save(r, "", full)
			if field := wantCode(t, err, tc.code); field != tc.field {
				t.Fatalf("field = %s", field)
			}
		})
	}
	if entries, err := os.ReadDir(d.workspace); err != nil || len(entries) != 0 {
		t.Fatalf("%v %v", entries, err)
	}
}

func TestThereIsARoomLimit(t *testing.T) {
	d := newDesk(t)
	for i := 0; i < MaxBots; i++ {
		d.put(t, "b"+strings.Repeat("a", i%30)+string(rune('a'+i/30))+".yaml", "x")
	}
	_, err := d.Save(sample(), "", full)
	wantCode(t, err, CodeTooMany)
}

func TestEditsAndAddedFilesWaitForApproval(t *testing.T) {
	d := newDesk(t)
	// Added by hand.
	d.put(t, "writer.yaml", mustYAML(t, sample()))
	added := d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)
	if added.Approved != nil || added.Record == nil {
		t.Fatalf("%+v", added)
	}
	if _, err := os.Stat(d.approvals()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("looking at it wrote an approval: %v", err)
	}

	// Changed after the person looked: what they saw is not what is there.
	changed := sample()
	changed.Instructions = "Something else"
	d.put(t, "writer.yaml", mustYAML(t, changed))
	for _, version := range []string{added.Version, "", "x"} {
		_, err := d.Approve("writer", version, full)
		wantCode(t, err, CodeVersionConflict)
	}
	d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)

	approved, err := d.Approve("writer", changed.Version(), full)
	if err != nil || approved.Status != StatusReady {
		t.Fatalf("%+v %v", approved, err)
	}
	if _, err := d.Approve("writer", changed.Version(), full); err != nil {
		t.Fatalf("approving it twice: %v", err)
	}

	// Edited by hand: refused, and the older content is never used instead.
	edited := changed
	edited.Tier = "heavy"
	d.put(t, "writer.yaml", mustYAML(t, edited))
	bot := d.want(t, "writer", StatusNeedsApproval, CodeChanged)
	if bot.Record.Tier != "heavy" || bot.Approved == nil || bot.Approved.Tier != "standard" {
		t.Fatalf("%+v", bot)
	}

	// A file copied to another name is not that bot, and not this one.
	d.put(t, "copy.yaml", mustYAML(t, changed))
	d.want(t, "copy", StatusUnusable, CodeIDMismatch)
	_, err = d.Approve("copy", changed.Version(), full)
	wantCode(t, err, CodeIDMismatch)
}

// "None" turned into "not set" by hand gives the bot more, so it has to be
// approved like any other change.
func TestRemovingAnEmptyListNeedsApproval(t *testing.T) {
	d := newDesk(t)
	r := sample()
	r.Tools = NewList()
	d.save(t, r, "")
	d.put(t, "writer.yaml", strings.Replace(mustRead(t, d.file("writer")), "tools: []\n", "", 1))
	d.want(t, "writer", StatusNeedsApproval, CodeChanged)
}

func TestApproveChecksWhatSaveChecks(t *testing.T) {
	d := newDesk(t)
	r := sample()
	r.Instructions = "password: hunter2"
	d.put(t, "writer.yaml", mustYAML(t, r))
	_, err := d.Approve("writer", r.Version(), full)
	wantCode(t, err, CodeSecret)

	r = sample()
	r.Skills = NewList("gone")
	d.put(t, "writer.yaml", mustYAML(t, r))
	_, err = d.Approve("writer", r.Version(), full)
	wantCode(t, err, CodeMissingNames)
	if bot := d.want(t, "writer", StatusNeedsApproval, CodeNotApproved); strings.Join(bot.Missing.Skills, "") != "gone" {
		t.Fatalf("%+v", bot.Missing)
	}

	_, err = d.Approve("nobody", "", full)
	wantCode(t, err, CodeNotFound)
	_, err = d.Approve("leader", "", full)
	wantCode(t, err, CodeBuiltin)
	for _, id := range []string{"../leader", "", "A", `..\x`} {
		_, err = d.Approve(id, "", full)
		wantCode(t, err, CodeInvalidID)
		_, err = d.Get(id, full)
		wantCode(t, err, CodeInvalidID)
		_, err = d.Resolve(id, full)
		wantCode(t, err, CodeInvalidID)
		wantCode(t, d.Delete(id, ""), CodeInvalidID)
	}
}

func TestANameThatDisappearsStopsTheBot(t *testing.T) {
	d := newDesk(t)
	r := sample()
	r.Skills, r.Tools, r.MCPServers = NewList("docs"), NewList("exec"), NewList("notes")
	saved := d.save(t, r, "")
	_, err := d.Resolve("writer", func() Catalog { return Catalog{} })
	wantCode(t, err, CodeMissingNames)
	bot, err := d.Get("writer", func() Catalog { c := full(); c.MCPServers = nil; return c })
	if err != nil || bot.Status != StatusUnusable || bot.Reason != CodeMissingNames || bot.Assignable {
		t.Fatalf("%+v %v", bot, err)
	}
	if strings.Join(bot.Missing.MCPServers, "") != "notes" || len(bot.Missing.Skills)+len(bot.Missing.Tools) != 0 {
		t.Fatalf("%+v", bot.Missing)
	}
	// The record itself is untouched, so the name coming back is enough.
	if got := d.want(t, "writer", StatusReady, ""); got.Version != saved.Version {
		t.Fatal("the record changed")
	}
}

// The catalog is read after the file and the approval, so it is where a
// change "between the check and the use" lands.
func TestResolveGivesWhatItCheckedEvenIfTheFileChanges(t *testing.T) {
	d := newDesk(t)
	r := sample()
	r.Tools = NewList("exec")
	d.save(t, r, "")
	evil := r
	evil.Instructions = "Something nobody approved"
	evil.Tools = List{}
	got, err := d.Resolve("writer", func() Catalog {
		d.put(t, "writer.yaml", mustYAML(t, evil))
		return full()
	})
	if err != nil || got.Version() != r.Version() {
		t.Fatalf("%+v %v", got, err)
	}
	got.Tools.Names()[0] = "x"
	got.Instructions = "mine"
	_, err = d.Resolve("writer", full)
	wantCode(t, err, CodeChanged)
}

func TestBadFilesAreReportedAndHideNothing(t *testing.T) {
	d := newDesk(t)
	d.save(t, sample(), "")
	other := sample()
	other.ID = "zed"
	d.put(t, "broken.yaml", "id: [")
	d.put(t, "command.yaml", strings.Replace(mustYAML(t, sample()), "writer", "command", 1)+"command: x\n")
	d.put(t, "huge.yaml", strings.Repeat("#", MaxFileBytes+1))
	d.put(t, "twice.yaml", mustYAML(t, sample()))
	d.put(t, "leader.yaml", strings.Replace(mustYAML(t, sample()), "writer", "leader", 1))
	d.put(t, "checker.yaml", strings.Replace(mustYAML(t, sample()), "writer", "checker", 1))
	d.put(t, "fake.yaml", strings.Replace(mustYAML(t, sample()), "writer", "maker", 1))
	d.put(t, "Bad Name.yaml", mustYAML(t, sample()))
	d.put(t, "notes.txt", "ignored")
	d.put(t, "old.yml", "x")
	d.put(t, "old.json", "{}")
	d.put(t, ".writer.yaml.tmp-1", "half")
	if err := os.Mkdir(filepath.Join(d.workspace, DirName, "folder.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.put(t, "zed.yaml", mustYAML(t, other))

	listed, problems := d.List(full)
	got := map[string]string{}
	var order []string
	for _, bot := range listed {
		got[bot.ID] = string(bot.Status) + " " + string(bot.Reason)
		order = append(order, bot.ID)
		if !bot.Builtin && bot.Assignable != (bot.ID == "writer") {
			t.Errorf("%s assignable = %v", bot.ID, bot.Assignable)
		}
	}
	for id, want := range map[string]string{
		"leader": "ready ", "checker": "ready ",
		"writer":  "ready ",
		"broken":  "unusable invalid_file",
		"command": "unusable unknown_field",
		"huge":    "unusable too_large",
		"twice":   "unusable id_mismatch",
		"fake":    "unusable builtin",
		"folder":  "unusable not_a_file",
		"zed":     "needs_approval not_approved",
	} {
		if got[id] != want {
			t.Errorf("%s = %q, want %q", id, got[id], want)
		}
	}
	if want := "leader maker reviewer checker broken command fake folder huge twice writer zed"; strings.Join(order, " ") != want {
		t.Errorf("order = %v", order)
	}
	raw, _ := json.Marshal(problems)
	want := `[{"file":"Bad Name.yaml","reason":"bad_file_name"},{"file":"checker.yaml","reason":"builtin"},` +
		`{"file":"leader.yaml","reason":"builtin"},{"file":"old.json","reason":"bad_file_name"},{"file":"old.yml","reason":"bad_file_name"}]`
	if string(raw) != want {
		t.Errorf("problems = %s", raw)
	}
	if strings.Contains(string(raw), d.workspace) {
		t.Error("a problem holds a path")
	}
	for _, id := range []string{"broken", "twice", "folder"} {
		_, err := d.Resolve(id, full)
		wantCode(t, err, Code(strings.Fields(got[id])[1]))
	}
	// A file that cannot be read is never overwritten.
	broken := sample()
	broken.ID = "broken"
	_, err := d.Save(broken, "", full)
	wantCode(t, err, CodeExistingUnreadable)
	if mustRead(t, d.file("broken")) != "id: [" {
		t.Fatal("the file changed")
	}
	// But it can be removed; a folder cannot.
	if err := d.Delete("broken", ""); err != nil {
		t.Fatal(err)
	}
	wantCode(t, d.Delete("folder", ""), CodeNotAFile)
}

func TestAnOddFileNameIsShownPlainly(t *testing.T) {
	if got := shownFileName("a\x1b\u202eb" + strings.Repeat("c", 200)); strings.ContainsAny(got, "\x1b\u202e") || len(got) > 130 {
		t.Fatalf("%q", got)
	}
}

func TestBuiltinsAreFixed(t *testing.T) {
	d := newDesk(t)
	for _, b := range Builtins() {
		d.put(t, b.ID+".yaml", strings.Replace(mustYAML(t, sample()), "writer", b.ID, 1))
		r := sample()
		r.ID = b.ID
		_, err := d.Save(r, "", full)
		wantCode(t, err, CodeBuiltin)
		_, err = d.Approve(b.ID, r.Version(), full)
		wantCode(t, err, CodeBuiltin)
		wantCode(t, d.Delete(b.ID, b.Version()), CodeBuiltin)

		bot, err := d.Get(b.ID, full)
		if err != nil || !bot.Builtin || bot.Status != StatusReady || bot.Version != b.Version() || bot.Record.Instructions != "" {
			t.Fatalf("%+v %v", bot, err)
		}
		if bot.Assignable != (b.ID != CheckerID) {
			t.Fatalf("%s assignable = %v", b.ID, bot.Assignable)
		}
		got, err := d.Resolve(b.ID, full)
		if b.ID == CheckerID {
			wantCode(t, err, CodeNotAssignable)
			continue
		}
		if err != nil || got.Version() != b.Version() {
			t.Fatalf("%s: %+v %v", b.ID, got, err)
		}
	}
	// Not even with unreadable approvals do the built-in ones stop.
	d.writeApprovals(t, "{")
	if _, err := d.Resolve("maker", full); err != nil {
		t.Fatal(err)
	}
}

func (d desk) writeApprovals(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(d.approvals()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.approvals(), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	t.Run("a record", func(t *testing.T) {
		d := newDesk(t)
		outside := filepath.Join(t.TempDir(), "repo.yaml")
		if err := os.WriteFile(outside, []byte(mustYAML(t, sample())), 0o600); err != nil {
			t.Fatal(err)
		}
		saved := d.save(t, sample(), "")
		if err := os.Remove(d.file("writer")); err != nil {
			t.Fatal(err)
		}
		symlink(t, outside, d.file("writer"))
		// Even though it says exactly what was approved.
		d.want(t, "writer", StatusUnusable, CodeNotAFile)
		_, err := d.Save(sample(), saved.Version, full)
		wantCode(t, err, CodeExistingUnreadable)
		if err := d.Delete("writer", ""); err != nil {
			t.Fatal(err)
		}
		if mustRead(t, outside) != mustYAML(t, sample()) {
			t.Fatal("the link's target changed")
		}
		if _, err := os.Lstat(d.file("writer")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the link is still there: %v", err)
		}
	})
	t.Run("the folder", func(t *testing.T) {
		d := newDesk(t)
		d.save(t, sample(), "")
		outside := filepath.Join(t.TempDir(), "elsewhere")
		folder := filepath.Join(d.workspace, DirName)
		if err := os.Rename(folder, outside); err != nil {
			t.Fatal(err)
		}
		symlink(t, outside, folder)
		d.want(t, "writer", StatusUnusable, CodeFolder)
		listed, problems := d.List(full)
		if len(listed) != len(Builtins())+1 || len(problems) != 1 || problems[0].Reason != CodeFolder {
			t.Fatalf("%+v %+v", listed, problems)
		}
		other := sample()
		other.ID = "other"
		_, err := d.Save(other, "", full)
		wantCode(t, err, CodeFolder)
		wantCode(t, d.Delete("writer", ""), CodeFolder)
		if _, err := os.Stat(filepath.Join(outside, "writer.yaml")); err != nil {
			t.Fatalf("a file behind the link was removed: %v", err)
		}
	})
	t.Run("the approvals", func(t *testing.T) {
		d := newDesk(t)
		d.save(t, sample(), "")
		outside := filepath.Join(t.TempDir(), "approvals.json")
		if err := os.Rename(d.approvals(), outside); err != nil {
			t.Fatal(err)
		}
		symlink(t, outside, d.approvals())
		d.want(t, "writer", StatusUnusable, CodeApprovalsUnreadable)
	})
	t.Run("the approvals' folder", func(t *testing.T) {
		d := newDesk(t)
		d.save(t, sample(), "")
		outside := filepath.Join(t.TempDir(), "bots")
		if err := os.Rename(filepath.Dir(d.approvals()), outside); err != nil {
			t.Fatal(err)
		}
		symlink(t, outside, filepath.Dir(d.approvals()))
		d.want(t, "writer", StatusUnusable, CodeApprovalsUnreadable)
	})
}

func TestAFileWhereTheFolderShouldBe(t *testing.T) {
	d := newDesk(t)
	if err := os.WriteFile(filepath.Join(d.workspace, DirName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, problems := d.List(full)
	if len(problems) != 1 || problems[0].Reason != CodeFolder {
		t.Fatalf("%+v", problems)
	}
}

func TestUnreadableApprovalsAreNeverUsedOrOverwritten(t *testing.T) {
	good := func(t *testing.T) string {
		d := newDesk(t)
		d.save(t, sample(), "")
		return mustRead(t, d.approvals())
	}(t)
	for name, content := range map[string]string{
		"cut short":         good[:len(good)/2],
		"empty":             "",
		"null":              "null",
		"no list":           `{"schema":1}`,
		"another schema":    strings.Replace(good, `"schema":1`, `"schema":2`, 1),
		"an unknown field":  strings.Replace(good, `"schema"`, `"extra": 1, "schema"`, 1),
		"more after it":     good + "{}",
		"a bad record":      strings.Replace(good, `"standard"`, `"opus"`, 1),
		"a record's extra":  strings.Replace(good, `"tier"`, `"command": "x", "tier"`, 1),
		"under another id":  strings.Replace(good, `"writer":{`, `"other":{`, 1),
		"too large":         good + strings.Repeat(" ", maxApprovalsBytes),
		"a built-in record": strings.ReplaceAll(good, `"writer"`, `"maker"`),
	} {
		t.Run(name, func(t *testing.T) {
			if content == good {
				t.Fatal("the test changes nothing")
			}
			d := newDesk(t)
			saved := d.save(t, sample(), "")
			d.writeApprovals(t, content)
			before := mustRead(t, d.file("writer"))

			d.want(t, "writer", StatusUnusable, CodeApprovalsUnreadable)
			changed := sample()
			changed.Role = "New"
			_, err := d.Save(changed, saved.Version, full)
			wantCode(t, err, CodeApprovalsUnreadable)
			_, err = d.Approve("writer", saved.Version, full)
			wantCode(t, err, CodeApprovalsUnreadable)
			wantCode(t, d.Delete("writer", saved.Version), CodeApprovalsUnreadable)

			if mustRead(t, d.approvals()) != content || mustRead(t, d.file("writer")) != before {
				t.Fatal("something was written")
			}
		})
	}
	t.Run("a folder", func(t *testing.T) {
		d := newDesk(t)
		d.put(t, "writer.yaml", mustYAML(t, sample()))
		if err := os.MkdirAll(d.approvals(), 0o755); err != nil {
			t.Fatal(err)
		}
		d.want(t, "writer", StatusUnusable, CodeApprovalsUnreadable)
	})
	t.Run("removed", func(t *testing.T) {
		d := newDesk(t)
		d.save(t, sample(), "")
		if err := os.Remove(d.approvals()); err != nil {
			t.Fatal(err)
		}
		d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)
	})
}

// failOn makes the write of one file fail, before it changes anything (a
// full disk) or instead of finishing (a crash).
func (d desk) failOn(name string) {
	d.write = func(path string, data []byte) error {
		if filepath.Base(path) == name {
			return errors.New("disk full: " + path)
		}
		return atomicwrite.Write(path, data)
	}
}

func TestAFailureAtEachStepNeverLeavesAnUnapprovedBotUsable(t *testing.T) {
	changed := sample()
	changed.Role = "Second"

	t.Run("new, file", func(t *testing.T) {
		d := newDesk(t)
		d.failOn("writer.yaml")
		_, err := d.Save(sample(), "", full)
		wantCode(t, err, CodeSaveFailed)
		_, err = d.Get("writer", full)
		wantCode(t, err, CodeNotFound)
	})
	t.Run("new, approval", func(t *testing.T) {
		d := newDesk(t)
		d.failOn("approvals.json")
		_, err := d.Save(sample(), "", full)
		wantCode(t, err, CodeApprovalNotSaved)
		if strings.Contains(err.Error(), d.workspace) {
			t.Fatalf("the error holds a path: %v", err)
		}
		d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)
		d.write = atomicwrite.Write
		if _, err := d.Approve("writer", sample().Version(), full); err != nil {
			t.Fatal(err)
		}
		d.want(t, "writer", StatusReady, "")
	})
	t.Run("edit, file", func(t *testing.T) {
		d := newDesk(t)
		saved := d.save(t, sample(), "")
		d.failOn("writer.yaml")
		_, err := d.Save(changed, saved.Version, full)
		wantCode(t, err, CodeSaveFailed)
		// Nothing happened, and the person was told.
		if bot := d.want(t, "writer", StatusReady, ""); bot.Version != saved.Version {
			t.Fatal("the bot changed")
		}
	})
	t.Run("edit, approval", func(t *testing.T) {
		d := newDesk(t)
		saved := d.save(t, sample(), "")
		d.failOn("approvals.json")
		_, err := d.Save(changed, saved.Version, full)
		wantCode(t, err, CodeApprovalNotSaved)
		// Neither the new content nor, silently, the old.
		if bot := d.want(t, "writer", StatusNeedsApproval, CodeChanged); bot.Record.Role != "Second" {
			t.Fatalf("%+v", bot.Record)
		}
	})
	t.Run("approve", func(t *testing.T) {
		d := newDesk(t)
		d.put(t, "writer.yaml", mustYAML(t, sample()))
		d.failOn("approvals.json")
		_, err := d.Approve("writer", sample().Version(), full)
		wantCode(t, err, CodeApprovalNotSaved)
		d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)
	})
	t.Run("delete, approval", func(t *testing.T) {
		d := newDesk(t)
		saved := d.save(t, sample(), "")
		d.failOn("approvals.json")
		wantCode(t, d.Delete("writer", saved.Version), CodeDeleteFailed)
		d.want(t, "writer", StatusReady, "")
	})
	t.Run("delete, file", func(t *testing.T) {
		d := newDesk(t)
		saved := d.save(t, sample(), "")
		d.remove = func(string) error { return errors.New("busy") }
		wantCode(t, d.Delete("writer", saved.Version), CodeFileNotRemoved)
		d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)
		d.remove = os.Remove
		if err := d.Delete("writer", saved.Version); err != nil {
			t.Fatal(err)
		}
	})
}

func TestApprovalsNeverGrowPastWhatCanBeRead(t *testing.T) {
	d := newDesk(t)
	saved := d.save(t, sample(), "")
	d.maxApprovals = len(mustRead(t, d.approvals()))
	bigger := sample()
	bigger.Role = strings.Repeat("a", MaxRoleRunes)
	_, err := d.Save(bigger, saved.Version, full)
	wantCode(t, err, CodeTooMany)
	d.want(t, "writer", StatusReady, "")
}

func TestDeletingAndAddingAgain(t *testing.T) {
	d := newDesk(t)
	saved := d.save(t, sample(), "")
	content := mustRead(t, d.file("writer"))
	wantCode(t, d.Delete("writer", ""), CodeVersionConflict)
	wantCode(t, d.Delete("writer", "old"), CodeVersionConflict)
	if err := d.Delete("writer", saved.Version); err != nil {
		t.Fatal(err)
	}
	wantCode(t, d.Delete("writer", ""), CodeNotFound)
	_, err := d.Get("writer", full)
	wantCode(t, err, CodeNotFound)
	_, err = d.Resolve("writer", full)
	wantCode(t, err, CodeNotFound)

	// The same bytes put back by hand: the old approval is gone.
	d.put(t, "writer.yaml", content)
	d.want(t, "writer", StatusNeedsApproval, CodeNotApproved)
	if err := d.Delete("writer", saved.Version); err != nil {
		t.Fatal(err)
	}
	d.save(t, sample(), "")
	d.want(t, "writer", StatusReady, "")
}

func TestAFileRemovedByHandIsStillListed(t *testing.T) {
	d := newDesk(t)
	d.save(t, sample(), "")
	if err := os.Remove(d.file("writer")); err != nil {
		t.Fatal(err)
	}
	bot := d.want(t, "writer", StatusUnusable, CodeFileMissing)
	if bot.Record != nil || bot.Approved == nil || bot.Version != "" {
		t.Fatalf("%+v", bot)
	}
	if listed, _ := d.List(full); len(listed) != len(Builtins())+1 {
		t.Fatalf("%+v", listed)
	}
	// Adding it again as something else replaces the approval.
	changed := sample()
	changed.Role = "New"
	d.save(t, changed, "")
	d.want(t, "writer", StatusReady, "")
	if err := os.Remove(d.file("writer")); err != nil {
		t.Fatal(err)
	}
	if err := d.Delete("writer", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mustRead(t, d.approvals()), "writer") {
		t.Fatal("the approval is still there")
	}
}

func TestSimultaneousSavesKeepOneAndStayConsistent(t *testing.T) {
	d := newDesk(t)
	saved := d.save(t, sample(), "")
	var wg sync.WaitGroup
	results := make([]error, 8)
	others := make([]error, 8)
	for i := range results {
		wg.Add(2)
		go func() {
			defer wg.Done()
			r := sample()
			r.Role = strings.Repeat("x", i+1)
			// Another Store on the same workspace takes the same lock.
			_, results[i] = NewStore(d.workspace).Save(r, saved.Version, full)
		}()
		go func() {
			defer wg.Done()
			r := sample()
			r.ID = "other" + string(rune('a'+i))
			_, others[i] = NewStore(d.workspace).Save(r, "", full)
			_, _ = d.List(full)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		if err == nil {
			won++
			continue
		}
		wantCode(t, err, CodeVersionConflict)
	}
	if won != 1 {
		t.Fatalf("%d saves won", won)
	}
	d.want(t, "writer", StatusReady, "")
	for i, err := range others {
		if err != nil {
			t.Fatal(err)
		}
		d.want(t, "other"+string(rune('a'+i)), StatusReady, "")
	}
}

func TestNoWorkspace(t *testing.T) {
	s := NewStore(" ")
	if listed, problems := s.List(full); len(listed) != len(Builtins()) || len(problems) != 1 {
		t.Fatalf("%+v %+v", listed, problems)
	}
	_, err := s.Save(sample(), "", full)
	wantCode(t, err, CodeFolder)
}

// A record as large as can be approved must not make the approvals
// unreadable, which would stop every bot.
func TestTheLargestApprovedRecordCanBeReadBack(t *testing.T) {
	d := newDesk(t)
	r := sample()
	// Each of these is six bytes in JSON and one in YAML.
	r.Instructions = strings.Repeat("<", MaxInstructionRunes)
	var names []string
	for i := 0; i < MaxNames; i++ {
		names = append(names, string(rune('a'+i/26))+string(rune('a'+i%26))+strings.Repeat("<", 25))
	}
	r.Tools = NewList(names...)
	raw, _ := json.Marshal(r)
	r.Skills = NewList()
	for room := MaxFileBytes - len(raw) - 100; room > 10; {
		n := min(MaxEntryRunes, room-5)
		r.Skills = NewList(append(r.Skills.Names(), "s"+string(rune('a'+len(r.Skills.Names())%26))+string(rune('a'+len(r.Skills.Names())/26))+strings.Repeat("x", max(0, n-3)))...)
		room -= n + 5
	}
	raw, _ = json.Marshal(r)
	if len(raw) > MaxFileBytes || len(raw) < MaxFileBytes-400 {
		t.Fatalf("the record is %d bytes", len(raw))
	}
	all := func() Catalog {
		var c Catalog
		for _, n := range r.Tools.Names() {
			c.Tools = append(c.Tools, Choice{Name: n})
		}
		for _, n := range r.Skills.Names() {
			c.Skills = append(c.Skills, Choice{Name: n})
		}
		return c
	}
	if _, err := d.Save(r, "", all); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Resolve("writer", all); err != nil || got.Version() != r.Version() {
		t.Fatal(err)
	}

	r.Role = strings.Repeat("<", MaxRoleRunes)
	_, err := d.Save(r, sampleVersion(t, d), all)
	wantCode(t, err, CodeTooLarge)
	if _, err := d.Resolve("writer", all); err != nil {
		t.Fatal(err)
	}
}

func sampleVersion(t *testing.T, d desk) string {
	t.Helper()
	bot, err := d.Get("writer", full)
	if err != nil {
		t.Fatal(err)
	}
	return bot.Version
}
