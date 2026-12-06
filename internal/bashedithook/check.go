// Package bashedithook decides whether a Bash command a claude-code-cli turn
// is about to run edits a file the shell way (sed -i, a heredoc into a file,
// an inline python script that writes one) or starts with a cd into the
// folder it is already in. Claude Code runs it as a PreToolUse hook
// (`tars claude-hook bash`), and a blocked command goes back to the model
// with a reason that names the tool to use instead.
//
// It is a guardrail for tool choice, not a security boundary: a command it
// cannot read, or one it is unsure about, is allowed.
package bashedithook

import (
	"fmt"
	"path/filepath"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const editAdvice = "Use the Edit tool to change a file and Write to create one; run Bash only for builds, tests, git and other commands."

// Check reports whether command should be refused, and why. cwd is the
// folder the command runs in (the hook's cwd); an empty cwd skips the cd
// rule.
func Check(command, cwd string) (reason string, blocked bool) {
	if strings.TrimSpace(command) == "" {
		return "", false
	}
	file, err := parse(command)
	if err != nil {
		return "", false
	}
	if why := checkFile(file, 0); why != "" {
		return why, true
	}
	if why := checkLeadingCD(file, cwd); why != "" {
		return why, true
	}
	return "", false
}

func parse(command string) (*syntax.File, error) {
	return syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
}

// maxShellNesting bounds how many `sh -c` layers are read.
const maxShellNesting = 3

// checkFile walks every statement and pipeline of a parsed command. depth
// counts the `sh -c` layers already opened.
func checkFile(file *syntax.File, depth int) (reason string) {
	syntax.Walk(file, func(n syntax.Node) bool {
		if reason != "" {
			return false
		}
		switch n := n.(type) {
		case *syntax.Stmt:
			reason = checkStmt(n, depth)
		case *syntax.BinaryCmd:
			if n.Op == syntax.Pipe || n.Op == syntax.PipeAll {
				reason = checkPipe(n)
			}
		}
		return reason == ""
	})
	return reason
}

func checkStmt(stmt *syntax.Stmt, depth int) string {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return ""
	}
	base, args, ok := unwrapCommand(call.Args)
	if !ok {
		return ""
	}
	if isShell(base) {
		return checkShellScript(args, depth)
	}
	switch base {
	case "sed", "gsed":
		if sedInPlace(args) {
			return "Blocked by TARS: `sed -i` edits a file in place. " + editAdvice
		}
	case "perl":
		if perlInPlace(args) {
			return "Blocked by TARS: `perl -i` edits a file in place. " + editAdvice
		}
	case "echo", "printf":
		if target := fileOutput(stmt); target != "" {
			return fmt.Sprintf("Blocked by TARS: `%s … > %s` writes a file through a redirect. %s", base, target, editAdvice)
		}
	case "cat":
		if len(positional(args)) == 0 {
			if target := fileOutput(stmt); target != "" {
				return fmt.Sprintf("Blocked by TARS: `cat > %s` writes a file through a heredoc or redirect. %s", target, editAdvice)
			}
		}
	case "tee":
		if hasHeredoc(stmt) {
			for _, arg := range positional(args) {
				if writesFile(arg) {
					target, _ := literal(arg)
					return fmt.Sprintf("Blocked by TARS: `tee %s <<…` writes a file through a heredoc. %s", target, editAdvice)
				}
			}
		}
	}
	if isInterpreter(base) {
		if script, ok := inlineScript(stmt, base, args); ok && scriptWritesFile(script) {
			return fmt.Sprintf("Blocked by TARS: this inline %s script writes a file. %s", base, editAdvice)
		}
	}
	return ""
}

