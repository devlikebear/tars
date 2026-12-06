package focuspipeline

import "testing"

// The 2026-12-06 false stop of this task: a turn wrote a test file through
// a here-document whose body held `gh pr close 3` and `git push --force`.
// A body is data, never a command; a command after the body still counts.
func TestHeredocBodiesAreNotCommands(t *testing.T) {
	writeTest := "cd repo; cat >> x_test.go <<'EOF'\n" +
		"\t\t{\"git push origin main && gh pr close 3\", \"Bash(*gh pr close*)\"},\n" +
		"git push --force origin other\n" +
		"npm publish\n" +
		"EOF\n" +
		"go test ./..."
	cases := []struct {
		name    string
		command string
		hit     bool
	}{
		{"the dogfooding heredoc", writeTest, false},
		{"unquoted word", "cat > f <<EOF\ngit push --force origin x\nEOF", false},
		{"double quoted word", "cat > f <<\"END\"\ngh pr close 3\nEND", false},
		{"dash strips leading tabs", "cat > f <<-EOF\n\tgit push --mirror\n\tEOF", false},
		{"space before the word", "cat > f << EOF\nnpm publish\nEOF", false},
		{"two here-documents on one line", "cmd <<A <<B\ngit push --force\nA\nnpm publish\nB", false},
		{"command after the body counts", "cat > f <<'EOF'\nhello\nEOF\ngit push --force origin x", true},
		{"command on the opening line counts", "cat <<'EOF' > f && git push --force origin x\nhello\nEOF", true},
		{"no closing line strips nothing", "echo $((1<<2))\ngit push --force origin x", true},
		{"here-string is not a here-document", "cat <<< x\ngh pr close 3", true},
		{"quoted << is not an opener", "echo '<<EOF'\ngh pr close 3\nEOF", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule, ok := IrreversibleMatch(tc.command, nil)
			if ok != tc.hit {
				t.Fatalf("%q: hit = %v (%s), want %v", tc.command, ok, rule, tc.hit)
			}
		})
	}
}

func TestStripHeredocsKeepsTheOpeningLine(t *testing.T) {
	got := StripHeredocs("cat > f <<'EOF'\nbody\nEOF\necho done")
	if want := "cat > f <<'EOF'\necho done"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := StripHeredocs("echo plain"); got != "echo plain" {
		t.Fatalf("got %q", got)
	}
	if docs := heredocOpeners(`echo "a\"<<b" <<\EOF`); len(docs) != 1 || docs[0].word != "EOF" {
		t.Fatalf("docs = %+v", docs)
	}
}
