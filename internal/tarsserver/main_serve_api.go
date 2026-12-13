package tarsserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/apihandlers"
	"github.com/devlikebear/tars/internal/aside"
	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/cli"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/cron"
	"github.com/devlikebear/tars/internal/embodiment"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/initiative"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/localembed"
	"github.com/devlikebear/tars/internal/machinelock"
	"github.com/devlikebear/tars/internal/mcp"
	"github.com/devlikebear/tars/internal/notification"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/previewrelay"
	"github.com/devlikebear/tars/internal/pulse"
	"github.com/devlikebear/tars/internal/reflection"
	"github.com/devlikebear/tars/internal/remoteaccess"
	"github.com/devlikebear/tars/internal/sessionoverride"
	"github.com/devlikebear/tars/internal/sessionworktree"
	"github.com/devlikebear/tars/internal/skillhub"
	"github.com/devlikebear/tars/internal/skillhub/sources/anthropic"
	"github.com/devlikebear/tars/internal/skillhub/sources/hermes"
	"github.com/devlikebear/tars/internal/skillhub/sources/openclaw"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/devlikebear/tars/internal/workscheduler"
	"github.com/devlikebear/tars/internal/workstore"
	"github.com/rs/zerolog"
)

type serveAPIRuntime struct {
	// localEmbed is the embedding sidecar for memory_embed_provider: local;
	// nil otherwise.
	localEmbed              *localembed.Manager
	cfg                     config.Config
	configPath              string
	mainSessionID           string
	server                  *http.Server
	extensionsManager       *extensions.Manager
	agentRuntime            *agentruntime.Runtime
	agentRuntimeAgentsWatch *agentRuntimeAgentsWatcher
	cronManager             *workspaceCronManager
	// memoryCache is the chat turns' recall cache.
	memoryCache         *memoryCache
	watchdogManager     *workspaceWatchdogManager
	embodimentSubsystem *embodiment.Subsystem
	pulseRuntime        *pulse.Runtime
	reflectionRuntime   *reflection.Runtime
	initiativeRuntime   *initiative.Runtime
	// initiativeReminders queues cron reminders for initiative.remind
	// (tars#1001); when remind is not active, start-up hands any left from
	// an earlier run back to cron's own delivery.
	initiativeReminders    *initiativeReminderQueue
	initiativeRemindActive bool
	// initiativeResults queues background results for
	// initiative.share_result (tars#1002); when it is not active, start-up
	// gives any left from an earlier run back (their notes are written).
	initiativeResults           *initiativeResultQueue
	initiativeShareResultActive bool
	workLedger                  *workstore.Store
	// workLedgerMaintenance waits for the ledger's background pass to stop;
	// nil until startBackgrounds runs.
	workLedgerMaintenance func()
	// sessionRetention archives and deletes old sessions in the background
	// (session_retention.go); sessionRetentionWait waits for it to stop.
	sessionRetention     *sessionRetention
	sessionRetentionWait func()
	// focusAlerts sends a paired phone a Telegram message when a focus
	// pipeline starts waiting (focus_mobile_alert.go).
	focusAlerts *focusMobileAlerts
	// keepAwake keeps the desk awake on AC power while a phone is paired,
	// when the owner turned it on (desk_keep_awake.go).
	keepAwake *deskKeepAwake
	// focusEvents tells GET /v1/focus/events clients which pipeline changed
	// (focus_events.go).
	focusEvents *focusEventHub
	// templateEvidence writes each ended focus pipeline's evidence about
	// its template (focus_template_evidence.go).
	templateEvidence *templateEvidenceRecorder
	// templateProposals proposes template edits from that evidence (phase 3b).
	templateProposals     *templateProposer
	workScheduler         *workscheduler.Scheduler
	telegramPoller        *telegramUpdatePoller
	remoteAccessRunner    remoteaccess.Runner
	remoteAccessTargetURL string
	focusDriver           *focusDriver
	caseBridge            *caseBridge
}

type apiRouteHandlers struct {
	pulse             http.Handler
	caseBridge        http.Handler
	initiative        http.Handler
	consolePresence   http.Handler
	reflection        http.Handler
	chat              http.Handler
	sessions          http.Handler
	checkpoints       http.Handler
	worktrees         http.Handler
	sessionFolders    http.Handler
	focus             http.Handler
	focusTemplateEdit http.Handler
	bots              http.Handler
	focusRelease      http.Handler
	focusReads        http.Handler
	focusReadiness    http.Handler
	focusMemory       http.Handler
	easyReadiness     http.Handler
	focusEvents       http.Handler
	remoteChat        http.Handler
	permissionMode    http.Handler
	work              http.Handler
	memory            http.Handler
	console           http.Handler
	usage             http.Handler
	logs              http.Handler
	ops               http.Handler
	status            http.Handler
	auth              http.Handler
	devices           http.Handler
	remoteAccess      http.Handler
	healthz           http.Handler
	setup             http.Handler
	providersModels   http.Handler
	compact           http.Handler
	cron              http.Handler
	mcp               http.Handler
	extensions        http.Handler
	agentRuns         http.Handler
	agentSubagents    http.Handler
	agentRuntime      http.Handler
	channels          http.Handler
	embodiment        http.Handler
	events            http.Handler
	config            http.Handler
	localEmbed        http.Handler
	skillhub          http.Handler
	skillCreator      http.Handler
	skillExtraction   http.Handler
	mcpCreator        http.Handler
	git               http.Handler
	filesystem        http.Handler
	workspaceFiles    http.Handler
	terminal          http.Handler
	codexUsage        http.Handler
}

func runServeAPICommand(
	parentCtx context.Context,
	opts *options,
	deps runtimeDeps,
	nowFn func() time.Time,
	stdout io.Writer,
	stderr io.Writer,
	logger zerolog.Logger,
) error {
	apiRuntime, err := buildAPIMux(opts, deps, nowFn, logger, stderr)
	if err != nil {
		return &cli.ExitError{Code: 1, Err: err}
	}

	ctx, stop := signal.NotifyContext(parentCtx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := startBackgrounds(ctx, apiRuntime, logger); err != nil {
		logger.Error().Err(err).Msg("failed to start background runtimes")
		return &cli.ExitError{Code: 1, Err: err}
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownRuntime(shutdownCtx, apiRuntime)
	}()

	mode := "ready"
	if !deps.LLMReady {
		mode = "setup-only"
	}
	logger.Info().Str("addr", opts.APIAddr).Str("mode", mode).Msg("tars api server started")
	if !deps.LLMReady {
		if _, err := fmt.Fprintf(stdout, "tars api serving on %s (setup-only mode)\n", opts.APIAddr); err != nil {
			return &cli.ExitError{Code: 1, Err: err}
		}
		if _, err := fmt.Fprintf(stdout, "    open http://%s/console to complete setup\n", opts.APIAddr); err != nil {
			return &cli.ExitError{Code: 1, Err: err}
		}
		if apiRuntime.configPath != "" {
			if _, err := fmt.Fprintf(stdout, "    config will be saved to %s\n", apiRuntime.configPath); err != nil {
				return &cli.ExitError{Code: 1, Err: err}
			}
		}
	} else {
		if _, err := fmt.Fprintf(stdout, "tars api serving on %s\n", opts.APIAddr); err != nil {
			return &cli.ExitError{Code: 1, Err: err}
		}
	}
	awaitPredecessorExit(opts.APIAddr, logger)
	startPreviewRelay(apiRuntime, logger)
	if err := apiRuntime.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error().Err(err).Msg("failed to serve api")
		return &cli.ExitError{Code: 1, Err: err}
	}
	return nil
}