// checkLeadingCD refuses a command whose first step is a cd into the folder
// it already runs in, the habit of starting every command with
// `cd <worktree>;`.
func checkLeadingCD(file *syntax.File, cwd string) string {
	if strings.TrimSpace(cwd) == "" || len(file.Stmts) == 0 {
		return ""
	}
	stmt := file.Stmts[0]
	for {
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		stmt = bin.X
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) != 2 || len(stmt.Redirs) > 0 {
		return ""
	}
	if name, ok := literal(call.Args[0]); !ok || name != "cd" {
		return ""
	}
	dir, ok := literal(call.Args[1])
	if !ok || dir == "" || strings.HasPrefix(dir, "~") || dir == "-" {
		return ""
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	if !samePath(dir, cwd) {
		return ""
	}
	return fmt.Sprintf("Blocked by TARS: the working directory is already %s. Run the rest of the command without the leading `cd`.", cwd)
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// fileOutput returns the file a statement's stdout is redirected into, or ""
// when it writes nowhere, to a descriptor, to /dev/null, to a temporary
// path, or to a target it cannot read.
func fileOutput(stmt *syntax.Stmt) string {
	for _, r := range stmt.Redirs {
		switch r.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.ClbOut:
			if r.N != nil && r.N.Value != "1" {
				continue
			}
		case syntax.RdrAll, syntax.AppAll:
		default:
			continue
		}
		if r.Word != nil && writesFile(r.Word) {
			target, _ := literal(r.Word)
			return target
		}
	}
	return ""
}

// writesFile reports whether w names a file worth refusing a write to: a
// literal path that is neither a device nor temporary. Anything with an
// expansion ($TMPDIR, a mktemp result in a variable) is allowed.
func writesFile(w *syntax.Word) bool {
	target, ok := literal(w)
	if !ok || target == "" || target == "-" {
		return false
	}
	for _, prefix := range []string{"/dev/", "/tmp/", "/private/tmp/", "/var/folders/", "/private/var/folders/"} {
		if strings.HasPrefix(target, prefix) {
			return false
		}
	}
	return target != "/tmp" && target != "/dev/null"
}

func hasHeredoc(stmt *syntax.Stmt) bool {
	for _, r := range stmt.Redirs {
		if r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc || r.Op == syntax.WordHdoc {
			return true
		}
	}
	return false
}

func positional(args []*syntax.Word) []*syntax.Word {
	var out []*syntax.Word
	for _, arg := range args {
		if v, ok := literal(arg); ok && strings.HasPrefix(v, "-") && v != "-" {
			continue
		}
		out = append(out, arg)
	}
	return out
}

func sedInPlace(args []*syntax.Word) bool {
	for _, arg := range args {
		v, ok := literal(arg)
		if !ok || !strings.HasPrefix(v, "-") || v == "-" {
			continue
		}
		if v == "--in-place" || strings.HasPrefix(v, "--in-place=") || strings.HasPrefix(v, "-i") {
			return true
		}
		if strings.HasPrefix(v, "--") {
			continue
		}
		// A cluster of flags that take no argument, like -Ei or -ni.
		cluster := v[1:]
		if strings.Trim(cluster, "nrEsuzi") == "" && strings.Contains(cluster, "i") {
			return true
		}
	}
	return false
}

func perlInPlace(args []*syntax.Word) bool {
	for _, arg := range args {
		v, ok := literal(arg)
		if !ok || !strings.HasPrefix(v, "-") || strings.HasPrefix(v, "--") || v == "-" {
			continue
		}
		for _, c := range v[1:] {
			if c == 'i' {
				return true
			}
			// These switches take the rest of the cluster as their value.
			if strings.ContainsRune("eEMmIxlCdDF0123456789", c) {
				break
			}
		}
	}
	return false
}

func isInterpreter(base string) bool {
	switch {
	case base == "perl", base == "node", base == "ruby", base == "python", base == "python2", base == "python3":
		return true
	case strings.HasPrefix(base, "python3."):
		return true
	}
	return false
}

// inlineScript returns the script text an interpreter is given on its
// command line (-c, -e, --eval) or through a heredoc on stdin. A script file
// argument means the heredoc is the script's input, not code.
func inlineScript(stmt *syntax.Stmt, base string, args []*syntax.Word) (string, bool) {
	python := strings.HasPrefix(base, "python")
	for i, arg := range args {
		v, ok := literal(arg)
		if !ok || i+1 >= len(args) {
			continue
		}
		script := false
		switch {
		case python:
			script = v == "-c"
		case v == "-e" || v == "--eval":
			script = true
		case base == "perl" && v == "-E":
			script = true
		case base != "node" && len(v) > 2 && v[0] == '-' && v[1] != '-' && strings.HasSuffix(v, "e"):
			// perl -ne / ruby -ne clusters end in e and take the script next.
			script = true
		}
		if script {
			return source(args[i+1]), true
		}
	}
	if !readsScriptFromStdin(args) {
		return "", false
	}
	for _, r := range stmt.Redirs {
		if (r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc) && r.Hdoc != nil {
			return source(r.Hdoc), true
		}
		if r.Op == syntax.WordHdoc && r.Word != nil {
			return source(r.Word), true
		}
	}
	return "", false
}

// readsScriptFromStdin reports whether an interpreter called without an
// inline script flag takes its script from stdin: no script file argument,
// or `-` or /dev/stdin in its place.
func readsScriptFromStdin(args []*syntax.Word) bool {
	pos := positional(args)
	if len(pos) == 0 {
		return true
	}
	v, ok := literal(pos[0])
	return ok && (v == "-" || v == "/dev/stdin")
}

// literal returns a word's value when it has no expansion.
func literal(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", false
	}
	var b strings.Builder
	for _, p := range w.Parts {
		switch p := p.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			v, ok := literal(&syntax.Word{Parts: p.Parts})
			if !ok {
				return "", false
			}
			b.WriteString(v)
		default:
			return "", false
		}
	}
	return b.String(), true
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	escaped := false
	for _, r := range s {
		if !escaped && r == '\\' {
			escaped = true
			continue
		}
		escaped = false
		b.WriteRune(r)
	}
	return b.String()
}

// source is a word's text for pattern matching: its value when literal,
// else the word as written.
func source(w *syntax.Word) string {
	if v, ok := literal(w); ok {
		return v
	}
	var b strings.Builder
	if err := syntax.NewPrinter().Print(&b, w); err != nil {
		return ""
	}
	return b.String()
}
