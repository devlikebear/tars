package focuspipeline

import (
	"path"
	"slices"
	"strings"
)

// Reading `git push` out of a shell command (C1, irreversible.go).
//
// A glob over the whole command line cannot tell the push's destination
// from other words on the line: `git push -u origin HEAD && gh pr create
// --base main` has " main " in it and read as a push to main. The parser
// splits the line the way a shell does (quotes, && || ; | and line breaks),
// finds each `git push`, and reads its remote, flags and refspecs, so the
// decision is made from where the push goes.

// PushRefspec is one refspec of a push.
type PushRefspec struct {
	Src    string // local side; empty for a deletion (":ref")
	Dst    string // remote side, as written ("HEAD", "main", "refs/heads/x")
	Force  bool   // "+src:dst"
	Delete bool   // ":dst" or --delete
}

// GitPush is one `git push` found in a command.
type GitPush struct {
	Dir      string // from `git -C dir`, "" when none
	Remote   string // "" when the push names none
	Refspecs []PushRefspec
	Segment  string // the push's own text, for matching rules against it
	// Flags.
	Force    bool // --force or -f (not --force-with-lease)
	Lease    bool // --force-with-lease[=…] or --force-if-includes
	Delete   bool // --delete or -d
	Mirror   bool // --mirror
	All      bool // --all or --branches
	NoVerify bool // --no-verify
	SetUp    bool // -u or --set-upstream
}

// ParsePushes returns every `git push` in command, in order. Commands run
// through `sh -c`, `bash -c`, `zsh -c` or `eval` are read too.
func ParsePushes(command string) []GitPush {
	return parsePushes(StripHeredocs(command), 0)
}

// StripHeredocs removes the bodies of here-documents (<<WORD, <<'WORD',
// <<"WORD", <<-WORD) from a shell command, closing lines included: a body
// is data handed to a program (a file being written), never a command. The
// line that opens one stays. A here-string (<<<) is not a here-document. An
// opener whose closing line never comes (`$((a<<2))`, for one) strips
// nothing, so a misread can only keep text, never hide a command.
func StripHeredocs(command string) string {
	if !strings.Contains(command, "<<") {
		return command
	}
	lines := strings.Split(command, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		next := i + 1
		for _, doc := range heredocOpeners(lines[i]) {
			end := -1
			for j := next; j < len(lines); j++ {
				line := lines[j]
				if doc.dash {
					line = strings.TrimLeft(line, "\t")
				}
				if line == doc.word {
					end = j
					break
				}
			}
			if end < 0 {
				break // no closing line: not a here-document, keep the rest
			}
			next = end + 1
		}
		i = next - 1
	}
	return strings.Join(out, "\n")
}

type heredocOpener struct {
	word string
	dash bool
}

// heredocOpeners are the here-documents a line opens, in order, outside
// quotes.
func heredocOpeners(line string) []heredocOpener {
	var docs []heredocOpener
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' {
				i++
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			continue
		case '\\':
			i++
			continue
		}
		if c != '<' || i+1 >= len(line) || line[i+1] != '<' {
			continue
		}
		if i+2 < len(line) && line[i+2] == '<' {
			i += 2 // a here-string
			continue
		}
		j := i + 2
		doc := heredocOpener{}
		if j < len(line) && line[j] == '-' {
			doc.dash = true
			j++
		}
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		var word strings.Builder
		var q byte
		for ; j < len(line); j++ {
			ch := line[j]
			if q != 0 {
				if ch == q {
					q = 0
				} else {
					word.WriteByte(ch)
				}
				continue
			}
			if ch == '\'' || ch == '"' {
				q = ch
				continue
			}
			if ch == '\\' {
				continue
			}
			if strings.IndexByte(" \t;&|<>()", ch) >= 0 {
				break
			}
			word.WriteByte(ch)
		}
		if doc.word = word.String(); doc.word != "" {
			docs = append(docs, doc)
		}
		i = j - 1
	}
	return docs
}

const maxPushNesting = 3

func parsePushes(command string, depth int) []GitPush {
	var out []GitPush
	for _, words := range splitShell(command) {
		words = skipEnvAssignments(words)
		if len(words) == 0 {
			continue
		}
		name := path.Base(words[0])
		switch name {
		case "command", "exec", "time", "nohup", "env", "sudo", "nice":
			// A wrapper: read what it runs.
			if len(words) > 1 {
				out = append(out, parsePushWords(skipEnvAssignments(words[1:]), depth)...)
			}
			continue
		}
		out = append(out, parsePushWords(words, depth)...)
	}
	return out
}

