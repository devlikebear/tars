package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
)

// Templates whose stages name bots (focuspipeline/bots.go).
//
// focusAPI.open, which every create goes through, takes such a template
// only through admitBots: a person at this computer with the admin token,
// on the console's own page, never a phone, a vibe project or anything the
// server opens by itself; no bot that sets a ceiling or a list (PR 5), no
// execution tier, harness or promotion, and only engines bots can use.

// focusBotsOn says tasks may use bots. Off, every create whose template
// names bots is refused (bots_not_available), while pipelines that already
// have bots are still read, driven and shown as before.
var focusBotsOn = true

// Why a template's bots are refused. A screen turns these into words.
const (
	focusBotsDeskOnly          = "bots_desk_only"
	focusBotsCrossOrigin       = "bots_cross_origin"
	focusBotsInVibeProject     = "bots_in_vibe_project"
	focusBotsFolder            = "bots_folder_unusable"
	focusBotsWithExecTier      = "bots_with_exec_tier"
	focusBotsWithHarness       = "bots_with_harness"
	focusBotsDefaultConflict   = "bots_default_conflict"
	focusBotsTooMany           = "bots_too_many"
	focusBotUnusable           = "bot_unusable"
	focusBotNeedsLimits        = "bot_needs_limits"
	focusBotUnavailable        = "bot_unavailable"
	focusBotsNotAvailable      = "bots_not_available"
	focusBotChangesUnconfirmed = "bot_changes_unconfirmed"
	focusTemplateInTheWay      = "template_in_the_way"
)

// Reasons with focusBotUnavailable.
const (
	focusBotNoEngine          = "tier_not_configured"
	focusBotUnsupportedEngine = "unsupported_provider"
)

// focusBotError refuses a template's bots. Reason is the bots package's own
// code for focusBotUnusable. It never holds a record's text.
type focusBotError struct {
	status int
	code   string
	text   string
	bot    string
	field  string
	reason string
	// edit is what a save would change (focusBotChangesUnconfirmed).
	edit *focuspipeline.BotEdit
}

func (e *focusBotError) Error() string { return e.text }

func (e *focusBotError) body() map[string]any {
	out := map[string]any{"error": e.text, "code": e.code}
	for key, value := range map[string]string{"bot": e.bot, "field": e.field, "reason": e.reason} {
		if value != "" {
			out[key] = value
		}
	}
	if e.edit != nil {
		out["bot_changes"], out["base_version"] = e.edit.Changes, e.edit.Version
	}
	return out
}

// focusBotsAtDesk reports why r may not choose bots, nil when it may: an
// admin, at this computer, on the console's own page, in every auth mode.
func focusBotsAtDesk(r *http.Request) *focusBotError {
	if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin || !serverauth.IsDeskRequest(r) {
		return &focusBotError{status: http.StatusForbidden, code: focusBotsDeskOnly, text: "bots can only be chosen at this computer, with the admin token"}
	}
	if !serverauth.IsSameOriginRequest(r) {
		return &focusBotError{status: http.StatusForbidden, code: focusBotsCrossOrigin, text: "only the console's own page can choose bots"}
	}
	return nil
}

// focusBotChecks is what a template's bots are checked against.
type focusBotChecks struct {
	// resolve takes a bot into use (bots.Store.Resolve).
	resolve func(id string) (bots.Record, error)
	// kind is a tier's provider kind; "" is the chat's own tier.
	kind focusTierKind
	// vibeFolder reports whether one of the resolved folders holds, is or is
	// inside a vibe project.
	vibeFolder func(dirs []string) (bool, error)
}

func newFocusBotChecks(deps chatHandlerDeps, kind focusTierKind) *focusBotChecks {
	if deps.store == nil || deps.store.WorkspaceDir() == "" {
		return nil
	}
	store, available := bots.NewStore(deps.store.WorkspaceDir()), newBotCatalog(deps)
	return &focusBotChecks{
		resolve:    func(id string) (bots.Record, error) { return store.Resolve(id, available) },
		kind:       kind,
		vibeFolder: focusVibeFolder(deps.store),
	}
}

