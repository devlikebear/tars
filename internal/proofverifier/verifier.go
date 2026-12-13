// Package proofverifier provides deterministic, provenance-rich verification
// for durable scheduler completion gates.
package proofverifier

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/procscope"
	"github.com/devlikebear/tars/internal/shellexec"
	"github.com/devlikebear/tars/internal/workscheduler"
	"github.com/devlikebear/tars/internal/workstore"
)

const (
	defaultName        = "deterministic"
	defaultTimeout     = 5 * time.Minute
	maximumURLBodySize = 4 << 20
	// commandWaitDelay bounds how long Wait blocks on pipe I/O after the shell
	// is signaled on timeout. Verified commands are arbitrary shell strings and
	// may leave descendants holding the output pipe; see configureCommand.
	commandWaitDelay = 5 * time.Second
)

type Options struct {
	Name                string
	ID                  string
	RootDir             string
	Timeout             time.Duration
	CommandRunner       CommandRunner
	HTTPClient          *http.Client
	LookupIP            func(context.Context, string) ([]net.IPAddr, error)
	AllowHTTP           bool
	AllowPrivateNetwork bool
	LLMJudge            LLMJudge
	Now                 func() time.Time
	// Excerpt makes the stdout/stderr excerpts of a command's proof from
	// its full output and a byte limit. nil keeps the head of the output
	// (the shared default); the focus build loop passes one that keeps the
	// failure.
	Excerpt func(text string, limit int) string
	// Scope, when set, collects every process a command starts and leaves
	// stopping them to the caller (procscope.Scope.Close): a focus
	// verification's e2e_setup starts a server the e2e goals still need.
	// Without it each command's own processes — its process group and what
	// left it — are stopped as soon as the command returns.
	Scope *procscope.Scope
	// Env adds NAME=value entries to every command's environment, after
	// the inherited one (a focus verification passes the machine-wide
	// console-e2e lock's holder, internal/machinelock).
	Env []string
}

type CommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
	Duration time.Duration
}

type CommandRunner interface {
	Run(context.Context, string, string, time.Duration) (CommandResult, error)
}

type JudgeRequest struct {
	Objective    string
	Requirement  workstore.ProofRequirement
	WorkerOutput json.RawMessage
	MaxTokens    int64
	MaxCostUSD   float64
}

type JudgeResult struct {
	Status    workstore.ProofStatus
	Rationale string
	Model     string
	Tokens    int64
	CostUSD   float64
	InputJSON json.RawMessage
}

type LLMJudge interface {
	Judge(context.Context, JudgeRequest) (JudgeResult, error)
}

type Engine struct {
	name                string
	id                  string
	rootDir             string
	timeout             time.Duration
	runner              CommandRunner
	client              *http.Client
	lookupIP            func(context.Context, string) ([]net.IPAddr, error)
	allowHTTP           bool
	allowPrivateNetwork bool
	judge               LLMJudge
	now                 func() time.Time
	environmentJSON     json.RawMessage
	excerpt             func(string, int) string
}

func New(opts Options) (*Engine, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		return nil, fmt.Errorf("proofverifier: verifier identity is required")
	}
	rootDir := strings.TrimSpace(opts.RootDir)
	if rootDir == "" {
		return nil, fmt.Errorf("proofverifier: root directory is required")
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("proofverifier: resolve root directory: %w", err)
	}
	absRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, fmt.Errorf("proofverifier: resolve root directory: %w", err)
	}
	rootFS, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, fmt.Errorf("proofverifier: root directory is unavailable")
	}
	defer func() { _ = rootFS.Close() }()
	info, err := rootFS.Stat(".")
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("proofverifier: root directory is unavailable")
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = defaultName
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	runner := opts.CommandRunner
	if runner == nil {
		runner = processCommandRunner{scope: opts.Scope, env: append([]string(nil), opts.Env...)}
	}
	lookupIP := opts.LookupIP
	if lookupIP == nil {
		lookupIP = func(ctx context.Context, host string) ([]net.IPAddr, error) {
			return net.DefaultResolver.LookupIPAddr(ctx, host)
		}
	}
	environmentJSON, err := json.Marshal(map[string]any{
		"process_role": "independent-proof-verifier",
		"runner":       "subprocess",
		"root_dir":     absRoot,
		"goos":         runtime.GOOS,
		"goarch":       runtime.GOARCH,
	})
	if err != nil {
		return nil, fmt.Errorf("proofverifier: encode environment: %w", err)
	}
	engine := &Engine{
		name: name, id: id, rootDir: absRoot, timeout: timeout, runner: runner,
		lookupIP: lookupIP, allowHTTP: opts.AllowHTTP,
		allowPrivateNetwork: opts.AllowPrivateNetwork, judge: opts.LLMJudge,
		now: now, environmentJSON: environmentJSON, excerpt: opts.Excerpt,
	}
	engine.client = cloneHTTPClient(opts.HTTPClient, timeout, engine.validateURLTarget)
	return engine, nil
}

