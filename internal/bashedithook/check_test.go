package bashedithook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

func TestCheckBlocks(t *testing.T) {
	cwd := t.TempDir()
	// An unquoted backslash is an escape to the shell, so Windows paths go
	// in with forward slashes, as a bash on Windows writes them.
	slashed := filepath.ToSlash(cwd)
	cases := []struct {
		name, command, want string
	}{
		{"sed -i", `sed -i 's/a/b/' main.go`, "sed -i"},
		{"sed -i with bsd suffix", `sed -i '' 's/a/b/' main.go`, "sed -i"},
		{"sed -i.bak", `sed -i.bak -e 's/a/b/' main.go`, "sed -i"},
		{"sed flag cluster", `sed -Ei 's/a/b/' main.go`, "sed -i"},
		{"sed --in-place", `sed --in-place 's/a/b/' main.go`, "sed -i"},
		{"gsed full path", `/opt/homebrew/bin/gsed -i 's/a/b/' x`, "sed -i"},
		{"perl -pi -e", `perl -pi -e 's/a/b/' main.go`, "perl -i"},
		{"perl -i.bak", `perl -i.bak -pe 's/a/b/' main.go`, "perl -i"},
		{"cat heredoc into file", "cat <<'EOF' > notes.md\nhello\nEOF", "cat >"},
		{"cat into file heredoc", "cat > notes.md <<EOF\nhello\nEOF", "cat >"},
		{"cat append heredoc", "cat >> notes.md <<EOF\nhello\nEOF", "cat >"},
		{"tee heredoc", "tee notes.md <<EOF\nhello\nEOF", "tee notes.md"},
		{"tee -a heredoc", "tee -a notes.md >/dev/null <<EOF\nhello\nEOF", "tee notes.md"},
		{"echo redirect", `echo "package x" > x.go`, "echo"},
		{"echo append", `echo line >> notes.md`, "echo"},
		{"printf redirect", `printf '%s\n' a b > list.txt`, "printf"},
		{"echo after &&", `go build ./... && echo done > status.txt`, "echo"},
		{"echo after ;", `true; echo x > a.txt`, "echo"},
		{"echo in pipeline", `false || echo x > a.txt | cat`, "echo"},
		{"python heredoc open w", "python3 - <<'EOF'\np='a.go'\ns=open(p).read()\nopen(p,'w').write(s)\nEOF", "python3"},
		{"python heredoc no dash", "python3 <<'EOF'\nwith open('a.go', \"a\") as f: f.write('x')\nEOF", "python3"},
		{"python -c mode keyword", `python3 -c "open('a.go', mode='w').write('x')"`, "python3"},
		{"python write_text", `python -c 'from pathlib import Path; Path("a").write_text("x")'`, "python"},
		{"python3.12", `python3.12 -c "open('a','x')"`, "python3.12"},
		// The helper-function edit reported from dogfooding on 2026-12-06.
		{"python heredoc helper function", "python3 - <<'EOF'\ndef edit(p, old, new):\n    s=open(p).read(); assert s.count(old)==1; open(p,'w').write(s.replace(old,new))\nedit('internal/x.go', 'a', 'b')\nEOF", "python3"},
		{"python open double-quoted w", "python3 - <<'EOF'\ns=open(p).read()\nopen(p,\"w\").write(s)\nEOF", "python3"},
		{"python open mode keyword in heredoc", "python3 - <<'EOF'\nopen(p, mode='w').write(s)\nEOF", "python3"},
		{"python Path write_text in heredoc", "python3 - <<'EOF'\nfrom pathlib import Path\nPath(p).write_text(s)\nEOF", "python3"},
		{"python with open w as f", "python3 - <<'EOF'\nwith open(p,'w') as f: f.write(s)\nEOF", "python3"},
		{"python open w with encoding", "python3 - <<'EOF'\nopen(p, 'w', encoding='utf-8').write(s)\nEOF", "python3"},
		// Wrappers, stdin and nested shells.
		{"uv run python heredoc", "uv run python3 - <<'EOF'\nopen(p,'w').write(s)\nEOF", "python3"},
		{"uv run with option", "uv run --with rich python3 - <<'EOF'\nopen(p,'w').write(s)\nEOF", "python3"},
		{"env python heredoc", "/usr/bin/env PYTHONUTF8=1 python3 - <<'EOF'\nopen(p,'w').write(s)\nEOF", "python3"},
		{"timeout python heredoc", "timeout 30 python3 - <<'EOF'\nopen(p,'w').write(s)\nEOF", "python3"},
		{"nice nohup python -c", `nice -n 5 nohup python3 -c "open('a','w')"`, "python3"},
		{"command node -e", `command node -e "require('fs').writeFileSync('a','x')"`, "node"},
		{"python /dev/stdin", "python3 /dev/stdin <<'EOF'\nopen(p,'w').write(s)\nEOF", "python3"},
		{"cat heredoc piped to python", "cat <<'EOF' | python3 -\nopen(p,'w').write(s)\nEOF", "python3"},
		{"cat heredoc piped to python no dash", "cat <<'EOF' | python3\nopen(p,'w').write(s)\nEOF", "python3"},
		{"echo piped to python", `echo "open('a','w').write('x')" | python3`, "python3"},
		{"bash -c python heredoc", "bash -c \"python3 - <<'EOF'\nopen(p,'w').write(s)\nEOF\"", "python3"},
		{"sh -c sed -i", `sh -c "sed -i 's/a/b/' x.go"`, "sed -i"},
		{"bash -lc cat into file", `bash -lc 'cat > notes.md <<EOF
hi
EOF'`, "cat >"},
		{"node writeFileSync", `node -e "require('fs').writeFileSync('a.js','x')"`, "node"},
		{"ruby File.write", `ruby -e 'File.write("a.rb", "x")'`, "ruby"},
		{"ruby File.open w", `ruby -e 'File.open("a.rb", "w") { |f| f << "x" }'`, "ruby"},
		{"perl -e open >", `perl -e 'open(my $fh, ">", "a.txt"); print $fh "x"'`, "perl"},
		{"perl -e open no parens", `perl -e 'open my $fh, ">>", "a.txt"; print $fh 1'`, "perl"},
		{"perl -ne cluster", `perl -ne 'open(F, ">out.txt")' in.txt`, "perl"},
		{"cd into cwd", "cd " + slashed + "; go test ./...", "already"},
		{"cd into cwd &&", "cd '" + slashed + "' && git status", "already"},
		{"cd dot", "cd . && ls", "already"},
		{"cd cwd trailing slash", "cd " + slashed + "/ && ls", "already"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, blocked := Check(tc.command, cwd)
			if !blocked {
				t.Fatalf("Check(%q) allowed, want blocked", tc.command)
			}
			if !strings.Contains(reason, tc.want) {
				t.Fatalf("reason %q does not mention %q", reason, tc.want)
			}
			if tc.want != "already" && !strings.Contains(reason, "Edit tool") {
				t.Fatalf("reason %q does not name the Edit tool", reason)
			}
			if tc.want == "already" && !strings.Contains(reason, "without the leading `cd`") {
				t.Fatalf("reason %q does not say to drop the cd", reason)
			}
		})
	}
}

