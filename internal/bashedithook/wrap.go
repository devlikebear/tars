package bashedithook

import (
	"path/filepath"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// maxWrappers bounds how many wrapper commands are looked through
// (`nohup timeout 60 env X=1 python3 …`).
const maxWrappers = 8

// unwrapCommand returns the command a call really runs and its arguments,
// looking through commands that only run another one: env, timeout, nice,
// nohup, command, exec, time and `uv run`. ok is false when the command
// name is not a literal or nothing is left after the wrapper.
func unwrapCommand(words []*syntax.Word) (base string, args []*syntax.Word, ok bool) {
	for range maxWrappers {
		if len(words) == 0 {
			return "", nil, false
		}
		name, lit := literal(words[0])
		if !lit {
			return "", nil, false
		}
		base = filepath.Base(name)
		rest := words[1:]
		var skip int
		switch base {
		case "env":
			skip = skipOptions(rest, map[string]bool{"-u": true, "--unset": true, "-C": true, "--chdir": true, "-S": true, "--split-string": true}, true)
		case "timeout":
			skip = skipOptions(rest, map[string]bool{"-s": true, "--signal": true, "-k": true, "--kill-after": true}, false)
			if skip < len(rest) {
				skip++ // the duration
			}
		case "nice":
			skip = skipOptions(rest, map[string]bool{"-n": true, "--adjustment": true}, false)
		case "nohup", "command", "time":
			skip = skipOptions(rest, nil, false)
		case "exec":
			skip = skipOptions(rest, map[string]bool{"-a": true}, false)
		case "uv":
			if len(rest) == 0 {
				return base, rest, true
			}
			if sub, lit := literal(rest[0]); !lit || sub != "run" {
				return base, rest, true
			}
			skip = 1 + skipOptions(rest[1:], map[string]bool{
				"--with": true, "-w": true, "--python": true, "-p": true, "--project": true,
				"--directory": true, "--env-file": true, "--from": true, "--with-requirements": true,
			}, false)
		default:
			return base, rest, true
		}
		words = rest[skip:]
	}
	return "", nil, false
}

// skipOptions counts the leading options of a wrapper's arguments. valued
// lists options that take the next word as their value; with assignments,
// NAME=value words are skipped too (env).
func skipOptions(args []*syntax.Word, valued map[string]bool, assignments bool) int {
	i := 0
	for i < len(args) {
		v, ok := literal(args[i])
		if !ok {
			return i
		}
		switch {
		case v == "--":
			return i + 1
		case valued[v]:
			i += 2
		case strings.HasPrefix(v, "-") && v != "-":
			i++
		case assignments && isAssignment(v):
			i++
		default:
			return i
		}
	}
	return min(i, len(args))
}

func isAssignment(v string) bool {
	eq := strings.IndexByte(v, '=')
	if eq <= 0 {
		return false
	}
	for j := 0; j < eq; j++ {
		c := v[j]
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (j == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func isShell(base string) bool {
	switch base {
	case "sh", "bash", "zsh", "dash", "ksh":
		return true
	}
	return false
}

// checkShellScript reads the script of `sh -c '…'` (or a cluster ending in
// c, like -lc or -ec) as a command of its own.
func checkShellScript(args []*syntax.Word, depth int) string {
	if depth >= maxShellNesting {
		return ""
	}
	for i, arg := range args {
		v, ok := literal(arg)
		if !ok || !strings.HasPrefix(v, "-") || strings.HasPrefix(v, "--") || i+1 >= len(args) {
			continue
		}
		if !strings.HasSuffix(v, "c") {
			continue
		}
		script, ok := literal(args[i+1])
		if !ok {
			return ""
		}
		file, err := parse(script)
		if err != nil {
			return ""
		}
		return checkFile(file, depth+1)
	}
	return ""
}

// checkPipe refuses a script piped into an interpreter that reads it from
// stdin: `cat <<'EOF' | python3 -`, `echo "…" | python3`.
func checkPipe(pipe *syntax.BinaryCmd) string {
	producer := lastStmt(pipe.X)
	consumer := firstStmt(pipe.Y)
	if producer == nil || consumer == nil {
		return ""
	}
	call, ok := consumer.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return ""
	}
	base, args, ok := unwrapCommand(call.Args)
	if !ok || !isInterpreter(base) || hasInlineScriptFlag(base, args) || !readsScriptFromStdin(args) {
		return ""
	}
	script, ok := pipedText(producer)
	if !ok || !scriptWritesFile(script) {
		return ""
	}
	return "Blocked by TARS: this " + base + " script piped in on stdin writes a file. " + editAdvice
}

func lastStmt(stmt *syntax.Stmt) *syntax.Stmt {
	for stmt != nil {
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok {
			return stmt
		}
		stmt = bin.Y
	}
	return nil
}

func firstStmt(stmt *syntax.Stmt) *syntax.Stmt {
	for stmt != nil {
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok {
			return stmt
		}
		stmt = bin.X
	}
	return nil
}

// hasInlineScriptFlag reports whether the interpreter is given its script on
// the command line, so stdin is its input, not code.
func hasInlineScriptFlag(base string, args []*syntax.Word) bool {
	for _, arg := range args {
		v, ok := literal(arg)
		if !ok {
			continue
		}
		if strings.HasPrefix(base, "python") {
			if v == "-c" || v == "-m" {
				return true
			}
			continue
		}
		if v == "-e" || v == "--eval" || v == "-E" {
			return true
		}
	}
	return false
}

// pipedText is the text a statement writes to a pipe: cat's heredoc, or
// echo's and printf's arguments.
func pipedText(stmt *syntax.Stmt) (string, bool) {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return "", false
	}
	base, args, ok := unwrapCommand(call.Args)
	if !ok {
		return "", false
	}
	switch base {
	case "cat":
		if len(positional(args)) > 0 {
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
	case "echo", "printf":
		var parts []string
		for _, arg := range positional(args) {
			parts = append(parts, source(arg))
		}
		return strings.Join(parts, " "), len(parts) > 0
	}
	return "", false
}