func (engine *Engine) Name() string { return engine.name }

func (engine *Engine) Identity() workscheduler.VerifierIdentity {
	return workscheduler.VerifierIdentity{
		ID: engine.id, EnvironmentJSON: append(json.RawMessage(nil), engine.environmentJSON...),
	}
}

func (engine *Engine) Verify(ctx context.Context, request workscheduler.VerificationRequest) (workscheduler.VerificationResult, error) {
	requirement := request.Requirement
	switch {
	case strings.TrimSpace(requirement.Command) != "":
		return engine.verifyCommand(ctx, requirement)
	case len(requirement.Paths) > 0:
		return engine.verifyArtifacts(ctx, requirement)
	case strings.TrimSpace(requirement.URL) != "":
		return engine.verifyURL(ctx, requirement)
	default:
		return engine.verifyWithLLM(ctx, request)
	}
}

func (engine *Engine) verifyCommand(ctx context.Context, requirement workstore.ProofRequirement) (workscheduler.VerificationResult, error) {
	before, err := engine.snapshotPaths(ctx, requirement.Paths)
	if err != nil {
		return failedResult(engine.now(), "verification subject is unavailable", err.Error()), nil
	}
	command := strings.TrimSpace(requirement.Command)
	result, err := engine.runner.Run(ctx, engine.rootDir, command, engine.timeout)
	if err != nil {
		return workscheduler.VerificationResult{}, fmt.Errorf("proofverifier: run command: %w", err)
	}
	after, snapshotErr := engine.snapshotPaths(ctx, requirement.Paths)
	if snapshotErr != nil {
		return failedResult(engine.now(), "verification subject changed unexpectedly", snapshotErr.Error()), nil
	}
	status := workstore.ProofStatusPassed
	rationale := "command exited with code 0"
	if result.ExitCode != 0 || result.TimedOut {
		status = workstore.ProofStatusFailed
		if result.TimedOut {
			rationale = "command timed out"
		} else {
			rationale = fmt.Sprintf("command exited with code %d", result.ExitCode)
		}
	}
	inputJSON, _ := json.Marshal(map[string]any{
		"command": command, "exit_code": result.ExitCode, "timed_out": result.TimedOut,
		"duration_ms": result.Duration.Milliseconds(), "stdout_digest": digestText(result.Stdout),
		"stderr_digest": digestText(result.Stderr), "stdout_excerpt": engine.excerptOf(result.Stdout, 4096),
		"stderr_excerpt": engine.excerptOf(result.Stderr, 4096), "subject_before": before.SubjectDigest,
		"subject_after": after.SubjectDigest,
	})
	return workscheduler.VerificationResult{
		Status: status, Summary: "deterministic command verification",
		Rationale: rationale, SubjectDigest: after.SubjectDigest,
		InputJSON: inputJSON, ArtifactDigestsJSON: after.ArtifactDigestsJSON,
		ObservedAt: timePointer(engine.now().UTC()),
	}, nil
}

