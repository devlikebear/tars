package focuspipeline

import (
	"slices"
	"strings"
	"time"
)

// Irreversible actions (C1, docs/decisions/focus-first-autonomy.md phase
// 1b).
//
// A goal-mode task runs with nobody at the desk, so the few commands that
// cannot be taken back are kept out of its turns and, when one is tried
// anyway, the task stops and asks. Three layers, none of which asks a
// model what looks dangerous:
//
//  1. Before: Claude Code permission rules (IrreversibleDenyRules) go into
//     every turn of a pipeline that opted in; the server reads the turn's
//     tool calls afterwards (IrreversibleMatch) and raises the stop.
//  2. At the push: a pre-push hook the server puts on the turn's git
//     (focusprobe.PrePush) refuses a push that deletes a branch, goes to
//     the default branch or rewrites a branch that is not the task's own,
//     whichever engine ran it, and leaves a marker the server reads.
//  3. After: the pull request's head moved to a commit its old head is not
//     an ancestor of, and the hook never saw that rewrite.
//
// This is a guardrail, not a security boundary: the agent is the same user
// as the desk, a script can hide a command from the rules, and a push with
// the hook skipped is only caught afterwards.

// CriticalAllowOnce is the answer that lets the refused action go through
// once: the next turn runs without the one rule (or the hook's one check)
// that refused it.
const CriticalAllowOnce = "allow_once"

// Reasons an irreversible stop is raised for.
const (
	// IrreversibleRefused: a turn tried a command the deny rules refused.
	IrreversibleRefused = "irreversible_refused"
	// IrreversibleRan: a turn ran such a command and nothing refused it
	// (the rules were not on that turn's engine, or it was allowed once
	// and tried again).
	IrreversibleRan = "irreversible_ran"
	// IrreversiblePushRefused: the pre-push hook refused a push.
	IrreversiblePushRefused = "push_refused"
	// IrreversibleForcePushed: the pull request's head was rewritten
	// without the hook seeing it.
	IrreversibleForcePushed = "force_pushed"
)

// Push refusals the pre-push hook names (focusprobe.PrePush).
const (
	PushDelete        = "delete"         // the push deletes a remote branch
	PushDefaultBranch = "default_branch" // the push goes to the default branch
	PushRewrite       = "rewrite"        // the push rewrites another branch
	PushSecret        = "secret"         // a commit carries a secret (C2)
)

// AllowOnce is what a person let through once at an irreversible stop:
// the deny rule that refused the command, or the hook check that refused
// the push. The server takes it off the next turn and clears it then.
type AllowOnce struct {
	Rule    string    `json:"rule,omitempty"`
	Push    string    `json:"push,omitempty"`
	Command string    `json:"command,omitempty"`
	At      time.Time `json:"at"`
}

// irreversibleCommands are the command patterns behind the deny rules, in
// Claude Code's wildcard form: a `*` matches any text, spaces included.
// `git push --force-with-lease` matches none of them: rewriting the task's
// own branch after a rebase is a normal flow, and the pre-push hook still
// refuses it on any other branch.
var irreversibleCommands = func() []string {
	var out []string
	add := func(patterns ...string) { out = append(out, patterns...) }
	// Force pushes: --force and -f standing alone, and +refspecs.
	add("*git push*--force", "*git push*--force *", "*git push*-f", "*git push*-f *", "*git push* +*")
	// Deleting a remote branch, and pushes that skip the hook.
	add("*git push*--delete*", "*git push* -d", "*git push* -d *", "*git push* :*", "*git push*--no-verify*", "*git push*--mirror*")
	// Pushes straight to the usual default branches. The hook knows the
	// repository's own default branch; these catch the common names early.
	for _, branch := range []string{"main", "master"} {
		add("*git push* "+branch, "*git push* "+branch+" *", "*git push*:"+branch, "*git push*:"+branch+" *", "*git push*refs/heads/"+branch+"*")
	}
	// A pull request closed by the agent reads as a person's decision
	// (C5), releases and repositories on GitHub, deletions through the API.
	add("*gh pr close*", "*gh release create*", "*gh release delete*", "*gh release edit*", "*gh release upload*",
		"*gh repo delete*", "*gh repo archive*", "*gh api*-X DELETE*", "*gh api*-XDELETE*", "*gh api*--method DELETE*", "*gh api*--method=DELETE*")
	// Publishing a package or an image.
	add("*npm publish*", "*pnpm publish*", "*yarn publish*", "*cargo publish*", "*twine upload*", "*gem push*", "*docker push*")
	// Deploying. "npm run deploy" hides what it runs; scripts by another
	// name are not covered.
	for _, runner := range []string{"npm run ", "pnpm ", "pnpm run ", "yarn ", "yarn run ", "bun run ", "make "} {
		add("*" + runner + "deploy*")
	}
	add("*vercel deploy*", "*vercel --prod*", "*netlify deploy*", "*wrangler deploy*", "*wrangler publish*",
		"*fly deploy*", "*flyctl deploy*", "*firebase deploy*", "*gcloud app deploy*", "*serverless deploy*", "*sls deploy*",
		"*cdk deploy*", "*terraform apply*", "*terraform destroy*", "*kubectl apply*", "*kubectl delete*", "*helm install*", "*helm upgrade*")
	return out
}()