func buildAPIMux(
	opts *options,
	deps runtimeDeps,
	nowFn func() time.Time,
	logger zerolog.Logger,
	stderr io.Writer,
) (*serveAPIRuntime, error) {
	if !deps.LLMReady {
		return buildSetupOnlyAPIMux(opts, deps, nowFn, logger, stderr)
	}
	cfg := deps.cfg
	sessionStore := deps.sessionStore
	sessionStoreResolver := deps.sessionStoreResolver
	mainSessionID, err := resolveMainSessionID(sessionStore, cfg.SessionDefaultID)
	if err != nil {
		return nil, err
	}

	cronStore := cron.NewStoreWithOptions(cfg.WorkspaceDir, cron.StoreOptions{
		RunHistoryLimit: cfg.CronRunHistoryLimit,
	})
	opsManager := ops.NewManager(cfg.WorkspaceDir, ops.Options{})
	cronStore.SetSessionCheck(cronSessionCheck(sessionStore))
	cronStoreResolver := newWorkspaceCronStoreResolver(cfg.WorkspaceDir, cfg.CronRunHistoryLimit, cronStore)
	activity := &runtimeActivity{}
	broker := newEventBroker()
	notificationStore, err := notification.NewStore(
		filepath.Join(strings.TrimSpace(cfg.AgentRuntimePersistenceDir), "notifications.json"),
		notification.HistoryMax,
	)
	if err != nil {
		return nil, err
	}
	providerModelsCache, err := newProviderModelsCache(providerModelsCachePath(cfg), providerModelsCacheTTL, nowFn)
	if err != nil {
		return nil, err
	}
	providerModelsService := newProviderModelsService(cfg, providerModelsCache, llm.NewModelFetcher(), nowFn)
	dispatcher := notification.NewDispatcher(
		broker,
		notification.NewCommandNotifier(cfg.NotifyCommand, logger),
		cfg.NotifyWhenNoClients,
		logger,
	)
	dispatcher.SetStore(notificationStore)
	// Tool approvals queued by unattended turns belong to turns that did
	// not survive the restart; close them so the queue shows only live ones.
	if expired, err := opsManager.ExpirePendingToolPermissions(); err != nil {
		logger.Warn().Err(err).Msg("expire stale tool approvals failed")
	} else if expired > 0 {
		logger.Info().Int("count", expired).Msg("expired tool approvals left by a previous run")
	}
	unattended := newUnattendedPermissions(opsManager, sessionStore, newChatAlwaysRuleStore(cfg.WorkspaceDir), dispatcher.Emit)
	focusEvents := newFocusEventHub(sessionStore, unattended)
	// deps.LLMReady is true here — the setup-only branch returned earlier.
	_, chatResolution, err := deps.llmRouter.ClientFor(llm.RoleChatMain)
	if err != nil {
		return nil, err
	}
	logger.Debug().
		Str("tier", string(chatResolution.Tier)).
		Str("provider", chatResolution.Provider).
		Str("model", chatResolution.Model).
		Str("source", chatResolution.Source).
		Msg("llm router resolved chat_main tier")
	attachUsageWarningNotifier(deps.llmRouter, func(ctx context.Context, message string) {
		dispatcher.Emit(ctx, newNotificationEvent("usage", "warn", "Usage limit warning", message))
	})
	attachCodexThresholdWatcher(deps.llmRouter, dispatcher)
	telegramPairings, err := newTelegramPairingStore(telegramPairingStorePath(cfg), nowFn)
	if err != nil {
		return nil, err
	}
	telegramDeliveryCounter := newTelegramDeliveryCounter(100)
	telegramSender := newTelegramCountingSender(
		newTelegramSender(cfg.TelegramBotToken),
		telegramDeliveryCounter,
	)
	// The telegram_send tool closure intentionally captures this pointer.
	// It is assigned after agent runtime construction and used at runtime
	// to append outbound Telegram records to agent runtime channel history.
	var agentRuntimeForTelegram *agentruntime.Runtime
	telegramSendTool := newTelegramSendTool(telegramSendToolDeps{
		Sender:       telegramSender,
		AgentRuntime: &agentRuntimeForTelegram,
		ResolveDefaultChatID: func() (string, error) {
			if telegramPairings == nil {
				return "", nil
			}
			return telegramPairings.resolveDefaultChatID()
		},
		Logger: logger,
	}, cfg.ChannelsTelegramEnabled)
	apiRunPromptWithTools := deps.runPromptWithTools
	if cfg.ChannelsTelegramEnabled {
		if runnerWithTelegram := newAgentPromptRunnerWithToolsAndMemory(
			cfg,
			cfg.WorkspaceDir,
			nil,
			deps.llmRouter,
			deps.usageTracker,
			cfg.AgentMaxIterations,
			logger,
			semanticMemoryConfigFromConfig(cfg),
			telegramSendTool,
		); runnerWithTelegram != nil {
			apiRunPromptWithTools = runnerWithTelegram
		}
	}
	apiRunPrompt := deps.runPrompt
	if apiRunPromptWithTools != nil {
		apiRunPrompt = func(ctx context.Context, runLabel string, prompt string) (string, error) {
			return apiRunPromptWithTools(ctx, runLabel, prompt, nil, "", nil)
		}
	}
	watchdogState := newWatchdogWorkspaceState()
	watchdogRunner := newWorkspaceWatchdogRunnerWithNotify(
		cfg.WorkspaceDir,
		cronStoreResolver,
		nowFn,
		watchdogState,
		dispatcher.Emit,
	)
	var cronRunner func(ctx context.Context, job cron.Job) (string, error)

	mux := http.NewServeMux()

	processManager := tool.NewProcessManager()
	mcpClient := mcp.NewClient(cfg.MCPServers)
	mcpClient.SetCommandAllowlist(cfg.MCPCommandAllowlist)
	extensionsManager, err := buildExtensionsManager(cfg, mcpClient, nil)
	if err != nil {
		return nil, err
	}
	var workLedger *workstore.Store
	agentRuntime := agentruntime.NewRuntime(agentruntime.RuntimeOptions{
		Enabled:                                   cfg.AgentRuntimeEnabled,
		WorkspaceDir:                              cfg.WorkspaceDir,
		SessionStore:                              sessionStore,
		SessionStoreForWorkspace:                  sessionStoreResolver,
		CheckSession:                              checkSessionTurn,
		RunPrompt:                                 apiRunPrompt,
		RunPromptCheckpointSupport:                agentruntime.ExecutorCheckpointSupport{Capability: agentruntime.CheckpointCapabilityResumableStep},
		Executors:                                 nil,
		DefaultAgent:                              strings.TrimSpace(cfg.AgentRuntimeDefaultAgent),
		AgentRuntimeAgentsWatchEnabled:            false,
		ChannelsLocalEnabled:                      cfg.ChannelsLocalEnabled,
		ChannelsWebhookEnabled:                    cfg.ChannelsWebhookEnabled,
		ChannelsTelegramEnabled:                   cfg.ChannelsTelegramEnabled,
		AgentRuntimePersistenceEnabled:            cfg.AgentRuntimePersistenceEnabled,
		AgentRuntimeRunsPersistenceEnabled:        cfg.AgentRuntimeRunsPersistenceEnabled,
		AgentRuntimeChannelsPersistenceEnabled:    cfg.AgentRuntimeChannelsPersistenceEnabled,
		AgentRuntimeRunsMaxRecords:                cfg.AgentRuntimeRunsMaxRecords,
		AgentRuntimeChannelsMaxMessagesPerChannel: cfg.AgentRuntimeChannelsMaxMessagesPerChannel,
		AgentRuntimeSubagentsMaxThreads:           cfg.AgentRuntimeSubagentsMaxThreads,
		AgentRuntimeSubagentsMaxDepth:             cfg.AgentRuntimeSubagentsMaxDepth,
		AgentRuntimeConsensusEnabled:              cfg.AgentRuntimeConsensusEnabled,
		AgentRuntimeConsensusMaxFanout:            cfg.AgentRuntimeConsensusMaxFanout,
		AgentRuntimeConsensusBudgetTokens:         cfg.AgentRuntimeConsensusBudgetTokens,
		AgentRuntimeConsensusBudgetUSD:            cfg.AgentRuntimeConsensusBudgetUSD,
		AgentRuntimeConsensusTimeoutSeconds:       cfg.AgentRuntimeConsensusTimeoutSeconds,
		AgentRuntimeConsensusAllowedAliases:       append([]string(nil), cfg.AgentRuntimeConsensusAllowedAliases...),
		AgentRuntimeConsensusConcurrentRuns:       cfg.AgentRuntimeConsensusConcurrentRuns,
		AgentRuntimePersistenceDir:                cfg.AgentRuntimePersistenceDir,
		AgentRuntimeRestoreOnStartup:              cfg.AgentRuntimeRestoreOnStartup,
		AgentRuntimeReportSummaryEnabled:          cfg.AgentRuntimeReportSummaryEnabled,
		AgentRuntimeArchiveEnabled:                cfg.AgentRuntimeArchiveEnabled,
		AgentRuntimeArchiveDir:                    cfg.AgentRuntimeArchiveDir,
		AgentRuntimeArchiveRetentionDays:          cfg.AgentRuntimeArchiveRetentionDays,
		AgentRuntimeArchiveMaxFileBytes:           cfg.AgentRuntimeArchiveMaxFileBytes,
		ResolveProviderOverride: func(tier string, override *agentruntime.ProviderOverride) (agentruntime.ResolvedProviderOverride, error) {
			if override == nil {
				return agentruntime.ResolvedProviderOverride{}, nil
			}
			resolved, err := resolveProviderOverrideClient(cfg, cfg.WorkspaceDir, deps.usageTracker, tier, override)
			if err != nil {
				return agentruntime.ResolvedProviderOverride{}, err
			}
			return agentruntime.ResolvedProviderOverride{Alias: strings.TrimSpace(override.Alias), Kind: resolved.provider, Model: resolved.model, Tier: resolved.tier}, nil
		},
		EstimateTokensCost: func(provider, model string, inputTokens, outputTokens int) (float64, bool) {
			if deps.usageTracker == nil {
				return 0, false
			}
			return deps.usageTracker.EstimateCost(provider, model, llm.Usage{InputTokens: inputTokens, OutputTokens: outputTokens})
		},
		UsageTracker: deps.usageTracker,
		OnRunsSnapshot: func(runs []agentruntime.Run) {
			if err := syncAgentRuntimeRunsToWorkLedger(
				context.Background(),
				workLedger,
				defaultWorkspaceID,
				filepath.Join(strings.TrimSpace(cfg.AgentRuntimePersistenceDir), "runs.json"),
				runs,
				"agent-runtime",
			); err != nil {
				logger.Error().Err(err).Msg("synchronize agent runtime snapshot to work ledger failed")
			}
		},
		Now: nowFn,
	})
	agentRuntimeForTelegram = agentRuntime
	workLedger, _, err = bootstrapWorkLedgerIfEnabled(context.Background(), cfg.WorkLedger.Enabled, workLedgerBootstrapOptions{
		WorkspaceDir:               cfg.WorkspaceDir,
		AgentRuntimePersistenceDir: cfg.AgentRuntimePersistenceDir,
		Logger:                     logger,
	})
	if err != nil {
		return nil, err
	}
	agentRuntime.SetEffectReceiptStore(workLedger)

	reflectionSetup := buildReflectionRuntime(reflectionSetupInputs{
		Config:       cfg,
		WorkspaceDir: cfg.WorkspaceDir,
		Router:       deps.llmRouter,
		SessionStore: sessionStore,
		Logger:       logger,
	})
	embodimentSubsystem := embodiment.NewWithOptions(cfg.Embodiment, logger, embodiment.Options{
		Runtime:          agentRuntime,
		DefaultSessionID: mainSessionID,
		DefaultAgent:     strings.TrimSpace(cfg.AgentRuntimeDefaultAgent),
		Now:              nowFn,
		ActionDispatcher: embodiment.NewMCPTransport(mcpClient, logger),
	})
	// CASE's Bridge reads the stores below for each question; pulse's
	// snapshot is added once its runtime exists, further down. Made before
	// initiative, whose arrival brief reads the same snapshot.
	caseBridge := newCaseBridge(cfg.WorkspaceDir, caseBridgeSources{
		cronJobs: cronStore.List,
		usage:    caseBridgeUsage(deps.usageTracker),
	}, logger)
	presenceStore := initiative.OpenPresenceStore(filepath.Join(cfg.WorkspaceDir, "_shared", "initiative", "presence.json"))
	// The cron runner binds its fallback, once cron's reminder sender exists.
	reminderQueue := newInitiativeReminderQueue(filepath.Join(cfg.WorkspaceDir, "_shared", "initiative", "reminders.json"), nil, logger)
	resultQueue := newInitiativeResultQueue(filepath.Join(cfg.WorkspaceDir, "_shared", "initiative", "results.json"), func(_ context.Context, r queuedResult) error {
		return appendCronSessionMessage(sessionStore, r.NoteSessionID, r.Note, time.Now().UTC())
	}, logger)
	memoryBackend := buildMemoryBackend(cfg.WorkspaceDir, semanticMemoryConfigFromConfig(cfg))
	initiativeSetup := buildInitiativeRuntime(initiativeSetupInputs{
		Reminders:        reminderQueue,
		Results:          resultQueue,
		MemoryBackend:    memoryBackend,
		BriefSource:      caseBridge.briefSnapshot,
		CronJobs:         cronStore.List,
		Config:           cfg,
		WorkspaceDir:     cfg.WorkspaceDir,
		SessionStore:     sessionStore,
		Presence:         presenceStore,
		Activity:         activity,
		TelegramPairings: telegramPairings,
		TelegramSender:   telegramSender,
		Embodiment:       embodimentSubsystem,
		Router:           deps.llmRouter,
		MainSessionID:    mainSessionID,
		Notify:           dispatcher.Emit,
		Logger:           logger,
		Now:              nowFn,
	})
	if initiativeSetup.ShareResultActive {
		agentRuntime.SetResultRouter(initiativeAgentResultRouter(resultQueue, mainSessionID, nowFn))
	}

	var pulseSetup pulseSetup

	refreshAgentRuntimeExecutors := func(reason string) int {
		executors := buildAgentRuntimeExecutors(cfg, withSubagentPermissions(apiRunPromptWithTools, unattended), logger)
		agentRuntime.SetExecutors(executors, strings.TrimSpace(cfg.AgentRuntimeDefaultAgent))
		agents := len(agentRuntime.Agents())
		logger.Debug().Str("reason", reason).Int("agentruntime_agents", agents).Msg("agent runtime executors refreshed")
		return agents
	}
	_ = refreshAgentRuntimeExecutors("startup")
	workScheduler, err := buildWorkSchedulerIfEnabled(cfg, workLedger, agentRuntime, logger, deps.usageTracker)
	if err != nil {
		if workLedger != nil {
			_ = workLedger.Close()
		}
		return nil, err
	}

	chatTooling := buildChatToolingOptions(
		processManager,
		extensionsManager,
		agentRuntime,
		chatCompactionOptions{
			TriggerTokens:      cfg.CompactionTriggerTokens,
			KeepRecentTokens:   cfg.CompactionKeepRecentTokens,
			KeepRecentFraction: cfg.CompactionKeepRecentFraction,
			LLMMode:            cfg.CompactionLLMMode,
			LLMTimeoutSeconds:  cfg.CompactionLLMTimeoutSeconds,
		},
		cfg.ToolsDefaultSet,
		cfg.ToolsAllowHighRiskUser,
		semanticMemoryConfigFromConfig(cfg),
		cfg.APIMaxInflightChat,
		deps.usageTracker,
		cfg.PlanClarifyMode,
		sessionStyleDefaultsFromConfig(cfg),
	)
	chatTooling.InitiativeSpeak = initiativeSetup.Speaker
	chatTooling.OpsManager = opsManager
	chatTooling.Unattended = unattended
	chatTooling.FocusEvents = focusEvents
	chatTooling.ExecMaxTimeoutMS = cfg.ToolsExecMaxTimeoutMS
	chatTooling.ExecMaxBackgroundTimeoutMS = cfg.ToolsProcessMaxTimeoutMS
	chatTooling.ExecSandbox = execSandboxFromConfig(cfg)
	chatTooling.ClaudeCodeCLIPermissionMode = strings.TrimSpace(cfg.ClaudeCodeCLIPermissionMode)
	chatTooling.ToolBridge = toolBridgeFor(cfg)
	chatTooling.WorkScheduler = workScheduler
	chatTooling.WorkLedger = workLedger
	overrideService := sessionoverride.NewService(sessionStore)
	sessionWorktrees := &chatWorktrees{
		manager:   sessionworktree.New(filepath.Join(cfg.WorkspaceDir, "_shared", "session-worktrees")),
		store:     sessionStore,
		leases:    newRepoLeases(),
		overrides: overrideService,
		audit: func(entry ops.AutomationAuditEntry) {
			_, _ = opsManager.RecordAutomationAudit(entry)
		},
	}
	sessionWorktrees.watchIncludes()
	if swept := sessionWorktrees.sweep(context.Background()); swept > 0 {
		logger.Info().Int("count", swept).Msg("kept worktrees of deleted sessions on their branches")
	}
	chatTooling.Worktrees = sessionWorktrees
	focusDriver := newFocusDriver(logger)
	focusDriver.phonePreview = newEasyPhonePreview(cfg.WorkspaceDir, relayDetect(
		remoteaccess.ExecRunner{}, effectiveRemoteAccessPort(cfg.RemoteAccessTailscaleServeHTTPSPort), remoteaccess.DefaultTargetURL))
	// The same engine behind the computer_use chat tool, independent of
	// tools.computer_use.enabled (that flag only gates the chat tool's
	// registration): it never fails to construct, answering "unavailable"
	// itself when no backend or driver is configured.
	computerUseE2E := newFocusE2ERunner(newComputerUseEngine(cfg, deps.llmRouter, deps.usageTracker))
	focusDriver.e2e = withBrowserE2E(aside.Client{Path: cfg.ToolsAsidePath}.Verify, computerUseE2E)
	focusDriver.delegatedE2E = withDelegatedE2E([]delegatedChecker{
		{name: checkerAside, check: asideDelegatedCheck(aside.Client{Path: cfg.ToolsAsidePath})},
		{name: checkerClaudeChrome, check: claudeChromeDelegatedCheck(runClaudeChromeTurn)},
	}, computerUseE2E)
	focusDriver.e2eCheckers = func() string { return focusAvailableChecker(cfg.ToolsAsidePath) }
	focusDriver.secondOpinionTiers = newFocusSecondOpinionTiers(cfg)
	focusDriver.tierKind = newFocusTierKind(cfg)
	focusDriver.execCosts = focusExecCosts(deps.usageTracker)
	focusDriver.harnessLLM = newFocusHarnessLLM(deps.llmRouter)
	focusDriver.harnessCost = focusHarnessCost(deps.usageTracker)
	templateProposals := newTemplateProposer(cfg.WorkspaceDir, focusDriver.harnessLLM, logger)
	templateProposals.sendText = focusHarnessSendsText(cfg)
	templateProposals.notify = dispatcher.Emit
	templateProposals.audit = auditTo(opsManager)
	templateEvidence := newTemplateEvidenceRecorder(sessionStore, logger)
	templateEvidence.onRecord = templateProposals.kick
	focusDriver.irreversibleExtra = cfg.FocusCriticalExtraCommands
	focusDriver.engines = newFocusEngineSetup(cfg)
	focusDriver.engineReg = deps.llmEngines
	focusDriver.engineDefaults = newFocusEngineDefaults(cfg)
	focusDriver.limitCfg = focusLimitHandoff{Enabled: cfg.FocusLimitHandoff, Order: cfg.FocusLimitHandoffOrder}
	chatTooling.Engines = deps.llmEngines
	focusDriver.maxRunning = cfg.FocusMaxRunning
	focusDriver.maxVerifying = cfg.FocusMaxVerifying
	focusDriver.verifyLockDir = machinelock.DefaultDir()
	// The console e2e suite's own server runs inside its run's lock.
	focusDriver.verifyLockHolder = machinelock.InheritedHolder()
	focusDriver.mainEnabled = cfg.FocusMainEnabled
	focusDriver.hookBin = focusHookBin
	chatTooling.Focus = focusDriver
	chatTooling.Case = caseBridge
	chatTooling.DevMemory = newDevMemoryTurns(cfg.WorkspaceDir, cfg.DevMemoryEnabled, logger)
	// Development memory as template evidence (decision M9); both read the
	// switch at each use, so nothing changes while it is off.
	templateProposals.memoryEvidence = devMemoryEvidence(chatTooling.DevMemory, cfg)
	templateEvidence.repoOf = devMemoryEvidenceRepo(chatTooling.DevMemory, sessionStore)
	// Development memory's internal source: what a person wrote to a task,
	// read when it ends (each reads the switch at use).
	chatTooling.DevMemory.confirmSessions = cfg.DevMemoryConfirmSessions
	templateEvidence.onPipeline = chatTooling.DevMemory.pipelineRecorder(sessionStore)
	templateEvidence.onGone = chatTooling.DevMemory.pipelineGone
	templateEvidence.onSweep = chatTooling.DevMemory.sweepGone
	chatTooling.OverrideService = overrideService
	checkpointStore := openCheckpointStore(cfg.WorkspaceDir, logger)
	chatTooling.Checkpoints = checkpointStore
	focusDriver.promotion = newFocusPromotion(checkpointStore, logger)
	// The session store has one delete hook: everything kept beside a
	// session goes with it through this chain.
	attachSessionDeleteHooks(sessionStore,
		checkpointCleanup(checkpointStore, sessionStore, logger),
		focusPipelineCleanup(sessionStore, logger),
		focusChatCleanup(sessionStore, logger),
		workLedgerSessionCleanup(workLedger, logger),
	)
	retention := &sessionRetention{
		store:        sessionStore,
		policy:       sessionRetentionPolicyFromDays(cfg.SessionAutoArchiveDays, cfg.SessionAutoDeleteDays),
		defaultID:    cfg.SessionDefaultID,
		retire:       sessionWorktrees.retire,
		beforeDelete: chatTooling.DevMemory.taskRemoved,
		notify:       dispatcher.Emit,
		audit: func(entry ops.AutomationAuditEntry) {
			_, _ = opsManager.RecordAutomationAudit(entry)
		},
		logger:    logger,
		statePath: filepath.Join(cfg.WorkspaceDir, "_shared", "session-retention.json"),
	}
	go sweepOrphanFocusPipelines(sessionStore, logger)
	// Synchronous, before the API serves: no driver run exists yet.
	if n := interruptFocusPipelines(sessionStore, time.Now(), logger); n > 0 {
		logger.Info().Int("count", n).Msg("focus: pipelines left mid-step by the last run wait at an interrupted gate")
	}
	chatTooling.Notify = dispatcher.Emit
	chatTooling.SessionCosts = sessionCostsFrom(deps.usageTracker)

	chatTooling.AutomationToolsForWorkspace = func(workspaceID string) []tool.Tool {
		resolvedStore, err := cronStoreResolver.Resolve(defaultWorkspaceID)
		if err != nil {
			logger.Warn().Err(err).Msg("resolve cron store failed for chat tools")
			resolvedStore = cronStore
		}
		return buildAutomationTools(resolvedStore, cronRunner)
	}
	chatTools := buildOptionalChatTools(cfg, agentRuntime, deps.llmRouter, deps.usageTracker)
	if cfg.ChannelsTelegramEnabled {
		chatTools = append(chatTools, telegramSendTool)
	}
	cronPromptDeps := chatHandlerDeps{
		workspaceDir:  cfg.WorkspaceDir,
		store:         sessionStore,
		router:        deps.llmRouter,
		logger:        logger,
		maxIters:      cfg.AgentMaxIterations,
		mainSessionID: mainSessionID,
		tooling:       chatTooling,
		extraTools:    chatTools,
	}
	baseCronRunner := newCronJobRunner(
		cfg.WorkspaceDir,
		sessionStore,
		newCronPromptRunnerWithSessionContext(apiRunPromptWithTools, cronPromptDeps),
		logger,
		dispatcher.Emit,
		mainSessionID,
		cfg.CronRunHistoryLimit,
		func(ctx context.Context) (string, error) {
			_ = ctx
			if telegramPairings == nil {
				return "", nil
			}
			return telegramPairings.resolveDefaultChatID()
		},
		func(ctx context.Context, job cron.Job, reminderText string) error {
			if telegramSender == nil || strings.TrimSpace(reminderText) == "" {
				return nil
			}
			meta, _ := cron.ExtractPayloadMeta(job.Payload)
			chatID := strings.TrimSpace(meta.TelegramChatID)
			threadID := strings.TrimSpace(meta.TelegramThreadID)
			botID := strings.TrimSpace(meta.TelegramBotID)
			if chatID == "" && telegramPairings != nil {
				resolvedChatID, err := telegramPairings.resolveDefaultChatID()
				if err != nil {
					if strings.Contains(strings.ToLower(strings.TrimSpace(err.Error())), "multiple paired telegram chats") {
						logger.Debug().Str("job_id", strings.TrimSpace(job.ID)).Msg("skip cron reminder telegram send: multiple paired chats")
						return nil
					}
					return err
				}
				chatID = strings.TrimSpace(resolvedChatID)
			}
			if chatID == "" {
				return nil
			}
			sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			sendResult, err := telegramSender.Send(sendCtx, telegramSendRequest{
				BotID:    botID,
				ChatID:   chatID,
				ThreadID: threadID,
				Text:     reminderText,
			})
			if err != nil {
				return err
			}
			if agentRuntime != nil {
				recordPayload := map[string]any{
					"provider":      "telegram",
					"cron_job_id":   strings.TrimSpace(job.ID),
					"cron_job_name": strings.TrimSpace(job.Name),
				}
				if botID != "" {
					recordPayload["bot_id"] = botID
				}
				if sendResult.MessageID > 0 {
					recordPayload["message_id"] = sendResult.MessageID
				}
				if sendResult.ChatID != "" {
					recordPayload["provider_chat_id"] = sendResult.ChatID
				}
				if _, recordErr := agentRuntime.OutboundTelegram(botID, chatID, threadID, reminderText, recordPayload); recordErr != nil {
					logger.Debug().Err(recordErr).Str("job_id", strings.TrimSpace(job.ID)).Str("chat_id", chatID).Msg("record cron reminder telegram outbound failed")
				}
			}
			return nil
		},
		reminderQueue,
		initiativeSetup.RemindActive,
	)
	baseCronRunner = withCronNotStartedNotice(baseCronRunner, cronStore, dispatcher.Emit, time.Now)
	if initiativeSetup.ShareResultActive {
		baseCronRunner = withCronResultReport(baseCronRunner, resultQueue, nowFn)
	}
	cronRunner = func(ctx context.Context, job cron.Job) (string, error) {
		if baseCronRunner != nil {
			return baseCronRunner(ctx, job)
		}
		return "", fmt.Errorf("cron runner not configured")
	}
	pulseSetup = buildPulseRuntime(pulseSetupInputs{
		Config:           cfg,
		WorkspaceDir:     cfg.WorkspaceDir,
		Router:           deps.llmRouter,
		CronStore:        cronStore,
		SessionStore:     sessionStore,
		AgentRuntime:     agentRuntime,
		OpsManager:       opsManager,
		DeliveryCounter:  telegramDeliveryCounter,
		ReflectionHealth: reflectionHealthFromSetup(reflectionSetup),
		ChatDeps:         cronPromptDeps,
		NotifyEmit:       dispatcher.Emit,
		Logger:           logger,
	})
	if pulseSetup.Runtime != nil {
		caseBridge.sources.pulse = pulseSetup.Runtime.Snapshot
	}
	chatHandler := newChatAPIHandlerWithRuntimeConfig(
		cfg.WorkspaceDir,
		sessionStore,
		nil,
		deps.llmRouter,
		logger,
		cfg.AgentMaxIterations,
		activity,
		mainSessionID,
		chatTooling,
		chatTools...,
	)
	consoleHandler, consoleBuild, err := newConsoleHandler(logger)
	if err != nil {
		if workScheduler != nil {
			workScheduler.Close()
		}
		if workLedger != nil {
			_ = workLedger.Close()
		}
		return nil, err
	}
	// consoleBuildState lets the e2e-only hook (e2e_console_build.go)
	// override what healthz reports without restarting the process, so a
	// Playwright spec can simulate a new server build landing (tars#1257).
	consoleBuildTracker := newConsoleBuildState(consoleBuild)
	usageHandler := apihandlers.NewUsageHandler(deps.usageTracker, cfg.APIAuthMode, logger)
	logsHandler := apihandlers.NewLogsHandler(cfg.WorkspaceDir, apihandlers.NormalizeRuntimeLogFilePath(buildLoggerConfig(opts, cfg).FilePath), logger)
	opsHandler := newOpsAPIHandler(opsManager, logger, dispatcher.Emit, sessionStore)
	statusHandler := newStatusAPIHandler(cfg.WorkspaceDir, sessionStore, mainSessionID, logger)
	authHandler := newAuthAPIHandler(cfg.APIAuthMode, cfg.WorkspaceDir)
	keepAwake := newDeskKeepAwake(cfg.WorkspaceDir, logger)
	consoleAuthStore := consoleauth.NewStore(cfg.WorkspaceDir)
	devicesHandler := apihandlers.NewDevicesHandler(consoleAuthStore, logger, apihandlers.WithKeepAwake(keepAwake))
	remoteChatHandler := apihandlers.NewRemoteChatHandler(sessionStore, consoleAuthStore, logger)
	migrateDeviceChats(sessionStore, consoleAuthStore, logger)
	resolvedConfigPath := config.ResolveConfigPath(opts.ConfigPath)
	remoteAccessHandler := apihandlers.NewRemoteAccessHandler(apihandlers.RemoteAccessOptions{
		Config:         cfg,
		ConfigPath:     resolvedConfigPath,
		Logger:         logger,
		RelayTargetURL: remoteaccess.DefaultRelayTargetURL,
	})
	healthzHandler := newHealthzAPIHandler(nowFn, dashboardAuthHealthzStatus(cfg), func() bool { return config.NeedsSetup(cfg) }, consoleBuildTracker.Get, func() string { return cfg.Console.DefaultMode }, func() bool { return cfg.Console.ExpertMode }, false)
	setupHandler := apihandlers.NewSetupHandler(opts.ConfigPath, cfg, logger)
	providersModelsHandler := newProvidersModelsAPIHandler(providerModelsService, logger)
	compactHandler := newCompactAPIHandler(cfg.WorkspaceDir, sessionStore, deps.llmRouter, logger)
	cronHandler := newCronAPIHandlerWithRunnerAndResolver(cronStoreResolver, cronRunner, logger)
	mcpHandler := newMCPAPIHandler(mcpClient, logger)
	extensionsHandler := newExtensionsAPIHandlerWithHealth(extensionsManager, logger, func() (bool, int) {
		if agentRuntime == nil {
			return false, 0
		}
		return true, refreshAgentRuntimeExecutors("extensions_reload")
	}, sessionStore, extensionHealthOptions{MCPProvider: mcpClient, WorkspaceDir: cfg.WorkspaceDir})
	agentSubagentsHandler := newAgentRuntimeSubagentsAPIHandler(agentRuntime, cfg, func() {
		_ = refreshAgentRuntimeExecutors("agentruntime_subagents_update")
	}, deps.llmRouter)
	agentRuntimeHandler := newAgentRuntimeAPIHandler(agentRuntime, logger, func() {
		_ = refreshAgentRuntimeExecutors("agentruntime_reload")
	})
	telegramInbound := newTelegramInboundHandler(
		cfg.WorkspaceDir,
		sessionStore,
		nil,
		telegramSender,
		agentRuntime,
		telegramPairings,
		cfg.ChannelsTelegramDMPolicy,
		logger,
	)
	telegramInbound.mainSessionID = strings.TrimSpace(mainSessionID)
	telegramInbound.llmRouter = deps.llmRouter
	telegramInbound.sessionScope = normalizeTelegramSessionScope(cfg.SessionTelegramScope)
	telegramInbound.maxIterations = cfg.AgentMaxIterations
	telegramInbound.tooling = chatTooling
	telegramInbound.extraTools = append([]tool.Tool(nil), chatTools...)
	telegramInbound.commands = newTelegramCommandHandler(telegramCommandHandlerOptions{
		Store:          sessionStore,
		CronResolver:   cronStoreResolver,
		Runtime:        agentRuntime,
		MainSession:    mainSessionID,
		SessionScope:   cfg.SessionTelegramScope,
		ProviderModels: providerModelsService,
		Logger:         logger,
	})
	telegramInbound.media = newTelegramMediaDownloader(cfg.TelegramBotToken, cfg.WorkspaceDir)
	telegramPoller := newTelegramUpdatePoller(cfg.TelegramBotToken, logger, telegramInbound.HandleUpdate)
	if telegramPoller != nil {
		telegramPoller = telegramPoller.withOffsetStore(
			telegramPairings.lastUpdateIDValue,
			telegramPairings.setLastUpdateID,
		)
	}
	channelsHandler := newChannelsAPIHandlerFull(
		agentRuntime,
		telegramSender,
		telegramPairings,
		cfg.ChannelsTelegramDMPolicy,
		cfg.ChannelsTelegramPollingEnabled,
		embodimentSubsystem,
		logger,
	)
	embodimentHandler := newEmbodimentAPIHandler(agentRuntime, embodimentSubsystem, logger, func(_ context.Context, evt notificationEvent) {
		broker.Publish(evt)
	})
	hubInstaller := skillhub.NewInstaller(cfg.WorkspaceDir)
	_ = hubInstaller.Sources.Register(openclaw.New())
	_ = hubInstaller.Sources.Register(hermes.New())
	_ = hubInstaller.Sources.Register(anthropic.New())
	skillhubHandler := newSkillhubAPIHandler(hubInstaller, extensionsManager, logger)
	skillCreatorHandler := newSkillCreatorAPIHandler(cfg.WorkspaceDir, logger, nil, extensionsManager)
	skillExtractionHandler := newSkillExtractionAPIHandler(cfg.WorkspaceDir, sessionStore, deps.llmRouter, logger, extensionsManager, workLedger)
	mcpCreatorHandler := newMCPServerCreatorAPIHandler(cfg.WorkspaceDir, logger, nil, deps.llmRouter)
	gitHandler := apihandlers.NewGitHandler(cfg.WorkspaceDir, sessionStore, opsManager, logger)
	eventsHandler := notification.NewEventsAPIHandler(broker, notificationStore, logger)
	configHandler := apihandlers.NewConfigHandler(resolvedConfigPath, cfg, cfg.WorkspaceDir, execRestart, logger)
	filesystemHandler := newFilesystemBrowseHandler(logger)
	workspaceFilesHandler := newWorkspaceFilesHandler(cfg.WorkspaceDir, logger)
	terminalHandler := newTerminalAPIHandler(cfg.WorkspaceDir, sessionStore, logger)
	memoryHandler := newMemoryAPIHandler(cfg.WorkspaceDir, memoryBackend, logger)
	codexUsageHandler := newCodexRateLimitAPIHandler(deps.llmRouter, cfg.APIAuthMode)
	agentRunsHandler := newAgentRunsAPIHandlerWithWorkLedgerAndInflightLimit(agentRuntime, workLedger, logger, cfg.APIMaxInflightAgentRuns)
	sessionHandler := newSessionAPIHandlerFullWithLocalSkillsAndWorkLedger(sessionStore, logger, deps.usageTracker, sessionStyleDefaultsFromConfig(cfg), dispatcher.Emit, overrideService, deps.llmRouter, localSkillsHandlerDeps{provider: extensionsManager, workspaceDir: cfg.WorkspaceDir}, workLedger)
	workLedgerHandler := newWorkLedgerAPIHandler(workLedger, logger, workScheduler)
	botsHandler := apihandlers.NewBotsHandler(apihandlers.BotsOptions{
		Store: bots.NewStore(cfg.WorkspaceDir),
		Available: newBotCatalog(chatHandlerDeps{
			workspaceDir: cfg.WorkspaceDir,
			store:        sessionStore,
			router:       deps.llmRouter,
			logger:       logger,
			tooling:      chatTooling,
			extraTools:   chatTools,
		}),
		Router: deps.llmRouter,
	})
	registerAPIRoutes(mux, apiRouteHandlers{
		pulse:             pulseSetup.Handler,
		caseBridge:        newCaseBridgeHandler(caseBridge),
		initiative:        initiativeSetup.Handler,
		consolePresence:   newConsolePresenceAPIHandler(presenceStore, initiativeSetup.Brief, nowFn, logger),
		reflection:        reflectionSetup.Handler,
		chat:              chatHandler,
		sessions:          withGoalAudit(withWorktreeRetire(withSessionCreateIn(sessionHandler, sessionWorktrees), sessionWorktrees), auditTo(opsManager)),
		worktrees:         newSessionWorktreeHandler(sessionWorktrees),
		sessionFolders:    newSessionFoldersHandler(sessionWorktrees),
		focus:             newFocusPipelineHandler(sessionStore, sessionWorktrees, focusDriver, logger),
		focusTemplateEdit: newFocusTemplateEditHandler(sessionStore, deps.llmRouter, logger, templateProposals),
		bots:              botsHandler,
		focusRelease:      newFocusReleaseHandler(sessionStore, logger),
		focusReads:        apihandlers.NewFocusReadsHandler(sessionStore, checkpointStore, logger),
		focusReadiness:    newFocusReadinessHandler(cfg),
		focusMemory:       newFocusMemoryHandler(cfg, resolvedConfigPath, chatTooling.DevMemory, focusDriver, logger),
		easyReadiness:     newEasyReadinessHandler(cfg),
		focusEvents:       newFocusEventsHandler(focusEvents),
		remoteChat:        remoteChatHandler,
		checkpoints:       newCheckpointAPIHandler(checkpointStore, sessionStore, logger),
		permissionMode: newPermissionModeHandler(sessionStore,
			chatPermissionModeResolver{overrides: overrideService, configFlag: strings.TrimSpace(cfg.ClaudeCodeCLIPermissionMode)},
			auditTo(opsManager)),
		work:            workLedgerHandler,
		memory:          memoryHandler,
		console:         consoleHandler,
		usage:           usageHandler,
		logs:            logsHandler,
		ops:             opsHandler,
		status:          statusHandler,
		auth:            authHandler,
		devices:         devicesHandler,
		remoteAccess:    remoteAccessHandler,
		healthz:         healthzHandler,
		setup:           setupHandler,
		providersModels: providersModelsHandler,
		compact:         compactHandler,
		cron:            cronHandler,
		mcp:             mcpHandler,
		extensions:      extensionsHandler,
		agentRuns:       agentRunsHandler,
		agentSubagents:  agentSubagentsHandler,
		agentRuntime:    agentRuntimeHandler,
		channels:        channelsHandler,
		embodiment:      embodimentHandler,
		events:          eventsHandler,
		config:          configHandler,
		localEmbed: apihandlers.NewLocalEmbedHandler(apihandlers.LocalEmbedOptions{
			ConfigPath: resolvedConfigPath,
			Running:    cfg,
			Semantic:   semanticMemoryConfigFromConfig(cfg),
			Logger:     logger,
		}),
		skillhub:        skillhubHandler,
		skillCreator:    skillCreatorHandler,
		skillExtraction: skillExtractionHandler,
		mcpCreator:      mcpCreatorHandler,
		git:             gitHandler,
		filesystem:      filesystemHandler,
		workspaceFiles:  workspaceFilesHandler,
		terminal:        terminalHandler,
		codexUsage:      codexUsageHandler,
	})
	// Empty outside an `-tags e2e` build (see e2e_hooks.go/e2e_events.go).
	applyE2ERouteHooks(mux, e2eRouteDeps{Broker: broker, InitiativeRuntime: initiativeSetup.Runtime, Presence: presenceStore, Brief: initiativeSetup.Brief, ConsoleBuild: consoleBuildTracker, TemplateProposals: templateProposals, DevMemory: chatTooling.DevMemory})

	server := &http.Server{
		Addr:    opts.APIAddr,
		Handler: applyAPIMiddleware(cfg, logger, privateSessionGuard(sessionStore, mux), stderr),
	}
	agentRuntimeAgentsWatch := newAgentRuntimeAgentsWatcher(agentRuntimeAgentsWatcherOptions{
		WorkspaceDir: cfg.WorkspaceDir,
		Debounce:     time.Duration(cfg.AgentRuntimeAgentsWatchDebounceMS) * time.Millisecond,
		Logger:       logger,
		Refresh: func(reason string) {
			_ = refreshAgentRuntimeExecutors(reason)
		},
	})
	cronManager := newWorkspaceCronManager(cronStoreResolver, cronRunner, 30*time.Second, nowFn, logger)
	watchdogManager := newWorkspaceWatchdogManager(watchdogRunner, defaultWatchdogInterval)

	focusAlerts := newFocusMobileAlerts(cfg, sessionStore, unattended, telegramSender, telegramPairings, logger)
	focusDriver.criticalTelegram = focusAlerts.critical

	return &serveAPIRuntime{
		cfg:                         cfg,
		configPath:                  resolvedConfigPath,
		mainSessionID:               mainSessionID,
		server:                      server,
		extensionsManager:           extensionsManager,
		agentRuntime:                agentRuntime,
		agentRuntimeAgentsWatch:     agentRuntimeAgentsWatch,
		cronManager:                 cronManager,
		memoryCache:                 chatTooling.MemoryCache,
		watchdogManager:             watchdogManager,
		embodimentSubsystem:         embodimentSubsystem,
		pulseRuntime:                pulseSetup.Runtime,
		reflectionRuntime:           reflectionSetup.Runtime,
		initiativeRuntime:           initiativeSetup.Runtime,
		initiativeReminders:         reminderQueue,
		initiativeResults:           resultQueue,
		initiativeShareResultActive: initiativeSetup.ShareResultActive,
		initiativeRemindActive:      initiativeSetup.RemindActive,
		workLedger:                  workLedger,
		workScheduler:               workScheduler,
		telegramPoller:              telegramPoller,
		remoteAccessRunner:          remoteaccess.ExecRunner{},
		remoteAccessTargetURL:       remoteaccess.DefaultTargetURL,
		focusDriver:                 focusDriver,
		caseBridge:                  caseBridge,
		sessionRetention:            retention,
		focusAlerts:                 focusAlerts,
		focusEvents:                 focusEvents,
		templateEvidence:            templateEvidence,
		templateProposals:           templateProposals,
		keepAwake:                   keepAwake,
	}, nil
}