func parsePushWords(words []string, depth int) []GitPush {
	if len(words) == 0 {
		return nil
	}
	switch path.Base(words[0]) {
	case "sh", "bash", "zsh", "dash":
		if depth >= maxPushNesting {
			return nil
		}
		for i := 1; i < len(words)-1; i++ {
			if strings.HasPrefix(words[i], "-") && strings.Contains(words[i], "c") && !strings.HasPrefix(words[i], "--") {
				return parsePushes(words[i+1], depth+1)
			}
		}
		return nil
	case "eval":
		if depth >= maxPushNesting {
			return nil
		}
		return parsePushes(strings.Join(words[1:], " "), depth+1)
	case "git":
		if push, ok := parseGitPush(words); ok {
			return []GitPush{push}
		}
	}
	return nil
}

// skipEnvAssignments drops leading NAME=value words.
func skipEnvAssignments(words []string) []string {
	for len(words) > 0 {
		w := words[0]
		eq := strings.IndexByte(w, '=')
		if eq <= 0 || strings.ContainsAny(w[:eq], "/-") {
			break
		}
		words = words[1:]
	}
	return words
}

// parseGitPush reads `git [global options] push [options] [remote [refspec…]]`.
func parseGitPush(words []string) (GitPush, bool) {
	var push GitPush
	i := 1
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		w := words[i]
		switch {
		case w == "-C" || w == "-c" || w == "--git-dir" || w == "--work-tree" || w == "--namespace":
			if w == "-C" && i+1 < len(words) {
				push.Dir = words[i+1]
			}
			i += 2
		case strings.HasPrefix(w, "-C") && len(w) > 2:
			push.Dir = w[2:]
			i++
		default:
			i++
		}
	}
	if i >= len(words) || words[i] != "push" {
		return GitPush{}, false
	}
	push.Segment = strings.Join(words, " ")
	var positional []string
	rest := words[i+1:]
	for j := 0; j < len(rest); j++ {
		w := rest[j]
		if w == "--" {
			positional = append(positional, rest[j+1:]...)
			break
		}
		if !strings.HasPrefix(w, "-") || w == "-" {
			positional = append(positional, w)
			continue
		}
		if strings.HasPrefix(w, "--") {
			name, _, hasValue := strings.Cut(w[2:], "=")
			switch name {
			case "force":
				push.Force = true
			case "force-with-lease", "force-if-includes":
				push.Lease = true
			case "delete":
				push.Delete = true
			case "mirror":
				push.Mirror = true
			case "all", "branches":
				push.All = true
			case "no-verify":
				push.NoVerify = true
			case "set-upstream":
				push.SetUp = true
			case "repo":
				if hasValue {
					push.Remote = strings.TrimPrefix(w, "--repo=")
				}
			case "push-option", "receive-pack", "exec", "signed":
				// A value follows as its own word unless it came with "=".
				if !hasValue && name != "signed" {
					j++
				}
			}
			continue
		}
		// Short options, possibly combined: -fu, -d, -o <value>.
		flags := w[1:]
		for k := 0; k < len(flags); k++ {
			switch flags[k] {
			case 'f':
				push.Force = true
			case 'd':
				push.Delete = true
			case 'u':
				push.SetUp = true
			case 'o':
				if k == len(flags)-1 {
					j++
				}
				k = len(flags)
			}
		}
	}
	if push.Remote == "" && len(positional) > 0 {
		push.Remote, positional = positional[0], positional[1:]
	}
	for _, spec := range positional {
		push.Refspecs = append(push.Refspecs, parseRefspec(spec, push.Delete))
	}
	return push, true
}

// parseRefspec reads "[+]src[:dst]", ":dst" and, with --delete, a bare ref
// as the one to delete.
func parseRefspec(spec string, deleting bool) PushRefspec {
	var r PushRefspec
	if strings.HasPrefix(spec, "+") {
		r.Force = true
		spec = spec[1:]
	}
	src, dst, hasDst := strings.Cut(spec, ":")
	switch {
	case deleting:
		r.Delete = true
		r.Dst = spec
		if hasDst {
			r.Dst = dst
		}
	case hasDst && src == "":
		r.Delete = true
		r.Dst = dst
	case hasDst:
		r.Src, r.Dst = src, dst
	default:
		r.Src, r.Dst = src, src
	}
	return r
}

