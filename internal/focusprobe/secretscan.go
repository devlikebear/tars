package focusprobe

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/secrets"
)

// Secrets in outgoing changes (C2, docs/decisions/focus-first-autonomy.md
// phase 1b). ScanOutgoing looks only at the lines a range of commits adds:
// with gitleaks when this host has it (its rules, entropy checks and the
// repository's own .gitleaks.toml / .gitleaksignore), else the lines
// secrets.RedactText would change. A hit names a file, a line and a
// fingerprint; the value is never kept.
//
// It misses keys in formats no rule knows, values split or encoded, binary
// files, and anything sent by other means than git (curl).

// GitleaksEnv names a gitleaks binary to use instead of searching.
const GitleaksEnv = "TARS_FOCUS_GITLEAKS_PATH"

// secretScanTimeout bounds one scan: a push or a gate waits on it.
const secretScanTimeout = 60 * time.Second

// FindGitleaks is the gitleaks binary to scan with, or "" for the
// fallback: GitleaksEnv when it names one, else PATH, else the usual
// install folders (a server under launchd has none of them on PATH).
func FindGitleaks() string {
	if p := strings.TrimSpace(os.Getenv(GitleaksEnv)); p != "" {
		if isExecutable(p) {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath("gitleaks"); err == nil {
		return p
	}
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if p := filepath.Join(dir, "gitleaks"); isExecutable(p) {
			return p
		}
	}
	return ""
}

func isExecutable(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

// ScanOutgoing reports what looks like a secret in the lines the commits
// base..head add in dir. gitleaks is the binary FindGitleaks gave ("" for
// the fallback). An error means the scan could not run: callers refuse
// rather than let an unscanned change through.
func ScanOutgoing(ctx context.Context, dir, base, head, gitleaks string) ([]focuspipeline.SecretHit, error) {
	if head == "" {
		head = "HEAD"
	}
	if !IsGitObjectID(base) || (head != "HEAD" && !IsGitObjectID(head)) {
		return nil, errors.New("secret scan: base and head must be commit ids")
	}
	ctx, cancel := context.WithTimeout(ctx, secretScanTimeout)
	defer cancel()
	if gitleaks != "" {
		return scanGitleaks(ctx, dir, base, head, gitleaks)
	}
	return scanRedact(ctx, dir, base, head)
}

// gitleaksFinding is the part of gitleaks' JSON report kept: never Secret
// or Match.
type gitleaksFinding struct {
	RuleID    string `json:"RuleID"`
	File      string `json:"File"`
	StartLine int    `json:"StartLine"`
	Commit    string `json:"Commit"`
}

func scanGitleaks(ctx context.Context, dir, base, head, bin string) ([]focuspipeline.SecretHit, error) {
	// The repository is the working directory, never an argument: a folder
	// name is not an option gitleaks could misread.
	cmd := exec.CommandContext(ctx, bin, "git", ".", // NOSONAR: the person's own gitleaks, found like their other tools.
		"--log-opts", base+".."+head,
		"--report-format", "json", "--report-path", "-",
		"--redact", "--no-banner", "--exit-code", "0", "--log-level", "error")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("secret scan: gitleaks did not run")
	}
	var findings []gitleaksFinding
	if text := strings.TrimSpace(string(out)); text != "" {
		if err := json.Unmarshal([]byte(text), &findings); err != nil {
			return nil, errors.New("secret scan: gitleaks report unreadable")
		}
	}
	hits := make([]focuspipeline.SecretHit, 0, len(findings))
	seen := map[string]bool{}
	for _, f := range findings {
		// The same secret in several commits of the range is one place.
		fp := fingerprint(f.File, f.RuleID, strconv.Itoa(f.StartLine))
		if seen[fp] {
			continue
		}
		seen[fp] = true
		hits = append(hits, focuspipeline.SecretHit{File: f.File, Line: f.StartLine, Rule: f.RuleID, Fingerprint: fp})
	}
	return hits, nil
}

// scanRedact is the fallback: an added line secrets.RedactText would
// change holds something shaped like a secret.
func scanRedact(ctx context.Context, dir, base, head string) ([]focuspipeline.SecretHit, error) {
	out, err := RunGit(ctx, secretScanTimeout, dir, nil, "diff", "--no-color", "--no-ext-diff", "--unified=0", base, head)
	if err != nil {
		return nil, errors.New("secret scan: git diff failed")
	}
	return redactHits(out), nil
}

// redactHits reads a zero-context diff and keeps the added lines
// secrets.RedactText changes.
func redactHits(diff string) []focuspipeline.SecretHit {
	var hits []focuspipeline.SecretHit
	file, line := "", 0
	sc := bufio.NewScanner(strings.NewReader(diff))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		text := sc.Text()
		switch {
		case strings.HasPrefix(text, "+++ "):
			file = strings.TrimPrefix(strings.TrimPrefix(text, "+++ "), "b/")
			if file == "/dev/null" {
				file = ""
			}
		case strings.HasPrefix(text, "@@"):
			line = hunkStart(text)
		case strings.HasPrefix(text, "+") && file != "":
			added := text[1:]
			if secrets.RedactText(added) != added {
				hits = append(hits, focuspipeline.SecretHit{File: file, Line: line, Rule: "redact", Fingerprint: fingerprint(file, "redact", strings.TrimSpace(added))})
			}
			line++
		}
	}
	return hits
}