func attachUsageWarningNotifier(router llm.Router, notifier usage.WarningNotifier) {
	if router == nil || notifier == nil {
		return
	}
	seen := map[*usage.TrackedClient]struct{}{}
	for _, tier := range []llm.Tier{llm.TierHeavy, llm.TierStandard, llm.TierLight} {
		client, _, err := router.ClientForTier(tier)
		if err != nil {
			continue
		}
		tracked, ok := client.(*usage.TrackedClient)
		if !ok || tracked == nil {
			continue
		}
		if _, ok := seen[tracked]; ok {
			continue
		}
		seen[tracked] = struct{}{}
		tracked.SetNotifier(notifier)
	}
}

func registerAPIRoutes(mux *http.ServeMux, handlers apiRouteHandlers) {
	if mux == nil {
		return
	}
	mux.Handle("/v1/pulse/", handlers.pulse)
	mux.Handle("/v1/initiative/", handlers.initiative)
	if handlers.caseBridge != nil {
		mux.Handle("/v1/case/", handlers.caseBridge)
	}
	if handlers.consolePresence != nil {
		mux.Handle("/v1/console/presence", handlers.consolePresence)
	}
	mux.Handle("/v1/reflection/", handlers.reflection)
	mux.Handle("/v1/chat", handlers.chat)
	mux.Handle("/v1/chat/", handlers.chat)
	mux.Handle("/v1/sessions", handlers.sessions)
	mux.Handle("/v1/sessions/", handlers.sessions)
	mux.Handle("/v1/admin/tasks", handlers.sessions)
	mux.Handle("/v1/admin/sessions", handlers.sessions)
	mux.Handle("/v1/admin/sessions/", handlers.sessions)
	if handlers.worktrees != nil {
		mux.Handle("/v1/admin/sessions/{id}/worktree", handlers.worktrees)
	}
	if handlers.sessionFolders != nil {
		mux.Handle("/v1/admin/session-folders", handlers.sessionFolders)
	}
	if handlers.focus != nil {
		mux.Handle("/v1/focus/pipelines", handlers.focus)
		mux.Handle("/v1/focus/pipelines/", handlers.focus)
		mux.Handle("/v1/focus/templates", handlers.focus)
		mux.Handle("/v1/focus/folders", handlers.focus)
		mux.Handle("/v1/focus/queue", handlers.focus)
		mux.Handle("/v1/focus/queue/", handlers.focus)
		mux.Handle("/v1/focus/board", handlers.focus)
		mux.Handle("/v1/focus/board/tasks", handlers.focus)
		mux.Handle("/v1/focus/board/chat", handlers.focus)
		mux.Handle("/v1/focus/exec-report", handlers.focus)
		mux.Handle("/v1/focus/engines", handlers.focus)
		mux.Handle("/v1/focus/answer-report", handlers.focus)
		mux.Handle("/v1/focus/chats", handlers.focus)
		mux.Handle("/v1/focus/chats/", handlers.focus)
		mux.Handle("/v1/easy/projects", handlers.focus)
		mux.Handle("/v1/easy/projects/", handlers.focus)
	}
	if handlers.focusTemplateEdit != nil {
		mux.Handle("/v1/focus/templates/", handlers.focusTemplateEdit)
		mux.Handle("/v1/focus/template-default", handlers.focusTemplateEdit)
	}
	registerBotRoutes(mux, handlers.bots)
	if handlers.focusRelease != nil {
		mux.Handle("/v1/focus/release-train", handlers.focusRelease)
	}
	// A pipeline screen's session, transcript and checkpoint reads, scoped by
	// the pipeline in the path, for paired phones (never /v1/admin).
	if handlers.focusReads != nil {
		mux.Handle("/v1/focus/pipelines/{id}/session", handlers.focusReads)
		mux.Handle("/v1/focus/pipelines/{id}/history", handlers.focusReads)
		mux.Handle("/v1/focus/pipelines/{id}/checkpoints", handlers.focusReads)
		mux.Handle("/v1/focus/pipelines/{id}/checkpoints/{turn}/diff", handlers.focusReads)
		mux.Handle("/v1/focus/pipelines/{id}/memory", handlers.focusReads)
	}
	// Development memory's screen: admin only, never on a phone (M11).
	if handlers.focusMemory != nil {
		mux.Handle("/v1/focus/memory", handlers.focusMemory)
		mux.Handle("/v1/focus/memory/", handlers.focusMemory)
	}
	if handlers.focusReadiness != nil {
		mux.Handle("/v1/focus/readiness", handlers.focusReadiness)
	}
	if handlers.easyReadiness != nil {
		mux.Handle("/v1/easy/readiness", handlers.easyReadiness)
		mux.Handle("/v1/easy/sign-in-window", handlers.easyReadiness)
	}
	if handlers.focusEvents != nil {
		mux.Handle("/v1/focus/events", handlers.focusEvents)
	}
	// A paired phone's one chat session for a plain question outside a
	// focus task (docs/decisions/mobile-remote.md §8).
	if handlers.remoteChat != nil {
		mux.Handle("/v1/remote/chat/session", handlers.remoteChat)
		mux.Handle("/v1/remote/chat/history", handlers.remoteChat)
	}
	if handlers.permissionMode != nil {
		mux.Handle("/v1/admin/sessions/{id}/permission-mode", handlers.permissionMode)
	}
	if handlers.checkpoints != nil {
		mux.Handle("/v1/admin/sessions/{id}/checkpoints", handlers.checkpoints)
		mux.Handle("/v1/admin/sessions/{id}/checkpoints/{turn}/diff", handlers.checkpoints)
		mux.Handle("/v1/admin/sessions/{id}/checkpoints/{turn}/revert", handlers.checkpoints)
		mux.Handle("/v1/admin/sessions/{id}/checkpoints/reverts/{revert}/undo", handlers.checkpoints)
	}
	mux.Handle("/v1/admin/plans/archive", handlers.sessions)
	mux.Handle("/v1/work/works", handlers.work)
	mux.Handle("/v1/work/works/", handlers.work)
	mux.Handle("/v1/admin/work/works/", handlers.work)
	mux.Handle("/v1/work/legacy/sessions/", handlers.work)
	mux.Handle("/v1/memory/assets", handlers.memory)
	mux.Handle("/v1/memory/file", handlers.memory)
	mux.Handle("/v1/memory/search", handlers.memory)
	mux.Handle("/v1/memory/prefetch", handlers.memory)
	mux.Handle("/v1/memory/inbox", handlers.memory)
	mux.Handle("/v1/memory/inbox/review", handlers.memory)
	mux.Handle("/v1/workspace/sysprompt/files", handlers.memory)
	mux.Handle("/v1/workspace/sysprompt/file", handlers.memory)
	mux.Handle("/v1/admin/sysprompt/preview", handlers.memory)
	mux.Handle("/console", handlers.console)
	mux.Handle("/console/", handlers.console)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/console/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	if viteProxy := newConsoleDevViteHandler(); viteProxy != nil {
		for _, prefix := range []string{"/@vite/", "/@fs/", "/src/", "/node_modules/"} {
			mux.Handle(prefix, viteProxy)
		}
	}
	mux.Handle("/v1/usage/summary", handlers.usage)
	mux.Handle("/v1/usage/limits", handlers.usage)
	mux.Handle("/v1/admin/usage/today", handlers.usage)
	mux.Handle("/v1/admin/analytics", handlers.usage)
	mux.Handle("/v1/admin/llm/codex/usage", handlers.codexUsage)
	mux.Handle("/v1/admin/logs", handlers.logs)
	mux.Handle("/v1/ops/status", handlers.ops)
	mux.Handle("/v1/ops/cleanup/plan", handlers.ops)
	mux.Handle("/v1/ops/cleanup/apply", handlers.ops)
	mux.Handle("/v1/ops/approvals", handlers.ops)
	mux.Handle("/v1/ops/approvals/", handlers.ops)
	mux.Handle("/v1/ops/automation-audit", handlers.ops)
	mux.Handle("/v1/status", handlers.status)
	mux.Handle("/v1/auth/whoami", handlers.auth)
	mux.Handle("/v1/auth/login", handlers.auth)
	mux.Handle("/v1/auth/pairing-login", handlers.auth)
	mux.Handle("/v1/auth/device-pair", handlers.auth)
	mux.Handle("/v1/auth/logout", handlers.auth)
	mux.Handle("/v1/auth/users/", handlers.auth)
	if handlers.devices != nil {
		mux.Handle("/v1/admin/devices", handlers.devices)
		mux.Handle("/v1/admin/devices/", handlers.devices)
	}
	if handlers.remoteAccess != nil {
		mux.Handle("/v1/admin/remote-access/status", handlers.remoteAccess)
		mux.Handle("/v1/admin/remote-access/enable", handlers.remoteAccess)
		mux.Handle("/v1/admin/remote-access/disable", handlers.remoteAccess)
	}
	mux.Handle("/v1/healthz", handlers.healthz)
	mux.Handle("/v1/setup/status", handlers.setup)
	mux.Handle("/v1/providers", handlers.providersModels)
	mux.Handle("/v1/models", handlers.providersModels)
	mux.Handle("/v1/admin/setup/discover", handlers.providersModels)
	mux.Handle("/v1/admin/providers/test", handlers.providersModels)
	mux.Handle("/v1/compact", handlers.compact)
	mux.Handle("/v1/cron/jobs", handlers.cron)
	mux.Handle("/v1/cron/jobs/", handlers.cron)
	mux.Handle("/v1/mcp/servers", handlers.mcp)
	mux.Handle("/v1/mcp/tools", handlers.mcp)
	mux.Handle("/v1/skills", handlers.extensions)
	mux.Handle("/v1/skills/", handlers.extensions)
	mux.Handle("/v1/plugins", handlers.extensions)
	mux.Handle("/v1/runtime/extensions/reload", handlers.extensions)
	mux.Handle("/v1/runtime/extensions/disabled", handlers.extensions)
	mux.Handle("/v1/runtime/extensions/health", handlers.extensions)
	mux.Handle("/v1/runtime/extensions/repair", handlers.extensions)
	mux.Handle("/v1/agentruntime/agents", handlers.agentRuns)
	mux.Handle("/v1/agentruntime/runs", handlers.agentRuns)
	mux.Handle("/v1/agentruntime/runs/", handlers.agentRuns)
	mux.Handle("/v1/agentruntime/subagents", handlers.agentSubagents)
	mux.Handle("/v1/agentruntime/subagents/", handlers.agentSubagents)
	mux.Handle("/v1/agentruntime/status", handlers.agentRuntime)
	mux.Handle("/v1/agentruntime/reload", handlers.agentRuntime)
	mux.Handle("/v1/agentruntime/restart", handlers.agentRuntime)
	mux.Handle("/v1/agentruntime/reports/summary", handlers.agentRuntime)
	mux.Handle("/v1/agentruntime/reports/runs", handlers.agentRuntime)
	mux.Handle("/v1/agentruntime/reports/channels", handlers.agentRuntime)
	// Browser routes are now registered via plugin HTTP handlers
	mux.Handle("/v1/channels/webhook/inbound/", handlers.channels)
	mux.Handle("/v1/channels/telegram/webhook/", handlers.channels)
	mux.Handle("/v1/channels/telegram/send", handlers.channels)
	mux.Handle("/v1/channels/telegram/pairings", handlers.channels)
	mux.Handle("/v1/channels/telegram/pairings/", handlers.channels)
	mux.Handle("/v1/embodiment/percept/", handlers.embodiment)
	mux.Handle("/v1/embodiment/percepts/", handlers.embodiment)
	mux.Handle("/v1/events/stream", handlers.events)
	mux.Handle("/v1/events/history", handlers.events)
	mux.Handle("/v1/events/read", handlers.events)
	mux.Handle("/v1/admin/config", handlers.config)
	mux.Handle("/v1/admin/config/values", handlers.config)
	mux.Handle("/v1/admin/config/schema", handlers.config)
	mux.Handle("/v1/admin/reset/workspace", handlers.config)
	mux.Handle("/v1/admin/restart", handlers.config)
	mux.Handle("/v1/admin/local-embed", handlers.localEmbed)
	mux.Handle("/v1/admin/local-embed/", handlers.localEmbed)
	mux.Handle("/v1/hub/registry", handlers.skillhub)
	mux.Handle("/v1/hub/sources", handlers.skillhub)
	mux.Handle("/v1/hub/skills", handlers.skillhub)
	mux.Handle("/v1/hub/installed", handlers.skillhub)
	mux.Handle("/v1/hub/install", handlers.skillhub)
	mux.Handle("/v1/hub/uninstall", handlers.skillhub)
	mux.Handle("/v1/hub/update", handlers.skillhub)
	mux.Handle("/v1/hub/skill-content", handlers.skillhub)
	mux.Handle("/v1/admin/skills/draft", handlers.skillCreator)
	mux.Handle("/v1/admin/skills/save-local", handlers.skillCreator)
	mux.Handle("/v1/admin/skills/test", handlers.skillCreator)
	mux.Handle("/v1/admin/skills/submit-pr", handlers.skillCreator)
	mux.Handle("/v1/admin/skills/", handlers.skillCreator)
	mux.Handle("/v1/admin/skills/extractions", handlers.skillExtraction)
	mux.Handle("/v1/admin/skills/extractions/extract", handlers.skillExtraction)
	mux.Handle("/v1/admin/skills/extractions/review", handlers.skillExtraction)
	mux.Handle("/v1/admin/mcp-servers/draft", handlers.mcpCreator)
	mux.Handle("/v1/admin/mcp-servers/save-local", handlers.mcpCreator)
	mux.Handle("/v1/admin/mcp-servers/test", handlers.mcpCreator)
	mux.Handle("/v1/admin/mcp-servers/submit-pr", handlers.mcpCreator)
	mux.Handle("/v1/git/", handlers.git)
	mux.Handle("/v1/filesystem/browse", handlers.filesystem)
	mux.Handle("/v1/filesystem/files", handlers.workspaceFiles)
	mux.Handle("/v1/workspace/files", handlers.workspaceFiles)
	mux.Handle("/v1/workspace/files/", handlers.workspaceFiles)
	mux.Handle("/v1/terminal/open", handlers.terminal)
	mux.Handle("/v1/terminal/ws", handlers.terminal)
}