func (engine *Engine) verifyArtifacts(ctx context.Context, requirement workstore.ProofRequirement) (workscheduler.VerificationResult, error) {
	snapshot, err := engine.snapshotPaths(ctx, requirement.Paths)
	if err != nil {
		return failedResult(engine.now(), "artifact verification failed", err.Error()), nil
	}
	status := workstore.ProofStatusPassed
	rationale := fmt.Sprintf("verified %d artifact files", snapshot.Count)
	var expected struct {
		ExpectedDigests map[string]string `json:"expected_digests"`
	}
	if len(requirement.InputJSON) > 0 {
		if err := json.Unmarshal(requirement.InputJSON, &expected); err != nil {
			return failedResult(engine.now(), "artifact verification failed", "invalid expected digest policy"), nil
		}
	}
	for path, digest := range expected.ExpectedDigests {
		if snapshot.ByPath[filepath.ToSlash(filepath.Clean(path))] != strings.TrimSpace(digest) {
			status = workstore.ProofStatusFailed
			rationale = fmt.Sprintf("artifact digest mismatch for %s", path)
			break
		}
	}
	inputJSON, _ := json.Marshal(map[string]any{"paths": requirement.Paths, "expected_digests": expected.ExpectedDigests})
	return workscheduler.VerificationResult{
		Status: status, Summary: "artifact digest verification", Rationale: rationale,
		SubjectDigest: snapshot.SubjectDigest, InputJSON: inputJSON,
		ArtifactDigestsJSON: snapshot.ArtifactDigestsJSON,
		ObservedAt:          timePointer(engine.now().UTC()),
	}, nil
}

func (engine *Engine) verifyURL(ctx context.Context, requirement workstore.ProofRequirement) (workscheduler.VerificationResult, error) {
	result, err := engine.fetchURL(ctx, requirement.URL)
	if err != nil {
		return failedResult(engine.now(), "URL verification failed", err.Error()), nil
	}
	status := workstore.ProofStatusPassed
	rationale := fmt.Sprintf("HTTPS endpoint returned status %d", result.StatusCode)
	if result.StatusCode < http.StatusOK || result.StatusCode >= http.StatusMultipleChoices {
		status = workstore.ProofStatusFailed
		rationale = fmt.Sprintf("HTTPS endpoint returned status %d", result.StatusCode)
	}
	return workscheduler.VerificationResult{
		Status: status, Summary: "URL verification", Rationale: rationale,
		SubjectDigest: result.SubjectDigest, InputJSON: result.InputJSON,
		ArtifactDigestsJSON: result.ArtifactDigestsJSON,
		ObservedAt:          timePointer(engine.now().UTC()),
	}, nil
}

func (engine *Engine) verifyWithLLM(ctx context.Context, request workscheduler.VerificationRequest) (workscheduler.VerificationResult, error) {
	policy := request.Execution.Claim.Schedule.Policy.Proof
	subjectDigest := digestJSON(map[string]any{"requirement": request.Requirement, "worker_output": request.Result.OutputJSON})
	if !policy.AllowLLMFallback || engine.judge == nil {
		return workscheduler.VerificationResult{
			Status: workstore.ProofStatusPending, Summary: "semantic verification pending",
			Rationale:     "no deterministic verifier is declared and LLM fallback is not available",
			SubjectDigest: subjectDigest,
		}, nil
	}
	if policy.MaxLLMTokens <= 0 || policy.MaxLLMCostUSD <= 0 {
		return workscheduler.VerificationResult{
			Status: workstore.ProofStatusPending, Summary: "semantic verification pending",
			Rationale: "LLM judge budgets are not configured", SubjectDigest: subjectDigest,
		}, nil
	}
	judged, err := engine.judge.Judge(ctx, JudgeRequest{
		Objective: request.Execution.Work.Objective, Requirement: request.Requirement,
		WorkerOutput: request.Result.OutputJSON, MaxTokens: policy.MaxLLMTokens,
		MaxCostUSD: policy.MaxLLMCostUSD,
	})
	if err != nil {
		return workscheduler.VerificationResult{}, fmt.Errorf("proofverifier: LLM judge: %w", err)
	}
	status := judged.Status
	if status != workstore.ProofStatusPassed && status != workstore.ProofStatusFailed {
		status = workstore.ProofStatusPending
	}
	if judged.Tokens > policy.MaxLLMTokens || judged.CostUSD > policy.MaxLLMCostUSD {
		status = workstore.ProofStatusPending
	}
	inputJSON, _ := json.Marshal(map[string]any{
		"model": judged.Model, "tokens": judged.Tokens, "cost_usd": judged.CostUSD,
		"judge_input": judged.InputJSON,
	})
	return workscheduler.VerificationResult{
		Status: status, Summary: "bounded LLM judge verification",
		Rationale: strings.TrimSpace(judged.Rationale), SubjectDigest: subjectDigest,
		InputJSON: inputJSON, ObservedAt: timePointer(engine.now().UTC()),
		UsedLLM: true, Tokens: judged.Tokens, CostUSD: judged.CostUSD,
	}, nil
}