func (d *focusDriver) botChecks() *focusBotChecks {
	if d == nil {
		return nil
	}
	return d.bots
}

// check reports whether req may use tpl's bots and returns a copy of each,
// the built-ins its unnamed stages get included, in the order the stages
// first name them (focuspipeline.WithDefaultBots, then WithBots). Each bot
// is resolved once. Nothing has been created when it refuses.
func (c *focusBotChecks) check(ctx context.Context, tpl focuspipeline.Template, req focusCreateRequest, role string) ([]bots.Record, *focusBotError) {
	// Only create sets atDesk. What the server opens by itself (a vibe
	// project, a harness or promotion proposal) never chooses bots.
	if role != serverauth.RoleAdmin || !req.atDesk {
		return nil, &focusBotError{status: http.StatusForbidden, code: focusBotsDeskOnly, text: "a task with bots can only be started by a person at this computer, with the admin token"}
	}
	if strings.TrimSpace(req.ExecTier) != "" {
		return nil, &focusBotError{status: http.StatusBadRequest, code: focusBotsWithExecTier, text: "a task with bots cannot also set an execution tier"}
	}
	// Both read the pipeline's cards, which hold the bots' text, and copy
	// it into shared files and new pipelines.
	if req.HarnessProposal || req.VerifyPromotion {
		return nil, &focusBotError{status: http.StatusBadRequest, code: focusBotsWithHarness, text: "a task with bots cannot also propose harness changes or verify checks"}
	}
	if c == nil || c.resolve == nil || c.kind == nil || c.vibeFolder == nil {
		return nil, focusBotsNotAvailableError()
	}
	// The server's own flags for a vibe project; the folders cover the rest.
	vibe := req.stayInFolder || req.saveVersion || req.goalAfterPlan
	if !vibe {
		// Both steps, as the create itself does: the second resolves only
		// the extra folders.
		cwd, err := resolveChatFolder(ctx, req.Cwd)
		var dirs []string
		if err == nil {
			dirs, err = resolveSessionFolders(ctx, cwd.Path, req.ExtraDirs)
		}
		if err != nil {
			return nil, &focusBotError{status: folderErrorStatus(err), code: focusBotsFolder, text: "the task's folder cannot be used"}
		}
		if vibe, err = c.vibeFolder(dirs); err != nil {
			vibe = true // cannot rule it out
		}
	}
	if vibe {
		return nil, &focusBotError{status: http.StatusBadRequest, code: focusBotsInVibeProject, text: "a task with bots cannot work on a vibe project"}
	}
	if len(tpl.BotIDs()) > focuspipeline.MaxNamedBots {
		return nil, &focusBotError{status: http.StatusBadRequest, code: focusBotsTooMany, text: "the template names too many different bots"}
	}
	// Every stage the template leaves unnamed gets its built-in bot, and
	// those are checked like the named ones: their engine is the usual one.
	withDefaults, err := focuspipeline.WithDefaultBots(focuspipeline.NewFromTemplate("check", "", tpl, time.Now()))
	if errors.Is(err, focuspipeline.ErrDefaultConflict) {
		return nil, &focusBotError{status: http.StatusBadRequest, code: focusBotsDefaultConflict,
			text: "a built-in bot would review its own work: name a bot for the stages left unnamed"}
	}
	ids := withDefaults.BotIDs()
	records := make([]bots.Record, 0, len(ids))
	for _, id := range ids {
		record, err := c.resolve(id)
		if err != nil {
			return nil, focusBotUnusableError(id, err)
		}
		if field := focusBotLimitField(record); field != "" {
			return nil, &focusBotError{
				status: http.StatusBadRequest, code: focusBotNeedsLimits, bot: id, field: field,
				text: "this bot sets limits that cannot be applied yet",
			}
		}
		kind, err := c.kind(record.Tier)
		if err != nil {
			return nil, &focusBotError{
				status: http.StatusBadRequest, code: focusBotUnavailable, bot: id, reason: focusBotNoEngine,
				text: "this bot's engine is not set up",
			}
		}
		if reason := checkBotEngine(kind); reason != "" {
			return nil, &focusBotError{
				status: http.StatusBadRequest, code: focusBotUnavailable, bot: id, reason: reason,
				text: "this bot's engine cannot be used for a task",
			}
		}
		records = append(records, record)
	}
	return records, nil
}

