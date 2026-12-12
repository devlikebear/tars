package tarsserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/devlikebear/tars/pkg/llm"
)

// devMemoryTempDirs are the temporary folders whose sessions are TARS's
// own; tests swap it, since their fixtures live under the system temp
// folder (on Linux, /tmp, which the default list always holds).
var devMemoryTempDirs = devmemory.DefaultTempDirs

// devMemoryCandidates are the tiers a development memory session may go
// to, in order: the dev_memory role's tier (light unless mapped), then the
// chat tier (chat_main, else llm_default_tier). A tier that does not
// resolve is left out.
func devMemoryCandidates(cfg config.Config) []devmemory.Candidate {
	var out []devmemory.Candidate
	roleTier := strings.TrimSpace(cfg.LLMRoleDefaults[string(llm.RoleDevMemory)])
	if roleTier == "" {
		roleTier = "light"
	}
	if r, err := config.ResolveLLMTier(&cfg, roleTier); err == nil {
		out = append(out, devmemory.Candidate{Source: devmemory.CandidateRole, Tier: roleTier, Kind: r.Kind, BaseURL: r.BaseURL})
	}
	if r, ok := resolveChatTier(cfg); ok {
		out = append(out, devmemory.Candidate{Source: devmemory.CandidateChat, Tier: r.Tier, Kind: r.Kind, BaseURL: r.BaseURL})
	}
	return out
}

// devMemoryModels picks each source's model by the same-vendor rule
// (devmemory.PickModel) and fetches its client from router. A source with
// no match, or whose client cannot be had, is absent: Run skips it with
// no_matching_model and sends nothing.
func devMemoryModels(cfg config.Config, router llm.Router) map[devmemory.Tool]devmemory.Model {
	out := map[devmemory.Tool]devmemory.Model{}
	if router == nil {
		return out
	}
	candidates := devMemoryCandidates(cfg)
	for _, tool := range []devmemory.Tool{devmemory.ToolClaudeCode, devmemory.ToolCodex, devmemory.ToolGemini} {
		picked, reason := devmemory.PickModel(tool, candidates)
		if reason != "" {
			continue
		}
		var client llm.Client
		var err error
		if picked.Source == devmemory.CandidateRole {
			client, _, err = router.ClientFor(llm.RoleDevMemory)
		} else {
			var tier llm.Tier
			if tier, err = llm.ParseTier(picked.Tier); err == nil {
				client, _, err = router.ClientForTier(tier)
			}
		}
		if err != nil || client == nil {
			continue
		}
		out[tool] = devmemory.Model{Client: client, Candidate: picked}
	}
	return out
}

// devMemoryRunOptions is one run's options from config: the sources, the
// target repositories (every folder a focus pipeline ran in plus
// dev_memory.repos), the backfill window, the daily cap and the models.
func devMemoryRunOptions(ctx context.Context, cfg config.Config, router llm.Router, trigger string) (devmemory.RunOptions, error) {
	folders, err := devmemory.PipelineFolders(cfg.WorkspaceDir)
	if err != nil {
		return devmemory.RunOptions{}, fmt.Errorf("read focus pipelines: %w", err)
	}
	return devmemory.RunOptions{
		Enabled: cfg.DevMemoryEnabled,
		Scan: devmemory.Options{
			Workspace:    cfg.WorkspaceDir,
			ClaudeDir:    devmemory.ClaudeProjectsDir(),
			CodexDir:     devmemory.CodexSessionsDir(),
			GeminiDir:    devmemory.GeminiTmpDir(),
			ClaudeCode:   cfg.DevMemoryClaudeCode,
			Codex:        cfg.DevMemoryCodex,
			Gemini:       cfg.DevMemoryGemini,
			Targets:      devmemory.TargetRepos(folders, cfg.DevMemoryRepos, devmemory.GitTopLevel(ctx)),
			BackfillDays: cfg.DevMemoryBackfillDays,
			TempDirs:     devMemoryTempDirs(),
		},
		Models:          devMemoryModels(cfg, router),
		DailyCalls:      cfg.DevMemoryDailyCalls,
		ConfirmSessions: cfg.DevMemoryConfirmSessions,
		Trigger:         trigger,
	}, nil
}

// devMemoryNightly is the reflection job's runner. Inside the sleep window
// (a deadline) it waits out backoffs until the window closes and records
// the run as nightly. Run by hand outside the window (POST
// /v1/reflection/run: no deadline) it stops at the first backoff instead
// of holding the request for hours, and records the run as reflection.
func devMemoryNightly(cfg config.Config, router llm.Router) func(context.Context, time.Time) (devmemory.RunRecord, error) {
	return func(ctx context.Context, deadline time.Time) (devmemory.RunRecord, error) {
		trigger := "nightly"
		if deadline.IsZero() {
			trigger = "reflection"
		}
		opts, err := devMemoryRunOptions(ctx, cfg, router, trigger)
		if err != nil {
			return devmemory.RunRecord{}, err
		}
		opts.WaitOnBackoff = !deadline.IsZero()
		opts.Deadline = deadline
		return devmemory.Run(ctx, opts)
	}
}

// RunDevMemoryOnce runs development memory's extraction now, outside the
// nightly window (tars memory dev run --once): the same rules and daily
// cap, but it stops at the first backoff instead of waiting. Calls are
// recorded in the usage tracker. Off, it reads and calls nothing
// (devmemory.ErrDisabled).
func RunDevMemoryOnce(ctx context.Context, cfg config.Config) (devmemory.RunRecord, error) {
	if !cfg.DevMemoryEnabled {
		return devmemory.RunRecord{}, devmemory.ErrDisabled
	}
	tracker, err := usage.NewTracker(cfg.WorkspaceDir, usage.TrackerOptions{
		InitialLimits: usage.Limits{
			DailyUSD:    cfg.UsageLimitDailyUSD,
			WeeklyUSD:   cfg.UsageLimitWeeklyUSD,
			MonthlyUSD:  cfg.UsageLimitMonthlyUSD,
			DailyTokens: cfg.UsageDailyTokenBudget,
			Mode:        cfg.UsageLimitMode,
		},
	})
	if err != nil {
		return devmemory.RunRecord{}, fmt.Errorf("usage tracker: %w", err)
	}
	router, err := buildLLMRouter(cfg, tracker)
	if err != nil {
		return devmemory.RunRecord{}, err
	}
	return runDevMemoryWith(ctx, cfg, router)
}

func runDevMemoryWith(ctx context.Context, cfg config.Config, router llm.Router) (devmemory.RunRecord, error) {
	opts, err := devMemoryRunOptions(ctx, cfg, router, "manual")
	if err != nil {
		return devmemory.RunRecord{}, err
	}
	return devmemory.Run(ctx, opts)
}