type fileDigest struct {
	Path      string `json:"path"`
	Digest    string `json:"digest"`
	SizeBytes int64  `json:"size_bytes"`
}

// maxListedArtifacts is how many per-file digests one proof may carry. A
// proof is stored once in the session's task file and again in the work
// ledger for every revision of it, so a list of the whole repository (1,749
// files, 274 KB per verification command) grew task files to tens of
// megabytes and the ledger to gigabytes.
const maxListedArtifacts = 256

// treeDigest stands in for the per-file list when it is not recorded: the
// subject digest already commits to every path, digest and size in it.
type treeDigest struct {
	Path      string `json:"path"`
	Digest    string `json:"digest"`
	SizeBytes int64  `json:"size_bytes"`
	Files     int    `json:"files"`
}

type pathSnapshot struct {
	SubjectDigest string
	// ArtifactDigestsJSON lists each file when the requirement declared its
	// paths and they hold at most maxListedArtifacts files. A snapshot of the
	// whole workspace, or a longer list, is one treeDigest entry instead.
	ArtifactDigestsJSON json.RawMessage
	ByPath              map[string]string
	Count               int
}

func (engine *Engine) snapshotPaths(ctx context.Context, requested []string) (pathSnapshot, error) {
	paths := requested
	// listed is true when the paths come from git's own listing rather than
	// the requirement. That listing names every tracked file, also one the
	// work deleted and has not committed yet, so a listed path that is gone
	// is left out of the snapshot instead of failing it.
	listed := len(paths) == 0
	if listed {
		tracked, err := engine.workspaceFiles(ctx)
		if err != nil {
			return pathSnapshot{}, err
		}
		paths = tracked
	}
	rootFS, err := os.OpenRoot(engine.rootDir)
	if err != nil {
		return pathSnapshot{}, fmt.Errorf("proofverifier: open verifier root: %w", err)
	}
	defer func() { _ = rootFS.Close() }()
	files := make(map[string]fileDigest)
	for _, requestedPath := range paths {
		if err := ctx.Err(); err != nil {
			return pathSnapshot{}, err
		}
		relative, err := engine.confinedPath(requestedPath)
		if err != nil {
			return pathSnapshot{}, err
		}
		info, err := rootFS.Lstat(filepath.FromSlash(relative))
		if err != nil {
			if listed && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return pathSnapshot{}, fmt.Errorf("path %q: %w", requestedPath, err)
		}
		if info.IsDir() {
			err = fs.WalkDir(rootFS.FS(), relative, func(path string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if path != relative && entry.IsDir() && excludedDirectory(entry.Name()) {
					return filepath.SkipDir
				}
				if entry.IsDir() {
					return nil
				}
				return engine.addFileDigest(rootFS, files, path)
			})
			if err != nil {
				return pathSnapshot{}, fmt.Errorf("walk path %q: %w", relative, err)
			}
			continue
		}
		if err := engine.addFileDigest(rootFS, files, relative); err != nil {
			return pathSnapshot{}, err
		}
	}
	ordered := make([]fileDigest, 0, len(files))
	for _, item := range files {
		ordered = append(ordered, item)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Path < ordered[j].Path })
	encoded, err := json.Marshal(ordered)
	if err != nil {
		return pathSnapshot{}, fmt.Errorf("encode artifact digests: %w", err)
	}
	byPath := make(map[string]string, len(ordered))
	var totalBytes int64
	for _, item := range ordered {
		byPath[item.Path] = item.Digest
		totalBytes += item.SizeBytes
	}
	subjectDigest := digestBytes(encoded)
	recorded := json.RawMessage(encoded)
	if len(requested) == 0 || len(ordered) > maxListedArtifacts {
		recorded, err = json.Marshal([]treeDigest{{Path: ".", Digest: subjectDigest, SizeBytes: totalBytes, Files: len(ordered)}})
		if err != nil {
			return pathSnapshot{}, fmt.Errorf("encode artifact tree digest: %w", err)
		}
	}
	return pathSnapshot{
		SubjectDigest: subjectDigest, ArtifactDigestsJSON: recorded,
		ByPath: byPath, Count: len(ordered),
	}, nil
}