// admitBots answers a create whose template names bots: the copies of its
// bots when it may go on, else what is wrong with the request or its bots,
// or that tasks cannot use bots now (focusBotsOn).
func (c *focusBotChecks) admitBots(ctx context.Context, tpl focuspipeline.Template, req focusCreateRequest, role string) ([]bots.Record, *focusBotError) {
	records, refused := c.check(ctx, tpl, req, role)
	if refused != nil {
		return nil, refused
	}
	if !focusBotsOn {
		return nil, focusBotsNotAvailableError()
	}
	return records, nil
}

// withTeam gives a new pipeline its bots: the built-ins its unnamed stages
// get, and the copies admitBots returned.
func withTeam(p focuspipeline.Pipeline, records []bots.Record) (focuspipeline.Pipeline, error) {
	p, err := focuspipeline.WithDefaultBots(p)
	if err != nil {
		return p, err
	}
	return focuspipeline.WithBots(p, records)
}

func focusBotsNotAvailableError() *focusBotError {
	return &focusBotError{status: http.StatusConflict, code: focusBotsNotAvailable, text: "tasks cannot use bots yet"}
}

func focusBotUnusableError(id string, err error) *focusBotError {
	out := &focusBotError{status: http.StatusBadRequest, code: focusBotUnusable, bot: id, text: "this bot cannot be used"}
	var cause *bots.Error
	if errors.As(err, &cause) {
		out.reason, out.field = string(cause.Code), cause.Field
	}
	return out
}

// focusBotLimitField is the first limit a record sets, "" when it sets
// none. A list that is set but empty means "none of them", so it is a limit
// too: this asks IsSet, never how long the list is.
func focusBotLimitField(r bots.Record) string {
	switch {
	case r.PermissionCeiling != "":
		return "permission_ceiling"
	case r.Skills.IsSet():
		return "skills"
	case r.Tools.IsSet():
		return "tools"
	case r.MCPServers.IsSet():
		return "mcp_servers"
	}
	return ""
}

// checkBotEngine says why a bot cannot run on a provider kind, "" when it
// can. antigravity-cli runs its own tools under its own settings, so a
// pipeline's permission rules would not hold there. A kind that cannot be
// told is refused too.
func checkBotEngine(kind string) string {
	if strings.TrimSpace(kind) == "" || !llm.SupportsDecisionOnly(kind) {
		return focusBotUnsupportedEngine
	}
	return ""
}

// focusVibeFolder looks for vibe projects by folder: a project's session id
// is recorded only after its pipeline opens, its folder before. dirs have
// their links resolved.
func focusVibeFolder(sessions *session.Store) func(dirs []string) (bool, error) {
	return func(dirs []string) (bool, error) {
		projects, err := easyproject.NewStore(sessions.WorkspaceDir()).List()
		if err != nil {
			return false, err
		}
		for _, p := range projects {
			folder := strings.TrimSpace(p.Folder)
			if folder == "" {
				continue
			}
			folder = resolvedDir(folder)
			for _, dir := range dirs {
				if holdsFolder(dir, folder) || holdsFolder(folder, dir) {
					return true, nil
				}
			}
		}
		return false, nil
	}
}

// holdsFolder reports whether inner is outer or below it, or may be.
func holdsFolder(outer, inner string) bool {
	parts := func(dir string) []string {
		return strings.FieldsFunc(filepath.ToSlash(filepath.Clean(dir)), func(r rune) bool { return r == '/' })
	}
	o, i := parts(outer), parts(inner)
	return len(o) <= len(i) && slices.EqualFunc(o, i[:len(o)], maySameName)
}

// maySameName compares two folder names the way a Mac's disk may: it
// ignores letter case, and it stores one accented or Korean name under more
// than one spelling, so any two names with such letters may be the same.
// Being wrong here only refuses a folder that would have been fine.
func maySameName(a, b string) bool {
	ascii := func(s string) bool {
		return !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
	}
	return strings.EqualFold(a, b) || (!ascii(a) && !ascii(b))
}