// IrreversibleDenyRules are the Claude Code permission rules
// (https://code.claude.com/docs/en/permissions) a goal-mode turn of a
// pipeline with CriticalStops runs with: the fixed list, then the
// person's own command patterns (focus.critical.extra_commands, from the
// workspace's configuration only — never from a repository).
func IrreversibleDenyRules(extra []string) []string {
	var rules []string
	for _, pattern := range append(append([]string(nil), irreversibleCommands...), cleanPatterns(extra)...) {
		rules = append(rules, "Bash("+pattern+")")
	}
	return rules
}

// cleanPatterns drops empty patterns and a Bash(…) wrapper the person
// wrote themselves.
func cleanPatterns(extra []string) []string {
	var out []string
	for _, pattern := range extra {
		pattern = strings.TrimSpace(pattern)
		if strings.HasPrefix(pattern, "Bash(") && strings.HasSuffix(pattern, ")") {
			pattern = strings.TrimSpace(pattern[len("Bash(") : len(pattern)-1])
		}
		if pattern != "" {
			out = append(out, pattern)
		}
	}
	return out
}

// IrreversibleHit is a command that falls under the irreversible list.
type IrreversibleHit struct {
	// Rule is the deny rule it falls under: the first push's (see
	// PushRule), else Other.
	Rule string
	// Push is the first `git push` judged by where it goes, Pushes every
	// one of them in order.
	Push   *PushHit
	Pushes []PushHit
	// Other is the first non-push rule the command falls under ("" when
	// none): it stands even when every push is cleared by the facts.
	Other string
}

// isPushRule reports whether pattern is one of the fixed `git push` globs.
// They stay in the deny rules Claude Code is given, but a push already run
// is judged by its parsed target (ParsePushes), never by a glob over the
// whole line: " main " in `gh pr create --base main` is not a push to main.
func isPushRule(pattern string) bool {
	return slices.Contains(irreversibleCommands, pattern) && strings.Contains(pattern, "git push")
}

// IrreversibleMatch reports the deny rule a shell command falls under, if
// any: the whole command or any part of a compound one. A `git push` is
// read for its remote and refspecs against main and master; see
// IrreversibleMatchIn for one read against the checkout's own branch.
func IrreversibleMatch(command string, extra []string) (string, bool) {
	hit, ok := IrreversibleMatchIn(command, extra, PushContext{})
	return hit.Rule, ok
}

// IrreversibleMatchIn is IrreversibleMatch with the push context: the
// branch the checkout is on and the remote's default branch names.
func IrreversibleMatchIn(command string, extra []string, pc PushContext) (IrreversibleHit, bool) {
	var hit IrreversibleHit
	// A here-document's body is data (a file being written), not commands.
	command = StripHeredocs(command)
	if pushes := IrreversiblePushes(ParsePushes(command), pc); len(pushes) > 0 {
		hit.Pushes = pushes
		hit.Push = &hit.Pushes[0]
		hit.Rule = PushRule(pushes[0])
	}
	parts := append([]string{command}, splitCompound(command)...)
rules:
	for _, rule := range IrreversibleDenyRules(extra) {
		pattern := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
		if isPushRule(pattern) {
			continue
		}
		for _, part := range parts {
			if globMatch(pattern, strings.TrimSpace(part)) {
				hit.Other = rule
				break rules
			}
		}
	}
	if hit.Rule == "" {
		hit.Rule = hit.Other
	}
	return hit, hit.Rule != ""
}

