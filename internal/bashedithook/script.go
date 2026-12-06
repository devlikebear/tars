package bashedithook

import "strings"

// scriptWriteCalls are calls that write a file whatever their arguments.
var scriptWriteCalls = []string{
	".write_text(", ".write_bytes(", // python pathlib
	"writeFileSync(", "appendFileSync(", "writeFile(", "appendFile(", "createWriteStream(", // node
	"File.write(", "IO.write(", "File.binwrite(", // ruby
}

// scriptWritesFile reports whether an inline script's text writes a file:
// one of scriptWriteCalls, or an open(...) whose mode writes (python 'w',
// 'a', 'x' or '+'; ruby the same; perl '>', '>>' or '+<').
func scriptWritesFile(script string) bool {
	for _, call := range scriptWriteCalls {
		if strings.Contains(script, call) {
			return true
		}
	}
	for i := 0; i < len(script); {
		at := strings.Index(script[i:], "open")
		if at < 0 {
			return false
		}
		start := i + at
		i = start + len("open")
		if start > 0 && isIdentByte(script[start-1]) && script[start-1] != '.' {
			continue
		}
		if i < len(script) && isIdentByte(script[i]) {
			continue
		}
		if openArgsWrite(openArgs(script[i:])) {
			return true
		}
	}
	return false
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// openArgs returns the text of an open call's arguments: up to the matching
// parenthesis, or for perl's `open my $fh, '>', $p;` up to the end of the
// statement.
func openArgs(rest string) string {
	trimmed := strings.TrimLeft(rest, " \t")
	if strings.HasPrefix(trimmed, "(") {
		depth := 0
		for j := 0; j < len(trimmed); j++ {
			switch trimmed[j] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return trimmed[1:j]
				}
			}
		}
		return trimmed[1:]
	}
	if end := strings.IndexAny(trimmed, ";\n"); end >= 0 {
		return trimmed[:end]
	}
	return trimmed
}

// openArgsWrite looks at each quoted string in an open call's arguments for
// a writing mode.
func openArgsWrite(args string) bool {
	for i := 0; i < len(args); i++ {
		q := args[i]
		if q != '\'' && q != '"' {
			continue
		}
		end := strings.IndexByte(args[i+1:], q)
		if end < 0 {
			return false
		}
		value := args[i+1 : i+1+end]
		i += end + 1
		if writeMode(value) {
			return true
		}
	}
	return false
}

func writeMode(value string) bool {
	v := strings.TrimSpace(value)
	if v == "" {
		return false
	}
	// perl: '>', '>>', '+<', or a two-argument ">$path".
	if strings.HasPrefix(v, ">") || strings.HasPrefix(v, "+<") {
		return true
	}
	if strings.Trim(v, "rwaxbt+") != "" || len(v) > 4 {
		return false
	}
	return strings.ContainsAny(v, "wax+")
}