func TestCheckAllows(t *testing.T) {
	cwd := t.TempDir()
	other := t.TempDir()
	cases := []struct{ name, command string }{
		{"empty", ""},
		{"git commit -F -", "git commit -F - <<'EOF'\nfeat: x\n\nbody\nEOF"},
		{"git commit -m cat heredoc", "git commit -m \"$(cat <<'EOF'\nfeat: x\nEOF\n)\""},
		{"gh pr create body-file", "gh pr create --title t --body-file - <<'EOF'\nbody\nEOF"},
		{"psql heredoc", "psql <<EOF\nselect 1;\nEOF"},
		{"redirect to dev null", `echo x > /dev/null`},
		{"stderr to file", `echo x 2> err.log`},
		{"redirect to tmp", `echo x > /tmp/scratch.txt`},
		{"redirect to TMPDIR", `echo x > "$TMPDIR/scratch.txt"`},
		{"redirect to mktemp var", `f=$(mktemp); echo x > "$f"`},
		{"cat heredoc to tmp", "cat > /tmp/in.json <<EOF\n{}\nEOF"},
		{"cat file copy", `cat a.txt b.txt > both.txt`},
		{"cat read", `cat main.go`},
		{"go test", `go test ./... 2>&1 | tail -20`},
		{"make with output file", `make build > build.log 2>&1`},
		{"go test tee log", `go test ./... | tee test.log`},
		{"git status chain", `git status && git diff --stat; git log -1`},
		{"sed read only", `sed -n '1,20p' main.go`},
		{"sed script mentions -i", `sed -n 's/-i/x/p' main.go`},
		{"sed stdin pipeline", `echo a | sed 's/a/b/'`},
		{"perl read only", `perl -ne 'print if /x/' main.go`},
		{"perl include path", `perl -Ilib -e 'print 1'`},
		{"python read", `python3 -c "print(open('a.go').read())"`},
		{"python read explicit mode", `python3 -c "open('a.go', 'r').read()"`},
		{"python script file with heredoc input", "python3 tool.py <<EOF\nopen('a','w')\nEOF"},
		{"python json tool", `python3 -m json.tool data.json`},
		{"python heredoc read only", "python3 - <<'EOF'\nprint(open(p).read())\nEOF"},
		{"python heredoc read in helper", "python3 - <<'EOF'\ndef show(p):\n    s=open(p).read(); print(s.count('a'))\nshow('a.go')\nEOF"},
		{"uv run pytest", `uv run pytest -q`},
		{"env go test", `env CGO_ENABLED=0 go test ./...`},
		{"timeout make test", `timeout 600 make test`},
		{"cat file piped to python -c", `cat data.json | python3 -c "import json,sys; print(json.load(sys.stdin))"`},
		{"echo json piped to json tool", `echo '{"a":1}' | python3 -m json.tool`},
		{"cat heredoc piped to python script file", "cat <<'EOF' | python3 tool.py\nopen('a','w')\nEOF"},
		{"cat heredoc piped to grep", "cat <<'EOF' | grep w\nopen(p,'w')\nEOF"},
		{"bash -c make", `bash -c "make test"`},
		{"sh -c variable", `sh -c "$CMD"`},
		{"command -v python3", `command -v python3`},
		{"node print", `node -e "console.log(1)"`},
		{"cd elsewhere", "cd " + other + " && ls"},
		{"cd subfolder", "cd frontend && npm test"},
		{"cd home", "cd ~ && ls"},
		{"cd variable", `cd "$DIR" && ls`},
		{"cd later in line", "ls; cd " + cwd},
		{"unparsable", `echo "unterminated`},
		{"echo plain", `echo hello`},
		{"echo quoted redirect text", `echo "a > b.txt"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if reason, blocked := Check(tc.command, cwd); blocked {
				t.Fatalf("Check(%q) blocked: %s", tc.command, reason)
			}
		})
	}
}

func TestShellNestingIsBounded(t *testing.T) {
	file, err := parse(`sh -c "sed -i 's/a/b/' x.go"`)
	if err != nil {
		t.Fatal(err)
	}
	if why := checkFile(file, maxShellNesting); why != "" {
		t.Fatalf("a shell past the nesting bound was read: %s", why)
	}
	if why := checkFile(file, 0); why == "" {
		t.Fatal("a shell inside the bound was not read")
	}
}

func TestUnwrapCommandEdges(t *testing.T) {
	for _, command := range []string{"env", "timeout", "uv", "uv pip install x", "nohup --", "env -u HOME -- python3", "timeout --signal KILL 5 python3", "exec -a name python3"} {
		file, err := parse(command)
		if err != nil {
			t.Fatal(err)
		}
		call := file.Stmts[0].Cmd.(*syntax.CallExpr)
		base, _, ok := unwrapCommand(call.Args)
		want := strings.HasSuffix(command, "python3")
		if got := ok && base == "python3"; got != want {
			t.Errorf("unwrapCommand(%q) = %q, %v", command, base, ok)
		}
	}
}

func TestCheckCDWithoutCwd(t *testing.T) {
	if _, blocked := Check("cd . && ls", ""); blocked {
		t.Fatal("cd rule ran without a cwd")
	}
}

func TestCheckCDThroughSymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if _, blocked := Check("cd "+filepath.ToSlash(link)+" && ls", real); !blocked {
		t.Fatal("cd through a symlink to cwd was allowed")
	}
}

func TestRun(t *testing.T) {
	encode := func(tool, command, cwd string) *bytes.Buffer {
		payload := map[string]any{"tool_name": tool, "cwd": cwd, "tool_input": map[string]string{"command": command}}
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.NewBuffer(data)
	}
	var stderr bytes.Buffer
	if code := Run(encode("Bash", `sed -i 's/a/b/' x`, "/work"), &stderr); code != BlockExit {
		t.Fatalf("exit = %d, want %d", code, BlockExit)
	}
	if !strings.Contains(stderr.String(), "Edit tool") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	stderr.Reset()
	if code := Run(encode("Bash", "go test ./...", "/work"), &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("allowed command: exit %d stderr %q", code, stderr.String())
	}
	if code := Run(encode("Edit", `sed -i x y`, "/work"), &stderr); code != 0 {
		t.Fatalf("non-Bash tool: exit %d", code)
	}
	if code := Run(strings.NewReader("not json"), &stderr); code != 0 {
		t.Fatalf("bad input: exit %d", code)
	}
}

func TestWriteMode(t *testing.T) {
	for value, want := range map[string]bool{
		"w": true, "wb": true, "a": true, "a+": true, "r+": true, "x": true, ">": true, ">>": true, "+<": true, ">out.txt": true,
		"r": false, "rb": false, "": false, "a.txt": false, "data": false, "<": false,
	} {
		if got := writeMode(value); got != want {
			t.Errorf("writeMode(%q) = %v, want %v", value, got, want)
		}
	}
}