// hunkStart is the new file's first line in "@@ -a,b +c,d @@".
func hunkStart(header string) int {
	i := strings.Index(header, " +")
	if i < 0 {
		return 0
	}
	rest := header[i+2:]
	if j := strings.IndexAny(rest, ", "); j >= 0 {
		rest = rest[:j]
	}
	n, _ := strconv.Atoi(rest)
	return n
}

// fingerprint is a short hash naming a hit across runs without keeping
// what it found.
func fingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// OutgoingBase is the commit a push of ref is measured from: the remote's
// old value when it has one we know, else where the pushed commit leaves
// the remote's default branch. "" when there is none to measure from.
func OutgoingBase(ctx context.Context, dir, remote string, ref PushRef) string {
	if !zeroID(ref.RemoteSHA) && IsGitObjectID(ref.RemoteSHA) {
		if _, known := IsAncestor(ctx, dir, ref.RemoteSHA, ref.RemoteSHA); known {
			return ref.RemoteSHA
		}
	}
	if !IsGitObjectID(ref.LocalSHA) || strings.HasPrefix(remote, "-") {
		return ""
	}
	for branch := range defaultBranches(ctx, dir, remote) {
		out, err := RunGit(ctx, GitTimeout, dir, nil, "merge-base", ref.LocalSHA, "refs/remotes/"+remote+"/"+branch)
		if base := strings.TrimSpace(out); err == nil && IsGitObjectID(base) {
			return base
		}
	}
	return ""
}

// GateBase is where a task's branch leaves the remote's default branch,
// for the scan before goal mode approves the PR or merge gate.
func GateBase(ctx context.Context, dir string) string {
	return OutgoingBase(ctx, dir, "origin", PushRef{LocalSHA: headOf(ctx, dir), RemoteSHA: zeroIDValue})
}

const zeroIDValue = "0000000000000000000000000000000000000000"

func headOf(ctx context.Context, dir string) string {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// SecretsOK are the hit fingerprints a person allowed, kept beside a
// session's push marks so its hook can read them.
const secretsOKFile = "secrets-ok.json"

// WriteSecretsOK records the allowed fingerprints for the hook.
func WriteSecretsOK(marks string, fingerprints []string) error {
	if marks == "" {
		return nil
	}
	if err := os.MkdirAll(marks, 0o700); err != nil {
		return err
	}
	return writeMarkFile(filepath.Join(marks, secretsOKFile), fingerprints)
}

// ReadSecretsOK is what WriteSecretsOK recorded; nothing when unreadable.
func ReadSecretsOK(marks string) []string {
	if marks == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(marks, secretsOKFile))
	if err != nil {
		return nil
	}
	var out []string
	if json.Unmarshal(data, &out) != nil {
		return nil
	}
	return out
}

// PrePushSecrets scans what each pushed ref adds and refuses the refs that
// add something that looks like a secret and is not in allowed. A ref
// already refused, a deletion, or one with nothing to measure from is not
// scanned. When gitleaks cannot run the fallback scans instead; when no
// scan can run the ref is refused with no hits: a push nobody checked
// does not go out.
func PrePushSecrets(ctx context.Context, dir, remote string, refs []PushRef, skip map[string]bool, allowed []string, gitleaks string) []PushRefusal {
	var out []PushRefusal
	for _, ref := range refs {
		if skip[ref.RemoteRef] || zeroID(ref.LocalSHA) || !IsGitObjectID(ref.LocalSHA) {
			continue
		}
		base := OutgoingBase(ctx, dir, remote, ref)
		if base == "" || base == ref.LocalSHA {
			continue
		}
		hits, err := ScanOutgoing(ctx, dir, base, ref.LocalSHA, gitleaks)
		if err != nil && gitleaks != "" {
			hits, err = ScanOutgoing(ctx, dir, base, ref.LocalSHA, "")
		}
		if err != nil {
			out = append(out, PushRefusal{Kind: focuspipeline.PushSecret, Ref: ref.RemoteRef})
			continue
		}
		p := focuspipeline.Pipeline{SecretsAllowed: allowed}
		if hits = focuspipeline.UnallowedSecrets(p, hits); len(hits) > 0 {
			out = append(out, PushRefusal{Kind: focuspipeline.PushSecret, Ref: ref.RemoteRef, Hits: hits})
		}
	}
	return out
}
