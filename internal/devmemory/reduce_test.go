package devmemory

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// fakeSecret builds a secret-shaped value at run time, so no key-shaped
// string sits in the source for the secret scanner.
func fakeSecret() string {
	return "api_" + "token" + "=" + strings.Repeat("q7", 16)
}

func TestReduce(t *testing.T) {
	secretValue := strings.Repeat("q7", 16)
	manyLines := make([]string, 30)
	for i := range manyLines {
		manyLines[i] = fmt.Sprintf("line %02d", i+1)
	}
	tests := []struct {
		name    string
		entries []Entry
		check   func(t *testing.T, r Reduced)
	}{
		{
			name: "secrets are redacted everywhere",
			entries: []Entry{
				{Role: RoleUser, Text: "use " + fakeSecret()},
				{Role: RoleAssistant, Text: "set " + fakeSecret()},
				{Role: RoleTool, Tool: "Bash", Failed: true, Text: "error: " + fakeSecret()},
			},
			check: func(t *testing.T, r Reduced) {
				if strings.Contains(r.Text, secretValue) {
					t.Fatalf("secret kept: %s", r.Text)
				}
				for _, keep := range []string{"[user] use", "[assistant] set", "[tool Bash failed]\nerror:"} {
					if !strings.Contains(r.Text, keep) {
						t.Fatalf("lost %q around the secret: %s", keep, r.Text)
					}
				}
			},
		},
		{
			name: "tool file contents are dropped",
			entries: []Entry{
				{Role: RoleUser, Text: "read it"},
				{Role: RoleTool, Tool: "Read", Text: "package secretfile\nfunc Body() {}"},
				{Role: RoleAssistant, Text: "done"},
			},
			check: func(t *testing.T, r Reduced) {
				want := "[user] read it\n[tool Read]\n[assistant] done"
				if r.Text != want || r.UserMessages != 1 {
					t.Fatalf("text = %q", r.Text)
				}
			},
		},
		{
			name: "a failed tool output keeps its first and last lines",
			entries: []Entry{
				{Role: RoleTool, Tool: "Bash", Failed: true, Text: strings.Join(manyLines, "\n")},
			},
			check: func(t *testing.T, r Reduced) {
				for _, keep := range []string{"line 01", "line 05", "line 26", "line 30", "20 lines cut"} {
					if !strings.Contains(r.Text, keep) {
						t.Fatalf("missing %q in %s", keep, r.Text)
					}
				}
				for _, drop := range []string{"line 06", "line 25"} {
					if strings.Contains(r.Text, drop) {
						t.Fatalf("kept %q in %s", drop, r.Text)
					}
				}
			},
		},
		{
			name: "a short failed output is kept whole, an empty one adds nothing",
			entries: []Entry{
				{Role: RoleTool, Tool: "Bash", Failed: true, Text: "only line"},
				{Role: RoleTool, Failed: true},
				{Role: RoleUser, Text: "  "},
				{Role: "other", Text: "x"},
			},
			check: func(t *testing.T, r Reduced) {
				if r.Text != "[tool Bash failed]\nonly line\n[tool unknown failed]" || r.UserMessages != 0 {
					t.Fatalf("text = %q", r.Text)
				}
			},
		},
		{
			name: "the cap keeps the start and the end",
			entries: []Entry{
				{Role: RoleUser, Text: "START " + strings.Repeat("a", 20000)},
				{Role: RoleAssistant, Text: strings.Repeat("é", 20000) + " END"},
			},
			check: func(t *testing.T, r Reduced) {
				if r.Chars > MaxSessionChars || utf8.RuneCountInString(r.Text) != r.Chars {
					t.Fatalf("chars = %d", r.Chars)
				}
				if !strings.HasPrefix(r.Text, "[user] START") || !strings.HasSuffix(r.Text, " END") || !strings.Contains(r.Text, "characters cut") {
					t.Fatalf("cap lost an end: %q … %q", r.Text[:20], r.Text[len(r.Text)-20:])
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.check(t, Reduce(Session{Entries: tc.entries}))
		})
	}
}

func TestCapCharsTinyLimit(t *testing.T) {
	if got := capChars("abcdefgh", 3); got != "abc" {
		t.Fatalf("got %q", got)
	}
	if got := capChars("abc", 3); got != "abc" {
		t.Fatalf("got %q", got)
	}
}