func (engine *Engine) workspaceFiles(ctx context.Context) ([]string, error) {
	command := exec.CommandContext(ctx, "git", "-C", engine.rootDir, "ls-files", "-co", "--exclude-standard", "-z")
	raw, err := command.Output()
	if err == nil {
		parts := strings.Split(string(raw), "\x00")
		paths := make([]string, 0, len(parts))
		for _, path := range parts {
			if strings.TrimSpace(path) != "" {
				paths = append(paths, path)
			}
		}
		if len(paths) > 0 {
			return paths, nil
		}
	}
	return []string{"."}, nil
}

func (engine *Engine) confinedPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("proofverifier: empty artifact path")
	}
	absolute := path
	if !filepath.IsAbs(absolute) {
		absolute = filepath.Join(engine.rootDir, absolute)
	}
	absolute = filepath.Clean(absolute)
	relative, err := filepath.Rel(engine.rootDir, absolute)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("proofverifier: path %q escapes verifier root", path)
	}
	return filepath.ToSlash(relative), nil
}

func (engine *Engine) addFileDigest(rootFS *os.Root, files map[string]fileDigest, relative string) error {
	localPath := filepath.FromSlash(relative)
	info, err := rootFS.Lstat(localPath)
	if err != nil {
		return err
	}
	var raw []byte
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := rootFS.Readlink(localPath)
		if err != nil {
			return err
		}
		raw = []byte("symlink:" + target)
	} else if info.Mode().IsRegular() {
		raw, err = rootFS.ReadFile(localPath)
		if err != nil {
			return err
		}
	} else {
		return nil
	}
	key := filepath.ToSlash(filepath.Clean(localPath))
	files[key] = fileDigest{Path: key, Digest: digestBytes(raw), SizeBytes: info.Size()}
	return nil
}

func excludedDirectory(name string) bool {
	switch name {
	case ".git", ".tars", "node_modules":
		return true
	default:
		return false
	}
}

type urlSnapshot struct {
	StatusCode          int
	SubjectDigest       string
	InputJSON           json.RawMessage
	ArtifactDigestsJSON json.RawMessage
}

func (engine *Engine) fetchURL(ctx context.Context, rawURL string) (urlSnapshot, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return urlSnapshot{}, fmt.Errorf("parse URL: %w", err)
	}
	if err := engine.validateURLTarget(ctx, parsed); err != nil {
		return urlSnapshot{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return urlSnapshot{}, fmt.Errorf("create URL request: %w", err)
	}
	response, err := engine.client.Do(request)
	if err != nil {
		return urlSnapshot{}, fmt.Errorf("request URL: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, maximumURLBodySize+1))
	if err != nil {
		return urlSnapshot{}, fmt.Errorf("read URL response: %w", err)
	}
	if len(body) > maximumURLBodySize {
		return urlSnapshot{}, fmt.Errorf("URL response exceeds %d bytes", maximumURLBodySize)
	}
	bodyDigest := digestBytes(body)
	inputJSON, _ := json.Marshal(map[string]any{
		"url": response.Request.URL.String(), "status_code": response.StatusCode,
		"etag": response.Header.Get("ETag"), "last_modified": response.Header.Get("Last-Modified"),
		"body_digest": bodyDigest,
	})
	artifacts, _ := json.Marshal([]fileDigest{{Path: response.Request.URL.String(), Digest: bodyDigest, SizeBytes: int64(len(body))}})
	return urlSnapshot{
		StatusCode: response.StatusCode, SubjectDigest: digestBytes(inputJSON),
		InputJSON: inputJSON, ArtifactDigestsJSON: artifacts,
	}, nil
}

func (engine *Engine) validateURLTarget(ctx context.Context, target *url.URL) error {
	if target == nil || strings.TrimSpace(target.Hostname()) == "" {
		return fmt.Errorf("proofverifier: URL host is required")
	}
	if target.Scheme != "https" && (!engine.allowHTTP || target.Scheme != "http") {
		return fmt.Errorf("proofverifier: only HTTPS verification URLs are allowed")
	}
	addresses, err := engine.lookupIP(ctx, target.Hostname())
	if err != nil {
		return fmt.Errorf("proofverifier: resolve URL host: %w", err)
	}
	if len(addresses) == 0 {
		return fmt.Errorf("proofverifier: URL host has no addresses")
	}
	if engine.allowPrivateNetwork {
		return nil
	}
	for _, address := range addresses {
		ip := address.IP
		if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return fmt.Errorf("proofverifier: URL resolves to a non-public address")
		}
	}
	return nil
}

func cloneHTTPClient(source *http.Client, timeout time.Duration, validate func(context.Context, *url.URL) error) *http.Client {
	client := http.Client{Timeout: timeout}
	if source != nil {
		client = *source
		if client.Timeout <= 0 {
			client.Timeout = timeout
		}
	}
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("proofverifier: too many URL redirects")
		}
		if err := validate(request.Context(), request.URL); err != nil {
			return err
		}
		if previous != nil {
			return previous(request, via)
		}
		return nil
	}
	return &client
}