func startBackgrounds(ctx context.Context, runtime *serveAPIRuntime, logger zerolog.Logger) error {
	finishStartup := beginBackgroundStartupStep(logger, "start_backgrounds")
	if runtime == nil {
		err := fmt.Errorf("serve runtime is required")
		finishStartup(err)
		return err
	}
	cfg := runtime.cfg

	runtime.workLedgerMaintenance = startWorkLedgerMaintenance(ctx, runtime.workLedger, logger)
	runtime.sessionRetentionWait = runtime.sessionRetention.start(ctx)
	startFocusAlerts(ctx, runtime)
	runtime.focusEvents.start(ctx)
	runtime.templateProposals.start(ctx)
	runtime.templateEvidence.start(ctx)
	runtime.keepAwake.start(ctx)
	startLocalEmbed(ctx, runtime, logger)

	if err := runBackgroundStartupStep(logger, "remote_access_reconcile", func() error {
		reconcileRemoteAccessOnStart(ctx, runtime, logger)
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}

	if err := runBackgroundStartupStep(logger, "agent_runtime_agents_watch", func() error {
		if runtime.agentRuntime != nil {
			runtime.agentRuntime.SetAgentsWatchEnabled(false)
		}
		if cfg.AgentRuntimeEnabled && cfg.AgentRuntimeAgentsWatch && runtime.agentRuntime != nil && runtime.agentRuntimeAgentsWatch != nil {
			started, watchErr := runtime.agentRuntimeAgentsWatch.Start(ctx)
			if watchErr != nil {
				logger.Warn().Err(watchErr).Msg("agent runtime agents watcher start failed")
			}
			runtime.agentRuntime.SetAgentsWatchEnabled(started)
			if started {
				logger.Info().Int("debounce_ms", cfg.AgentRuntimeAgentsWatchDebounceMS).Msg("agent runtime agents watcher started")
			} else {
				logger.Debug().Msg("agent runtime agents watcher skipped (workspace agents dir not found)")
			}
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}

	if err := runBackgroundStartupStep(logger, "extensions_manager", func() error {
		if runtime.extensionsManager != nil {
			if err := runtime.extensionsManager.Start(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "cron_manager", func() error {
		if runtime.cronManager != nil {
			go func() {
				if err := runtime.cronManager.Start(ctx); err != nil {
					logger.Error().Err(err).Msg("cron manager stopped with error")
				}
			}()
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "work_scheduler", func() error {
		if runtime.workScheduler != nil {
			go func() {
				if err := runtime.workScheduler.Run(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, workscheduler.ErrClosed) {
					logger.Error().Err(err).Msg("durable work scheduler stopped with error")
				}
			}()
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "pulse_runtime", func() error {
		if runtime.pulseRuntime != nil {
			runtime.pulseRuntime.Start(ctx)
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "embodiment_subsystem", func() error {
		if runtime.embodimentSubsystem != nil {
			return runtime.embodimentSubsystem.Start(ctx)
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "reflection_runtime", func() error {
		if runtime.reflectionRuntime != nil {
			runtime.reflectionRuntime.Start(ctx)
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "initiative_runtime", func() error {
		if runtime.initiativeReminders != nil && !runtime.initiativeRemindActive {
			runtime.initiativeReminders.FlushAll(ctx)
		}
		if runtime.initiativeResults != nil && !runtime.initiativeShareResultActive {
			runtime.initiativeResults.FlushAll(ctx)
		}
		if runtime.initiativeRuntime != nil {
			runtime.initiativeRuntime.Start(ctx)
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "watchdog_manager", func() error {
		if runtime.watchdogManager != nil {
			go func() {
				if err := runtime.watchdogManager.Start(ctx); err != nil {
					logger.Error().Err(err).Msg("watchdog manager stopped with error")
				}
			}()
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	if err := runBackgroundStartupStep(logger, "telegram_polling", func() error {
		if cfg.ChannelsTelegramEnabled && cfg.ChannelsTelegramPollingEnabled {
			if runtime.telegramPoller == nil {
				logger.Debug().Msg("telegram polling skipped (token or handler is not configured)")
			} else {
				go runtime.telegramPoller.Run(ctx)
				logger.Info().
					Str("dm_policy", normalizeTelegramDMPolicy(cfg.ChannelsTelegramDMPolicy)).
					Msg("telegram polling started")
			}
		}
		return nil
	}); err != nil {
		finishStartup(err)
		return err
	}
	finishStartup(nil)
	return nil
}

func runBackgroundStartupStep(logger zerolog.Logger, step string, fn func() error) error {
	finish := beginBackgroundStartupStep(logger, step)
	err := fn()
	finish(err)
	return err
}

func beginBackgroundStartupStep(logger zerolog.Logger, step string) func(error) {
	startedAt := time.Now()
	logger.Debug().Str("step", step).Msg("background startup step started")
	return func(err error) {
		duration := time.Since(startedAt)
		event := logger.Debug().
			Str("step", step).
			Int64("duration_ms", duration.Milliseconds())
		if err != nil {
			event.Err(err).Msg("background startup step failed")
			return
		}
		event.Msg("background startup step completed")
	}
}

func reconcileRemoteAccessOnStart(ctx context.Context, runtime *serveAPIRuntime, logger zerolog.Logger) {
	if runtime == nil || !runtime.cfg.RemoteAccessTailscaleServeEnabled {
		return
	}
	reconcileCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := remoteaccess.Reconcile(reconcileCtx, remoteaccess.Desired{
		Enabled:   true,
		HTTPSPort: runtime.cfg.RemoteAccessTailscaleServeHTTPSPort,
		TargetURL: remoteAccessTargetURL(runtime),
	}, remoteaccess.Options{
		Runner:    remoteAccessRunner(runtime),
		HTTPSPort: runtime.cfg.RemoteAccessTailscaleServeHTTPSPort,
		TargetURL: remoteAccessTargetURL(runtime),
	}); err != nil {
		logger.Warn().Err(err).Msg("remote access reconcile failed")
		return
	}
	// One switch, two ports: the phone preview relay follows remote access.
	if err := remoteaccess.EnableRelay(reconcileCtx, remoteAccessRelayOptions(runtime)); err != nil {
		logger.Warn().Err(err).Int("https_port", remoteaccess.DefaultRelayHTTPSPort).Msg("preview relay: tailscale serve port not mapped")
	}
	logger.Info().
		Int("https_port", effectiveRemoteAccessPort(runtime.cfg.RemoteAccessTailscaleServeHTTPSPort)).
		Msg("remote access reconciled")
}

func shutdownRuntime(ctx context.Context, runtime *serveAPIRuntime) {
	if runtime == nil {
		return
	}
	if runtime.localEmbed != nil {
		runtime.localEmbed.Stop()
	}
	// Focus runs start turns; stop them before the things turns use.
	runtime.focusDriver.Close(ctx)
	runtime.caseBridge.Close()
	if runtime.pulseRuntime != nil {
		runtime.pulseRuntime.Stop()
	}
	if runtime.reflectionRuntime != nil {
		runtime.reflectionRuntime.Stop()
	}
	if runtime.initiativeRuntime != nil {
		runtime.initiativeRuntime.Stop()
	}
	if runtime.embodimentSubsystem != nil {
		runtime.embodimentSubsystem.Stop()
	}
	if runtime.extensionsManager != nil {
		runtime.extensionsManager.Close()
	}
	if runtime.agentRuntimeAgentsWatch != nil {
		runtime.agentRuntimeAgentsWatch.Close()
	}
	if runtime.workScheduler != nil {
		runtime.workScheduler.Close()
	}
	if runtime.agentRuntime != nil {
		_ = runtime.agentRuntime.Close(ctx)
	}
	if runtime.cfg.RemoteAccessTailscaleServeEnabled {
		// Shutdown should continue even if Tailscale was logged out or the
		// Serve target was already removed outside TARS.
		_ = remoteaccess.DisableRelay(ctx, remoteAccessRelayOptions(runtime))
		_ = remoteaccess.Disable(ctx, remoteaccess.Options{
			Runner:    remoteAccessRunner(runtime),
			HTTPSPort: runtime.cfg.RemoteAccessTailscaleServeHTTPSPort,
			TargetURL: remoteAccessTargetURL(runtime),
		})
	}
	if runtime.focusDriver != nil && runtime.focusDriver.phonePreview != nil {
		runtime.focusDriver.phonePreview.close()
	}
	if runtime.server != nil {
		_ = runtime.server.Shutdown(ctx)
	}
	if runtime.sessionRetentionWait != nil {
		// A delete in flight finishes before the ledger it writes to closes.
		runtime.sessionRetentionWait()
	}
	if runtime.workLedgerMaintenance != nil {
		// Its context is the serve context, already cancelled on this path.
		runtime.workLedgerMaintenance()
	}
	if runtime.workLedger != nil {
		_ = runtime.workLedger.Close()
	}
}

// remoteAccessRelayOptions names the phone preview relay's serve port
// beside TARS's own.
func remoteAccessRelayOptions(runtime *serveAPIRuntime) remoteaccess.Options {
	return remoteaccess.Options{
		Runner:         remoteAccessRunner(runtime),
		HTTPSPort:      runtime.cfg.RemoteAccessTailscaleServeHTTPSPort,
		TargetURL:      remoteAccessTargetURL(runtime),
		RelayTargetURL: remoteaccess.DefaultRelayTargetURL,
	}
}

// startPreviewRelay starts the phone preview relay's listener: only a real
// `tars serve` does, so tests that build the server never take its port.
func startPreviewRelay(runtime *serveAPIRuntime, logger zerolog.Logger) {
	if runtime == nil || runtime.focusDriver == nil || runtime.focusDriver.phonePreview == nil {
		return
	}
	runtime.focusDriver.phonePreview.listen(previewrelay.DefaultAddr, logger)
}

func remoteAccessRunner(runtime *serveAPIRuntime) remoteaccess.Runner {
	if runtime != nil && runtime.remoteAccessRunner != nil {
		return runtime.remoteAccessRunner
	}
	return remoteaccess.ExecRunner{}
}

func remoteAccessTargetURL(runtime *serveAPIRuntime) string {
	if runtime != nil && strings.TrimSpace(runtime.remoteAccessTargetURL) != "" {
		return strings.TrimSpace(runtime.remoteAccessTargetURL)
	}
	return remoteaccess.DefaultTargetURL
}

func effectiveRemoteAccessPort(port int) int {
	if port > 0 {
		return port
	}
	return remoteaccess.DefaultHTTPSPort
}
