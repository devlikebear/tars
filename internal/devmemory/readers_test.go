package devmemory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadClaudeCode(t *testing.T) {
	f := newFixture(t)
	cwd := f.dir(t, "repos", "app")
	normal := claudeLines(t, claudeOpts{id: "s1", cwd: cwd, users: 2})
	tests := []struct {
		name  string
		lines []string
		cut   string // appended with no newline
		check func(t *testing.T, read FileRead, size int64)
	}{
		{
			name:  "user, assistant and tool results in order",
			lines: normal,
			check: func(t *testing.T, read FileRead, _ int64) {
				if len(read.Sessions) != 1 {
					t.Fatalf("sessions = %d", len(read.Sessions))
				}
				s := read.Sessions[0]
				if s.Tool != ToolClaudeCode || s.ID != "s1" || s.CWD != cwd || s.Branch != "feat/x" || s.TARSRun {
					t.Fatalf("session = %+v", s)
				}
				roles := []Role{}
				for _, e := range s.Entries {
					roles = append(roles, e.Role)
				}
				want := []Role{RoleUser, RoleAssistant, RoleTool, RoleUser, RoleAssistant, RoleTool}
				if len(roles) != len(want) {
					t.Fatalf("roles = %v", roles)
				}
				for i := range want {
					if roles[i] != want[i] {
						t.Fatalf("roles = %v", roles)
					}
				}
				tool := s.Entries[2]
				if tool.Tool != "Bash" || !tool.Failed || tool.Text != "FAIL step" {
					t.Fatalf("tool entry = %+v", tool)
				}
				if s.Start.IsZero() || !s.End.After(s.Start) {
					t.Fatalf("start %v end %v", s.Start, s.End)
				}
			},
		},
		{
			name:  "sidechain lines are skipped",
			lines: append(append([]string{}, normal...), claudeLines(t, claudeOpts{id: "s1", cwd: cwd, sidechain: true, users: 3})...),
			check: func(t *testing.T, read FileRead, _ int64) {
				if got := len(read.Sessions[0].Entries); got != 6 {
					t.Fatalf("entries = %d, want 6 (sidechain dropped)", got)
				}
			},
		},
		{
			name:  "sdk-cli lines are TARS's and carry nothing",
			lines: claudeLines(t, claudeOpts{id: "s2", cwd: cwd, entrypoint: "sdk-cli", users: 4}),
			check: func(t *testing.T, read FileRead, _ int64) {
				s := read.Sessions[0]
				if !s.TARSRun || len(s.Entries) != 0 {
					t.Fatalf("session = %+v", s)
				}
			},
		},
		{
			name: "unknown line types and fields are ignored",
			lines: append([]string{
				`{"type":"summary","summary":"x","leafUuid":"y"}`,
				`{"type":"file-history-snapshot","snapshot":{}}`,
				`{"type":"system","sessionId":"s1","content":"hook ran"}`,
				`{"type":"user","sessionId":"s1","cwd":"` + cwd + `","isMeta":true,"message":{"role":"user","content":"caveat"}}`,
				`not json at all`,
			}, normal...),
			check: func(t *testing.T, read FileRead, _ int64) {
				if len(read.Sessions) != 1 || len(read.Sessions[0].Entries) != 6 {
					t.Fatalf("sessions = %+v", read.Sessions)
				}
			},
		},
		{
			name:  "a cut last line is left for the next read",
			lines: normal,
			cut:   `{"type":"user","sessionId":"s1","message":{"role":"user","content":"half`,
			check: func(t *testing.T, read FileRead, size int64) {
				if len(read.Sessions[0].Entries) != 6 {
					t.Fatalf("entries = %d", len(read.Sessions[0].Entries))
				}
				if read.Offset >= size {
					t.Fatalf("offset %d passed the cut line (size %d)", read.Offset, size)
				}
			},
		},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(f.claudeDir, "p", "case"+string(rune('0'+i))+".jsonl")
			writeLog(t, path, tc.lines...)
			if tc.cut != "" {
				fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = fh.WriteString(tc.cut)
				_ = fh.Close()
			}
			info, _ := os.Stat(path)
			read, err := ReadClaudeCode(path, 0)
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, read, info.Size())
		})
	}
}

func TestReadClaudeCodeGarbageIsUnreadable(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.claudeDir, "p", "bad.jsonl")
	writeLog(t, path, "garbage", "{nope")
	if _, err := ReadClaudeCode(path, 0); !errors.Is(err, errNoLines) {
		t.Fatalf("err = %v, want errNoLines", err)
	}
	if _, err := ReadClaudeCode(filepath.Join(f.claudeDir, "p", "missing.jsonl"), 0); err == nil {
		t.Fatal("a missing file read without error")
	}
}