// processCommandRunner runs a command in a shell. Nothing the command starts
// outlives it: with no shared scope, the command's process group and every
// descendant that left it are stopped once the shell returns; with one, they
// are added to it for the caller to stop.
type processCommandRunner struct {
	scope *procscope.Scope
	// env is added after the inherited environment (Options.Env).
	env []string
}

// leftoverGrace is how long stopping a command's leftovers waits between
// SIGTERM and SIGKILL.
const leftoverGrace = 2 * time.Second

func (runner processCommandRunner) Run(ctx context.Context, directory, command string, timeout time.Duration) (CommandResult, error) {
	shell, err := shellexec.Executable()
	if err != nil {
		return CommandResult{}, fmt.Errorf("proofverifier: %w", err)
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	startedAt := time.Now()
	// -c, not -lc: a login shell sources /etc/profile, /etc/profile.d/* and
	// ~/.profile first, and whatever they print lands on the same stdout the
	// verified command writes to. Since stdout is hashed into the proof record
	// (stdout_digest) and excerpted into it, that noise makes one command
	// digest differently on different machines. The command still inherits this
	// process's environment, PATH included, via verifierEnvironment.
	cmd := exec.CommandContext(commandCtx, shell, "-c", command)
	cmd.Dir = directory
	scope := runner.scope
	if scope == nil {
		scope = procscope.New("verify")
	}
	cmd.Env = append(append(verifierEnvironment(), runner.env...), scope.Env())
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	configureCommand(cmd)
	err = cmd.Start()
	if err == nil {
		scope.Add(cmd.Process.Pid)
		err = cmd.Wait()
		if runner.scope == nil {
			procscope.KillGroup(cmd.Process.Pid, leftoverGrace)
			scope.Close(context.Background(), leftoverGrace)
		}
	}
	result := CommandResult{Stdout: stdout.String(), Stderr: stderr.String(), Duration: time.Since(startedAt)}
	if commandCtx.Err() != nil {
		result.ExitCode = -1
		result.TimedOut = errors.Is(commandCtx.Err(), context.DeadlineExceeded)
		return result, nil
	}
	if err == nil {
		return result, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	return CommandResult{}, err
}

func verifierEnvironment() []string {
	environment := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(name)
		if strings.Contains(upper, "API_KEY") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "CREDENTIAL") {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment, "TARS_EXECUTION_ROLE=proof-verifier")
}

func failedResult(now time.Time, summary, rationale string) workscheduler.VerificationResult {
	return workscheduler.VerificationResult{
		Status: workstore.ProofStatusFailed, Summary: summary,
		Rationale: strings.TrimSpace(rationale), ObservedAt: timePointer(now.UTC()),
	}
}

func digestText(value string) string { return digestBytes([]byte(value)) }

func digestBytes(value []byte) string {
	digest := sha256.Sum256(value)
	return fmt.Sprintf("sha256:%x", digest[:])
}

func digestJSON(value any) string {
	raw, _ := json.Marshal(value)
	return digestBytes(raw)
}

func timePointer(value time.Time) *time.Time { return &value }

// excerptOf is the proof's excerpt of a command's output.
func (engine *Engine) excerptOf(value string, limit int) string {
	if engine.excerpt != nil {
		return engine.excerpt(strings.TrimSpace(value), limit)
	}
	return truncateText(value, limit)
}

func truncateText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}
