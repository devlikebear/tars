package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/tarsserver"
	"github.com/spf13/cobra"
)

// devMemoryTempDirs are the temporary folders whose sessions are TARS's;
// tests swap it so their fixtures, which live under the system temp folder,
// are read.
var devMemoryTempDirs = devmemory.DefaultTempDirs

// devMemoryRunOnce runs one extraction (tars memory dev run --once); tests
// swap it so no model is reached.
var devMemoryRunOnce = tarsserver.RunDevMemoryOnce

type memoryOptions struct {
	configPath string
}

func newMemoryCommand(stdout io.Writer) *cobra.Command {
	opts := &memoryOptions{}
	cmd := &cobra.Command{
		Use:          "memory",
		Short:        "Inspect TARS memory",
		SilenceUsage: true,
	}
	cmd.PersistentFlags().StringVar(&opts.configPath, "config", "", "config file path")
	cmd.AddCommand(newMemoryDevCommand(stdout, opts))
	return cmd
}

func newMemoryDevCommand(stdout io.Writer, opts *memoryOptions) *cobra.Command {
	dev := &cobra.Command{
		Use:   "dev",
		Short: "Development memory: your own Claude Code and Codex session logs (off by default)",
		Long: "Development memory reads your own Claude Code and Codex session logs for the\n" +
			"repositories TARS works on (docs/decisions/focus-first-autonomy.md §8).\n" +
			"When on, each new session goes once to a model of the vendor it already\n" +
			"went to, nightly or with `run --once`, and only the notes whose quote is\n" +
			"really in the session are kept. No log text is copied into the workspace.\n" +
			"Gemini CLI chat files are read only when dev_memory.sources.gemini is set.",
		SilenceUsage: true,
	}

	var dryRun, asJSON bool
	scan := &cobra.Command{
		Use:          "scan --dry-run",
		Short:        "Count what would be read from the logs, without writing or sending anything",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !dryRun {
				return errors.New("scan only counts: use `tars memory dev scan --dry-run`, or `tars memory dev run --once` to read and extract for real")
			}
			cfg, err := loadMemoryConfig(opts)
			if err != nil {
				return err
			}
			targets, err := devMemoryTargets(cmd, cfg)
			if err != nil {
				return err
			}
			report, err := devmemory.Scan(cmd.Context(), devmemory.Options{
				Workspace:    cfg.WorkspaceDir,
				ClaudeDir:    devmemory.ClaudeProjectsDir(),
				CodexDir:     devmemory.CodexSessionsDir(),
				GeminiDir:    devmemory.GeminiTmpDir(),
				ClaudeCode:   cfg.DevMemoryClaudeCode,
				Codex:        cfg.DevMemoryCodex,
				Gemini:       cfg.DevMemoryGemini,
				Targets:      targets,
				BackfillDays: cfg.DevMemoryBackfillDays,
				TempDirs:     devMemoryTempDirs(),
				DryRun:       true,
			})
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(struct {
					Enabled bool `json:"enabled"`
					devmemory.Report
				}{cfg.DevMemoryEnabled, report})
			}
			printDevMemoryScan(stdout, cfg, report)
			return nil
		},
	}
	scan.Flags().BoolVar(&dryRun, "dry-run", false, "read and count only; write nothing (required)")
	scan.Flags().BoolVar(&asJSON, "json", false, "print the counts as JSON")

	status := &cobra.Command{
		Use:          "status",
		Short:        "Show whether development memory is on, its sources, target repositories and read positions",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadMemoryConfig(opts)
			if err != nil {
				return err
			}
			targets, err := devMemoryTargets(cmd, cfg)
			if err != nil {
				return err
			}
			cursors, err := devmemory.LoadCursors(cfg.WorkspaceDir)
			if err != nil {
				return err
			}
			fprintf(stdout, "Development memory: %s\n", onOff(cfg.DevMemoryEnabled))
			fprintf(stdout, "Sources:\n")
			fprintf(stdout, "  claude_code  %s  %s\n", onOff(cfg.DevMemoryClaudeCode), devmemory.ClaudeProjectsDir())
			fprintf(stdout, "  codex        %s  %s\n", onOff(cfg.DevMemoryCodex), devmemory.CodexSessionsDir())
			fprintf(stdout, "  gemini       %s  %s\n", onOff(cfg.DevMemoryGemini), devmemory.GeminiTmpDir())
			fprintf(stdout, "Backfill: %d days\n", cfg.DevMemoryBackfillDays)
			printDevMemoryTargets(stdout, targets)
			fprintf(stdout, "Read positions: %d files (%s)\n", len(cursors), devmemory.CursorsPath(cfg.WorkspaceDir))
			fprintf(stdout, "Daily calls: %d\n", cfg.DevMemoryDailyCalls)
			fprintf(stdout, "Confirm sessions: %d\n", cfg.DevMemoryConfirmSessions)
			counts, err := devmemory.MemoryCounts(cfg.WorkspaceDir)
			if err != nil {
				return err
			}
			fprintf(stdout, "Memories: %s\n", devmemory.FormatMemoryCounts(counts))
			last, ok, err := devmemory.LastRun(cfg.WorkspaceDir)
			if err != nil {
				return err
			}
			if ok {
				fprintf(stdout, "Last run: %s\n", devmemory.FormatRun(last))
			} else {
				fprintf(stdout, "Last run: none\n")
			}
			return nil
		},
	}

	var once bool
	run := &cobra.Command{
		Use:          "run --once",
		Short:        "Extract notes from new sessions now, with the nightly rules and the daily cap",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !once {
				return errors.New("use `tars memory dev run --once`: the nightly reflection run does this by itself")
			}
			cfg, err := loadMemoryConfig(opts)
			if err != nil {
				return err
			}
			if !cfg.DevMemoryEnabled {
				fprintf(stdout, "Development memory is off (dev_memory.enabled): nothing was read or sent.\n")
				return nil
			}
			rec, err := devMemoryRunOnce(cmd.Context(), cfg)
			if errors.Is(err, devmemory.ErrDisabled) {
				fprintf(stdout, "Development memory is off (dev_memory.enabled): nothing was read or sent.\n")
				return nil
			}
			if err != nil {
				return err
			}
			fprintf(stdout, "%s\n", devmemory.FormatRun(rec))
			fprintf(stdout, "Notes: %s\n", devmemory.DirPath(cfg.WorkspaceDir))
			return nil
		},
	}
	run.Flags().BoolVar(&once, "once", false, "run one extraction now (required)")

	dev.AddCommand(scan, status, run, newMemoryDevListCommand(stdout, opts), newMemoryDevForgetCommand(stdout, opts), newMemoryDevPinCommand(stdout, opts))
	return dev
}