func TestReadCodex(t *testing.T) {
	f := newFixture(t)
	cwd := f.dir(t, "repos", "app")
	tests := []struct {
		name  string
		lines []string
		check func(t *testing.T, read FileRead, err error)
	}{
		{
			name:  "session_meta, messages and failed tool calls",
			lines: codexLines(t, cwd, "codex_cli_rs", testNow.Add(-time.Hour), 2),
			check: func(t *testing.T, read FileRead, err error) {
				if err != nil {
					t.Fatal(err)
				}
				s := read.Sessions[0]
				if s.Tool != ToolCodex || s.ID != "codex-1" || s.CWD != cwd || s.Branch != "main" || s.TARSRun {
					t.Fatalf("session = %+v", s)
				}
				var users, tools, failed int
				for _, e := range s.Entries {
					switch e.Role {
					case RoleUser:
						users++
						if strings.Contains(e.Text, "environment_context") || e.Text == "duplicate" {
							t.Fatalf("injected or event text kept: %q", e.Text)
						}
					case RoleTool:
						tools++
						if e.Failed && e.Text == "boom" && e.Tool == "shell" {
							failed++
						}
					}
				}
				if users != 2 || tools != 2 || failed != 2 {
					t.Fatalf("users %d tools %d failed %d: %+v", users, tools, failed, s.Entries)
				}
			},
		},
		{
			name:  "codex exec sessions are TARS's",
			lines: codexLines(t, cwd, "codex_exec", testNow, 4),
			check: func(t *testing.T, read FileRead, err error) {
				if err != nil || !read.Sessions[0].TARSRun || len(read.Sessions[0].Entries) != 0 {
					t.Fatalf("read = %+v err = %v", read, err)
				}
			},
		},
		{
			name:  "no session_meta first line is unreadable",
			lines: codexLines(t, cwd, "codex_cli_rs", testNow, 1)[1:],
			check: func(t *testing.T, _ FileRead, err error) {
				if !errors.Is(err, errNoSessionMeta) {
					t.Fatalf("err = %v", err)
				}
			},
		},
		{
			name:  "an empty file is nothing yet",
			lines: nil,
			check: func(t *testing.T, read FileRead, err error) {
				if err != nil || len(read.Sessions) != 0 || read.Offset != 0 {
					t.Fatalf("read = %+v err = %v", read, err)
				}
			},
		},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(f.codexDir, "2026", "12", "rollout-"+string(rune('0'+i))+".jsonl")
			writeLog(t, path, tc.lines...)
			read, err := ReadCodex(path, 0)
			tc.check(t, read, err)
		})
	}
}

func TestCodexOutput(t *testing.T) {
	tests := []struct {
		raw    string
		text   string
		failed bool
	}{
		{`"plain output"`, "plain output", false},
		{`"Exit code: 2\nWall time: 1s\nOutput:\nno"`, "Exit code: 2\nWall time: 1s\nOutput:\nno", true},
		{`"Exit code: 0\nok"`, "Exit code: 0\nok", false},
		{`"{\"output\":\"fine\",\"metadata\":{\"exit_code\":0}}"`, "fine", false},
		{`{"content":"denied","success":false}`, "denied", true},
	}
	for _, tc := range tests {
		text, failed := codexOutput([]byte(tc.raw))
		if text != tc.text || failed != tc.failed {
			t.Errorf("codexOutput(%s) = %q, %v; want %q, %v", tc.raw, text, failed, tc.text, tc.failed)
		}
	}
}

func TestFilesAndDefaultDirs(t *testing.T) {
	f := newFixture(t)
	writeLog(t, filepath.Join(f.claudeDir, "proj", "a.jsonl"), "{}")
	writeLog(t, filepath.Join(f.claudeDir, "proj", "nested", "b.jsonl"), "{}")
	writeLog(t, filepath.Join(f.codexDir, "2026", "12", "12", "c.jsonl"), "{}")
	writeLog(t, filepath.Join(f.codexDir, "notes.txt"), "{}")
	if got := ClaudeCodeFiles(f.claudeDir); len(got) != 1 || filepath.Base(got[0]) != "a.jsonl" {
		t.Fatalf("claude files = %v", got)
	}
	if got := CodexFiles(f.codexDir); len(got) != 1 || filepath.Base(got[0]) != "c.jsonl" {
		t.Fatalf("codex files = %v", got)
	}
	if ClaudeProjectsDir() != f.claudeDir || CodexSessionsDir() != f.codexDir {
		t.Fatalf("dirs = %s %s", ClaudeProjectsDir(), CodexSessionsDir())
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	// The home the fallback uses is os.UserHomeDir's: HOME here, USERPROFILE
	// on Windows. Both point at the fixture's temporary home.
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if ClaudeProjectsDir() != filepath.Join(home, ".claude", "projects") || CodexSessionsDir() != filepath.Join(home, ".codex", "sessions") {
		t.Fatalf("fallback dirs = %s %s", ClaudeProjectsDir(), CodexSessionsDir())
	}
	if ClaudeCodeFiles("") != nil || CodexFiles("") != nil {
		t.Fatal("an empty dir listed files")
	}
}
