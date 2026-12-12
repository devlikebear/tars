package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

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
			"really in the session are kept. No log text is copied into the workspace.",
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
				ClaudeCode:   cfg.DevMemoryClaudeCode,
				Codex:        cfg.DevMemoryCodex,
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
			fprintf(stdout, "Backfill: %d days\n", cfg.DevMemoryBackfillDays)
			printDevMemoryTargets(stdout, targets)
			fprintf(stdout, "Read positions: %d files (%s)\n", len(cursors), devmemory.CursorsPath(cfg.WorkspaceDir))
			fprintf(stdout, "Daily calls: %d\n", cfg.DevMemoryDailyCalls)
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

	dev.AddCommand(scan, status, run)
	return dev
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