// newMemoryDevListCommand is `tars memory dev list`: confirmed memories
// (with --all, candidates too), one line each — the memory's own line,
// never a quote or any session text.
func newMemoryDevListCommand(stdout io.Writer, opts *memoryOptions) *cobra.Command {
	var repo string
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:          "list [--repo <path>] [--all]",
		Short:        "List confirmed development memories (--all adds candidates)",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := loadMemoryConfig(opts)
			if err != nil {
				return err
			}
			key := ""
			if strings.TrimSpace(repo) != "" {
				abs, err := filepath.Abs(repo)
				if err != nil {
					return err
				}
				if resolved, err := filepath.EvalSymlinks(abs); err == nil {
					abs = resolved
				}
				key = devmemory.RepoKey(abs)
			}
			list, err := devmemory.ListMemories(cfg.WorkspaceDir, key, all)
			if err != nil {
				return err
			}
			if asJSON {
				type row struct {
					Key       string    `json:"key"`
					ID        string    `json:"id"`
					Kind      string    `json:"kind"`
					Text      string    `json:"text"`
					State     string    `json:"state"`
					Pinned    bool      `json:"pinned"`
					Stale     bool      `json:"stale"`
					Sessions  int       `json:"sessions"`
					LastSeen  time.Time `json:"last_seen"`
					Developer string    `json:"developer,omitempty"`
				}
				rows := make([]row, 0, len(list))
				for _, l := range list {
					m := l.Memory
					rows = append(rows, row{Key: l.Key, ID: m.ID, Kind: m.Kind, Text: m.Text, State: m.State, Pinned: m.Pinned, Stale: m.Stale,
						Sessions: devmemory.DistinctSessions(m.Sources), LastSeen: m.LastSeen, Developer: m.Developer})
				}
				return json.NewEncoder(stdout).Encode(rows)
			}
			if len(list) == 0 {
				if all {
					fprintf(stdout, "No development memories.\n")
				} else {
					fprintf(stdout, "No confirmed development memories (--all shows candidates).\n")
				}
				return nil
			}
			current := ""
			for _, l := range list {
				if l.Key != current {
					current = l.Key
					name := l.Key
					if name == devmemory.DeveloperKey {
						name = "developer (across repositories)"
					}
					fprintf(stdout, "%s\n", name)
				}
				m := l.Memory
				flags := m.State
				if m.Pinned {
					flags += ", pinned"
				}
				if m.Stale {
					flags += ", stale"
				}
				n := devmemory.DistinctSessions(m.Sources)
				if l.Key == devmemory.DeveloperKey {
					n = len(m.RepoKeys)
					fprintf(stdout, "  %s  %-10s  %s  (%s; %d repositories)\n", m.ID, m.Kind, m.Text, flags, n)
					continue
				}
				fprintf(stdout, "  %s  %-10s  %s  (%s; %d sessions)\n", m.ID, m.Kind, m.Text, flags, n)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "only this repository (its path)")
	cmd.Flags().BoolVar(&all, "all", false, "include candidates")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print as JSON")
	return cmd
}