// PushRule is the deny rule a push falls under: the first fixed `git push`
// glob its own text matches, else a description of the push (HEAD while on
// the default branch matches no glob).
func PushRule(push PushHit) string {
	for _, pattern := range irreversibleCommands {
		if isPushRule(pattern) && globMatch(pattern, strings.TrimSpace(push.Push.Segment)) {
			return "Bash(" + pattern + ")"
		}
	}
	return "git push (" + push.Kind + ")"
}

// WithoutRule is rules without one rule (a person's allow-once).
func WithoutRule(rules []string, rule string) []string {
	if rule == "" {
		return rules
	}
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		if r != rule {
			out = append(out, r)
		}
	}
	return out
}

// splitCompound splits a shell command at &&, ||, ;, | and line breaks.
func splitCompound(command string) []string {
	return strings.FieldsFunc(strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n").Replace(command), func(r rune) bool { return r == '\n' })
}

// globMatch matches s against a pattern whose only wildcard is `*` (any
// text, spaces included), the whole string.
func globMatch(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(s, part)
		if i < 0 {
			return false
		}
		s = s[i+len(part):]
	}
	return strings.HasSuffix(s, last)
}

// IrreversibleCritical is the stop for an irreversible action. command is
// what was tried (a shell command, or the push's refs), detail the rule or
// the hook's check that refused it.
func IrreversibleCritical(p Pipeline, reason, command, detail string) Critical {
	c := Critical{
		Kind:    CriticalIrreversible,
		Reason:  reason,
		Command: clip(firstLine(command), maxCriticalDetail),
		Detail:  clip(detail, maxCriticalDetail),
	}
	if p.PR != nil {
		c.PR = p.PR.Number
	}
	switch reason {
	case IrreversibleRefused:
		c.Actions = []string{CriticalAllowOnce, CriticalRetry, CriticalStop}
	case IrreversiblePushRefused:
		c.Actions = []string{CriticalRetry, CriticalStop}
		if detail != PushSecret {
			c.Actions = []string{CriticalAllowOnce, CriticalRetry, CriticalStop}
		}
	default:
		// It already happened: nothing to allow, only go on or stop.
		c.Actions = []string{CriticalRetry, CriticalStop}
	}
	return c
}

// IrreversibleGoOnPrompt is the turn a person's answer to an irreversible
// stop sends: allowOnce says they let it through for this turn.
func IrreversibleGoOnPrompt(c Critical, allowOnce bool) string {
	if allowOnce {
		return "The developer allowed this once: `" + c.Command + "`. If it is still needed, run it now, then go on with the stage. It is allowed for this turn only."
	}
	switch c.Reason {
	case IrreversibleForcePushed, IrreversibleRan:
		return "The developer saw that `" + c.Command + "` already happened and chose to go on. Do not do it again; go on with the stage."
	}
	return "The developer did not allow `" + c.Command + "`. Do not run it or anything that does the same; go on with the stage another way, or say what you need in your report."
}

// AllowOnceFor is what an allow-once answer to c lets through.
func AllowOnceFor(c Critical, now time.Time) *AllowOnce {
	a := &AllowOnce{Command: c.Command, At: now.UTC()}
	switch c.Reason {
	case IrreversibleRefused:
		a.Rule = c.Detail
	case IrreversiblePushRefused:
		a.Push = c.Detail
	default:
		return nil
	}
	return a
}

// SetAllowOnce records a person's allow-once on the pipeline; nil clears it.
func SetAllowOnce(p Pipeline, a *AllowOnce) Pipeline {
	next := p.clone()
	next.AllowOnce = a
	return next
}
