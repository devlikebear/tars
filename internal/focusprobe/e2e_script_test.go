package focusprobe

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

const scriptGoal = "@Browser http://127.0.0.1:5199/ the list shows three items"

func TestE2EScriptTool(t *testing.T) {
	ctx := context.Background()
	repo, _ := focusReviewRepo(t)
	gitPath := os.Getenv("PATH")
	noAgentBrowser(t)
	if got := E2EScriptTool(ctx, repo); got != "" {
		t.Fatalf("nothing to write a script with: %q", got)
	}
	if E2EScriptTool(ctx, "") != "" {
		t.Fatal("no folder, a tool")
	}
	// agent-browser in the repository's own node_modules.
	bin := filepath.Join(repo, "node_modules", ".bin", "agent-browser")
	writeRepoFile(t, repo, "node_modules/.bin/agent-browser", "#!/bin/sh\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := E2EScriptTool(ctx, repo); got != focuspipeline.ScriptToolAgentBrowser {
		t.Fatalf("tool = %q", got)
	}
	// Playwright wins, also when asked from a sub folder.
	t.Setenv("PATH", gitPath) // the sub folder is told from its repository by git
	t.Setenv("PATH", t.TempDir()+string(os.PathListSeparator)+gitPath)
	writeRepoFile(t, repo, "playwright.config.ts", "export default {}\n")
	writeRepoFile(t, repo, "web/keep.txt", "x")
	if got := E2EScriptTool(ctx, filepath.Join(repo, "web")); got != focuspipeline.ScriptToolPlaywright {
		t.Fatalf("tool = %q", got)
	}
}

func TestReadE2EScripts(t *testing.T) {
	ctx := context.Background()
	repo, _ := focusReviewRepo(t)
	if got, _ := ReadE2EScripts(ctx, repo); got != nil {
		t.Fatalf("no file, scripts = %+v", got)
	}
	if got, top := ReadE2EScripts(ctx, t.TempDir()); got != nil || top != "" {
		t.Fatalf("not a repository: %+v %q", got, top)
	}
	writeRepoFile(t, repo, "e2e/list.spec.ts", "await page.goto('http://127.0.0.1:5199/')\n")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "e2e", "link.spec.ts")); err != nil {
		t.Skip("no symlinks here")
	}
	writeRepoFile(t, repo, focuspipeline.E2EScriptsFile, `{"scripts":[
	  {"goal":"`+scriptGoal+`","script":"e2e/list.spec.ts","command":"npx playwright test e2e/list.spec.ts"},
	  {"goal":"  `+scriptGoal+`","script":"e2e/list.spec.ts","command":"dup"},
	  {"goal":"gone","script":"e2e/gone.spec.ts","command":"x"},
	  {"goal":"escape","script":"../x.sh","command":"x"},
	  {"goal":"abs","script":"/etc/passwd","command":"x"},
	  {"goal":"git","script":".git/config","command":"x"},
	  {"goal":"multi","script":"e2e/list.spec.ts","command":"a\nb"},
	  {"goal":"nocmd","script":"e2e/list.spec.ts","command":" "},
	  {"goal":"","script":"e2e/list.spec.ts","command":"x"}
	]}`)
	got := ReadRepoE2EScripts(ctx, repo)
	if len(got) != 1 || got[0].Script != "e2e/list.spec.ts" || got[0].Goal != scriptGoal {
		t.Fatalf("scripts = %+v", got)
	}
	writeRepoFile(t, repo, focuspipeline.E2EScriptsFile, `{"scripts":[{"goal":"link","script":"e2e/link.spec.ts","command":"x"}]}`)
	if got := ReadRepoE2EScripts(ctx, repo); got != nil {
		t.Fatalf("a link out of the repository counted: %+v", got)
	}
	writeRepoFile(t, repo, focuspipeline.E2EScriptsFile, `not json`)
	if got := ReadRepoE2EScripts(ctx, repo); got != nil {
		t.Fatalf("malformed: %+v", got)
	}
}

func TestScriptNewAndMentions(t *testing.T) {
	ctx := context.Background()
	repo, _ := focusReviewRepo(t)
	writeRepoFile(t, repo, "e2e/old.spec.ts", "old http://127.0.0.1:5199/\n")
	before, err := WorkTreeFiles(ctx, repo)
	if err != nil || !before["b.go"] || !before["e2e/old.spec.ts"] {
		t.Fatalf("before = %v %v", before, err)
	}
	writeRepoFile(t, repo, "e2e/new.spec.ts", "await page.goto('http://127.0.0.1:5199/')\n")
	writeRepoFile(t, repo, ".gitignore", "hidden.spec.ts\n")
	writeRepoFile(t, repo, "hidden.spec.ts", "x")
	if !ScriptNew(ctx, repo, before, "e2e/new.spec.ts") {
		t.Fatal("a new file was not new")
	}
	for name, script := range map[string]string{
		"was there before": "e2e/old.spec.ts", "tracked and old": "b.go", "ignored": "hidden.spec.ts",
		"missing": "e2e/none.spec.ts", "escapes": "../new.spec.ts", "empty": "",
	} {
		if ScriptNew(ctx, repo, before, script) {
			t.Fatalf("%s counted as new", name)
		}
	}
	if ScriptNew(ctx, repo, nil, "e2e/new.spec.ts") {
		t.Fatal("no before-state, still new")
	}
	if !ScriptMentions(repo, "e2e/new.spec.ts", "http://127.0.0.1:5199/") || ScriptMentions(repo, "e2e/new.spec.ts", "http://127.0.0.1:1/") ||
		ScriptMentions(repo, "e2e/none.spec.ts", "x") || ScriptMentions(repo, "e2e/new.spec.ts", " ") {
		t.Fatal("ScriptMentions is wrong")
	}
}

func TestScriptHashAndRunFolder(t *testing.T) {
	ctx := context.Background()
	repo, _ := focusReviewRepo(t)
	writeRepoFile(t, repo, "e2e/a.sh", "echo http://127.0.0.1:5199/\n")
	h1 := ScriptHash(repo, "e2e/a.sh")
	if len(h1) != 64 || ScriptHash(repo, "e2e/none.sh") != "" || ScriptHash(repo, "../x") != "" {
		t.Fatalf("hash = %q", h1)
	}
	writeRepoFile(t, repo, focuspipeline.E2EScriptsFile, `{"scripts":[{"goal":"g","script":"e2e/a.sh","command":"sh e2e/a.sh","hash":"forged"}]}`)
	if got, _ := ReadE2EScripts(ctx, repo); len(got) != 1 || got[0].Hash != h1 {
		t.Fatalf("the list's hash was taken: %+v", got)
	}
	writeRepoFile(t, repo, "e2e/a.sh", "exit 0\n")
	if ScriptHash(repo, "e2e/a.sh") == h1 {
		t.Fatal("an edited script kept its hash")
	}
	writeRepoFile(t, repo, "web/keep.txt", "x")
	if got := ScriptRunFolder(filepath.Join(repo, "web"), repo); got != ".." {
		t.Fatalf("run folder = %q", got)
	}
	if ScriptRunFolder(repo, repo) != "." || ScriptRunFolder("", repo) != "." || ScriptRunFolder(filepath.Join(repo, "gone"), repo) != "." {
		t.Fatal("run folder fallbacks")
	}
}