// newMemoryDevForgetCommand is `tars memory dev forget <id>`.
func newMemoryDevForgetCommand(stdout io.Writer, opts *memoryOptions) *cobra.Command {
	return &cobra.Command{
		Use:          "forget <memory id>",
		Short:        "Forget a development memory for good: it and its notes are removed and never made again",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := loadMemoryConfig(opts)
			if err != nil {
				return err
			}
			res, err := devmemory.Forget(cfg.WorkspaceDir, strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			fprintf(stdout, "Forgot %s: %d memories and %d notes removed, %d fingerprints added to %s\n",
				args[0], res.Memories, res.Notes, res.Fingerprints, devmemory.ForgottenPath(cfg.WorkspaceDir))
			return nil
		},
	}
}

// newMemoryDevPinCommand is `tars memory dev pin <id>`.
func newMemoryDevPinCommand(stdout io.Writer, opts *memoryOptions) *cobra.Command {
	return &cobra.Command{
		Use:          "pin <memory id>",
		Short:        "Pin a development memory: it is confirmed at once and kept",
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := loadMemoryConfig(opts)
			if err != nil {
				return err
			}
			m, err := devmemory.Pin(cfg.WorkspaceDir, strings.TrimSpace(args[0]), time.Now())
			if err != nil {
				return err
			}
			fprintf(stdout, "Pinned %s (%s): confirmed\n", m.ID, m.Kind)
			return nil
		},
	}
}

func loadMemoryConfig(opts *memoryOptions) (config.Config, error) {
	configPath, err := resolveConfigPath(opts.configPath, "")
	if err != nil {
		return config.Config{}, err
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return config.Config{}, fmt.Errorf("load %s: %w", configPath, err)
	}
	return cfg, nil
}

// devMemoryTargets is the target list: every repository a focus pipeline
// ran in plus dev_memory.repos.
func devMemoryTargets(cmd *cobra.Command, cfg config.Config) ([]string, error) {
	folders, err := devmemory.PipelineFolders(cfg.WorkspaceDir)
	if err != nil {
		return nil, fmt.Errorf("read focus pipelines: %w", err)
	}
	return devmemory.TargetRepos(folders, cfg.DevMemoryRepos, devmemory.GitTopLevel(cmd.Context())), nil
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func printDevMemoryTargets(w io.Writer, targets []string) {
	fprintf(w, "Target repositories: %d\n", len(targets))
	for _, t := range targets {
		fprintf(w, "  %s\n", t)
	}
}

// printDevMemoryScan prints counts only — never a message.
func printDevMemoryScan(w io.Writer, cfg config.Config, r devmemory.Report) {
	fprintf(w, "Development memory: %s — dry run: nothing written, nothing sent to a model\n", onOff(cfg.DevMemoryEnabled))
	printDevMemoryTargets(w, r.Targets)
	for _, src := range r.Sources {
		if !src.Enabled {
			fprintf(w, "%s: off\n", src.Tool)
			continue
		}
		fprintf(w, "%s: %d files, %d sessions, %d characters would be sent\n", src.Tool, src.Files, src.Sessions, src.Chars)
		skipped := make([]string, 0, len(devmemory.Reasons))
		for _, reason := range devmemory.Reasons {
			skipped = append(skipped, fmt.Sprintf("%s %d", reason, src.Skipped[reason]))
		}
		fprintf(w, "  skipped: %s\n", strings.Join(skipped, ", "))
	}
	if len(r.Repos) > 0 {
		fprintf(w, "By repository:\n")
		for _, repo := range r.Repos {
			fprintf(w, "  %s  %s  %d sessions, %d characters\n", repo.Repo, repo.Tool, repo.Sessions, repo.Chars)
		}
	}
	if len(r.Unreadable) > 0 {
		fprintf(w, "Unreadable files:\n")
		for _, f := range r.Unreadable {
			fprintf(w, "  %s  %s\n", f.Code, f.Path)
		}
	}
}