// splitShell splits command into simple commands (at unquoted &&, ||, ;, |,
// & and line breaks) and each of those into words, undoing quotes and
// backslashes. It does not expand anything: $VAR and $(…) stay as written.
func splitShell(command string) [][]string {
	var (
		out    [][]string
		words  []string
		word   strings.Builder
		inWord bool
		quote  byte
		flushW = func() {
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		}
		flushC = func() {
			flushW()
			if len(words) > 0 {
				out = append(out, words)
				words = nil
			}
		}
	)
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote != 0 {
			switch {
			case c == quote:
				quote = 0
			case c == '\\' && quote == '"' && i+1 < len(command) && strings.IndexByte("\"\\$`", command[i+1]) >= 0:
				i++
				word.WriteByte(command[i])
			default:
				word.WriteByte(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			inWord = true
		case '\\':
			if i+1 < len(command) {
				i++
				if command[i] != '\n' {
					word.WriteByte(command[i])
					inWord = true
				}
			}
		case ' ', '\t':
			flushW()
		case '\n', ';', '|', '&':
			// A redirection like 2>&1 is not a separator.
			if c == '&' && i > 0 && (command[i-1] == '>' || command[i-1] == '<') {
				word.WriteByte(c)
				inWord = true
				continue
			}
			flushC()
		case '(', ')', '{', '}':
			if word.Len() == 0 && !inWord {
				flushC()
			} else {
				word.WriteByte(c)
			}
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	flushC()
	return out
}

// PushContext is what a push's destination is read against: the branch the
// push's checkout is on and the remote's default branch names.
type PushContext struct {
	Current  string   // "" when unknown (detached HEAD, not a repository)
	Defaults []string // the default branch names; main and master when empty
}

// Kinds of irreversible push.
const (
	PushKindForce         = "force"          // --force, -f or +refspec
	PushKindDelete        = "delete"         // --delete, -d or :ref
	PushKindMirror        = "mirror"         // --mirror
	PushKindNoVerify      = "no_verify"      // --no-verify skips the hook
	PushKindDefaultBranch = "default_branch" // the destination is the default branch
)

// PushHit is a push whose destination cannot be taken back.
type PushHit struct {
	Push   GitPush
	Kind   string
	Branch string // the destination branch for a default-branch push
}

// IrreversiblePush reports the first push in pushes that is irreversible
// by where it goes: a force, a delete, a mirror, one that skips the hook,
// or one whose destination is a default branch (HEAD and a bare branch
// name are read against ctx.Current; a push that names no refspec goes to
// the current branch). --force-with-lease alone is not one: rewriting the
// task's own branch after a rebase is a normal flow.
func IrreversiblePush(pushes []GitPush, ctx PushContext) (PushHit, bool) {
	hits := IrreversiblePushes(pushes, ctx)
	if len(hits) == 0 {
		return PushHit{}, false
	}
	return hits[0], true
}

// IrreversiblePushes reports every push in pushes that is irreversible, in
// order, one hit per push: a later push is never hidden by an earlier one
// whose facts clear it.
func IrreversiblePushes(pushes []GitPush, ctx PushContext) []PushHit {
	defaults := ctx.Defaults
	if len(defaults) == 0 {
		defaults = []string{"main", "master"}
	}
	var hits []PushHit
	for _, push := range pushes {
		if hit, ok := irreversiblePush(push, ctx.Current, defaults); ok {
			hits = append(hits, hit)
		}
	}
	return hits
}

func irreversiblePush(push GitPush, current string, defaults []string) (PushHit, bool) {
	switch {
	case push.Mirror:
		return PushHit{Push: push, Kind: PushKindMirror}, true
	case push.Delete:
		return PushHit{Push: push, Kind: PushKindDelete}, true
	case push.Force:
		return PushHit{Push: push, Kind: PushKindForce}, true
	case push.NoVerify:
		return PushHit{Push: push, Kind: PushKindNoVerify}, true
	}
	for _, spec := range push.Refspecs {
		switch {
		case spec.Delete:
			return PushHit{Push: push, Kind: PushKindDelete}, true
		case spec.Force:
			return PushHit{Push: push, Kind: PushKindForce}, true
		}
	}
	for _, branch := range pushDestinations(push, current) {
		if slices.Contains(defaults, branch) {
			return PushHit{Push: push, Kind: PushKindDefaultBranch, Branch: branch}, true
		}
	}
	return PushHit{}, false
}

// pushDestinations are the branches a push writes to, as short names. A
// push with no refspec goes to the current branch; HEAD stands for it too.
func pushDestinations(push GitPush, current string) []string {
	var out []string
	add := func(dst string) {
		dst = strings.TrimPrefix(dst, "refs/heads/")
		if dst == "HEAD" || dst == "" {
			dst = current
		}
		if dst != "" && !strings.HasPrefix(dst, "refs/") {
			out = append(out, dst)
		}
	}
	if len(push.Refspecs) == 0 {
		if !push.All {
			add("")
		}
		return out
	}
	for _, spec := range push.Refspecs {
		add(spec.Dst)
	}
	return out
}
