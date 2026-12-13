package serverauth

import (
	"net/http"
	"strings"
)

// EndpointAccess describes the minimum browser-session role needed for an API
// endpoint. Unknown endpoints default to admin so the remote user surface is
// fail-closed as new routes are added.
type EndpointAccess string

const (
	EndpointAccessPublic EndpointAccess = "public"
	EndpointAccessUser   EndpointAccess = "user"
	EndpointAccessAdmin  EndpointAccess = "admin"
	// EndpointAccessFocus marks a rule in focusEndpointRules.
	EndpointAccessFocus EndpointAccess = "focus"
)

// EndpointPolicyRule is the remote browser allowlist skeleton. It is not wired
// into middleware yet; PR1b will use this table when cookie auth lands.
type EndpointPolicyRule struct {
	Methods []string
	Pattern string
	Access  EndpointAccess
	Note    string
}

var defaultEndpointPolicyRules = []EndpointPolicyRule{
	publicRule([]string{http.MethodGet}, "/v1/healthz", "health probe"),
	publicRule([]string{http.MethodGet}, "/v1/setup/status", "setup status probe"),

	userRule([]string{http.MethodGet}, "/v1/status", "status summary"),
	userRule([]string{http.MethodGet}, "/v1/auth/whoami", "browser auth status"),
	userRule([]string{http.MethodPost}, "/v1/auth/logout", "browser logout"),
	userRule([]string{http.MethodPatch}, "/v1/auth/users/user/password", "user password change"),
	userRule([]string{http.MethodGet}, "/v1/providers", "provider metadata"),
	userRule([]string{http.MethodGet}, "/v1/models", "model metadata"),

	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/chat", "chat stream"),
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/chat/*", "chat helpers"),
	userRule([]string{http.MethodGet}, "/v1/sessions", "session public alias"),
	userRule([]string{http.MethodGet, http.MethodPatch}, "/v1/sessions/:id", "session public alias"),
	userRule([]string{http.MethodGet}, "/v1/sessions/:id/history", "session public alias history"),
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/admin/sessions", "console session list/create"),
	userRule([]string{http.MethodGet, http.MethodPatch, http.MethodDelete}, "/v1/admin/sessions/:id", "console session metadata"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/history", "console session history"),
	userRule([]string{http.MethodPost}, "/v1/admin/sessions/:id/fork", "console session fork"),
	userRule([]string{http.MethodPost}, "/v1/admin/sessions/:id/compact", "manual session compaction"),
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/admin/sessions/:id/tasks", "session task workflow"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/plans/archive", "session plan archive"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/config", "session config read"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/effective-config", "effective session config read"),
	userRule([]string{http.MethodGet, http.MethodPut}, "/v1/admin/sessions/:id/cwd", "active cwd switch among eligible directories"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/local-skills", "session-local skill listing"),
	userRule([]string{http.MethodPost}, "/v1/admin/sessions/:id/local-skills/promote", "promote session-local skills to workspace"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/workdirs", "eligible workdir read"),
	userRule([]string{http.MethodGet, http.MethodPut}, "/v1/admin/sessions/:id/prompt", "session prompt override"),
	userRule([]string{http.MethodGet}, "/v1/admin/sessions/:id/automation-consent", "automation consent read"),
	userRule([]string{http.MethodGet, http.MethodPatch}, "/v1/admin/sessions/:id/style", "session style control"),
	userRule([]string{http.MethodGet}, "/v1/admin/tasks", "global plan list"),
	// Focus mode (#1068). Creating a pipeline in a folder is admin-only in
	// the handler, as a new chat in a folder is.
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/focus/pipelines", "focus pipeline list/create"),
	userRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id", "focus pipeline read"),
	userRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/memory", "focus pipeline first-turn memory read"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/gates/:gate", "focus gate action"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/cards/:card", "focus card state"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/advance", "focus manual stage pass"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/stop", "focus pipeline stop"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/resume", "focus pipeline resume"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/cleanup", "focus pipeline worktree cleanup"),
	// Archiving and deleting a task with what it left (worktree, branches,
	// artifacts) is admin-only in the handler, and never a phone's.
	userRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/cleanup-plan", "focus task archive/delete plan"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/archive", "focus task archive"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/unarchive", "focus task restore"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/delete", "focus task delete"),
	// Goal mode: turning it on is admin-only in the handler (it hands every
	// gate and tool permission to the server); anyone at the console may
	// turn it off.
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/goal", "focus goal mode"),
	userRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/critical", "focus critical stop answer"),
	// The task queue (focus-first phase 6); changing it is admin-only in
	// the handler, as creating a task is.
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/focus/queue", "focus task queue list/add"),
	userRule([]string{http.MethodPatch, http.MethodDelete}, "/v1/focus/queue/:id", "focus queued task move/cancel"),
	userRule([]string{http.MethodPost}, "/v1/focus/queue/:id/start", "focus queued task start now"),
	userRule([]string{http.MethodGet}, "/v1/focus/templates", "focus template list"),
	userRule([]string{http.MethodGet}, "/v1/focus/engines", "registered engines and role defaults"),
	// Focus chats: creating one in a folder is admin-only in the handler.
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/focus/chats", "focus chat list/create"),
	userRule([]string{http.MethodGet, http.MethodPatch, http.MethodDelete}, "/v1/focus/chats/:id", "focus chat read/rename/archive/edit/delete"),
	userRule([]string{http.MethodPost}, "/v1/focus/chats/:id/seen", "focus chat seen"),
	userRule([]string{http.MethodGet}, "/v1/focus/chats/:id/history", "focus chat transcript"),
	userRule([]string{http.MethodPost}, "/v1/focus/chats/:id/draft-task", "focus chat task draft"),
	userRule([]string{http.MethodGet}, "/v1/focus/folders", "folders registered for phones"),
	// The board input (focus.main_enabled): whether it shows, and the
	// registered folders a draft may name. Creating a task from it
	// (POST /v1/focus/board/tasks) stays admin, as creating one is.
	userRule([]string{http.MethodGet}, "/v1/focus/board", "focus board input state"),
	userRule([]string{http.MethodGet}, "/v1/focus/readiness", "whether a focus task can run here end to end"),
	userRule([]string{http.MethodGet}, "/v1/focus/events", "which focus pipeline changed, as it changes"),
	userRule([]string{http.MethodGet}, "/v1/focus/release-train", "focus release train read"),
	userRule([]string{http.MethodGet}, "/v1/admin/plans/archive", "plan archive"),
	// Vibe mode's Start screen. The sign-in window also needs someone at
	// this computer (the handler checks), so it must never join
	// focusEndpointRules below.
	userRule([]string{http.MethodGet}, "/v1/easy/readiness", "what this computer still needs"),
	userRule([]string{http.MethodPost}, "/v1/easy/sign-in-window", "open Claude Code's sign-in at the desk"),

	userRule(nil, "/v1/memory/assets", "memory assets"),
	userRule(nil, "/v1/memory/file", "memory file"),
	userRule(nil, "/v1/memory/search", "memory search"),
	userRule(nil, "/v1/memory/prefetch", "memory prefetch"),
	userRule(nil, "/v1/memory/inbox", "memory inbox"),
	userRule(nil, "/v1/memory/inbox/review", "memory inbox review"),
	userRule([]string{http.MethodGet, http.MethodPost}, "/v1/initiative/memory/answer", "initiative confirm_memory answer"),
	userRule(nil, "/v1/workspace/sysprompt/files", "workspace sysprompt files"),
	userRule(nil, "/v1/workspace/sysprompt/file", "workspace sysprompt file"),
	userRule([]string{http.MethodGet}, "/v1/admin/sysprompt/preview", "sysprompt read-only preview"),

	userRule([]string{http.MethodGet}, "/v1/usage/summary", "usage summary"),
	userRule([]string{http.MethodGet}, "/v1/usage/limits", "usage limits"),
	userRule([]string{http.MethodGet}, "/v1/admin/usage/today", "usage today"),
	userRule([]string{http.MethodGet}, "/v1/admin/analytics", "analytics summary"),
	userRule([]string{http.MethodGet}, "/v1/events/stream", "event stream"),
	userRule([]string{http.MethodGet}, "/v1/events/history", "event history"),
	userRule([]string{http.MethodPost}, "/v1/events/read", "event read cursor"),

	userRule([]string{http.MethodGet}, "/v1/skills", "installed skills read"),
	userRule([]string{http.MethodGet}, "/v1/skills/*", "skill detail read"),
	userRule([]string{http.MethodGet}, "/v1/plugins", "installed plugins read"),
	userRule([]string{http.MethodGet}, "/v1/mcp/servers", "mcp server read"),
	userRule([]string{http.MethodGet}, "/v1/mcp/tools", "mcp tool read"),
	userRule([]string{http.MethodGet}, "/v1/hub/registry", "skill hub registry read"),
	userRule([]string{http.MethodGet}, "/v1/hub/installed", "skill hub installed read"),
	userRule([]string{http.MethodGet}, "/v1/hub/skill-content", "skill hub content read"),

	userRule([]string{http.MethodGet}, "/v1/agentruntime/agents", "agent runtime agents read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/runs", "agent runtime run list"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/runs/:id", "agent runtime run read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/runs/:id/events", "agent runtime run event stream"),
	userRule([]string{http.MethodGet}, "/v1/agent/agents", "legacy agent runtime agents read"),
	userRule([]string{http.MethodGet}, "/v1/agent/runs", "legacy agent runtime run list"),
	userRule([]string{http.MethodGet}, "/v1/agent/runs/:id", "legacy agent runtime run read"),
	userRule([]string{http.MethodGet}, "/v1/agent/runs/:id/events", "legacy agent runtime run event stream"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/subagents", "subagent read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/subagents/:name", "subagent read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/status", "agent runtime status read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/reports/summary", "agent runtime report read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/reports/runs", "agent runtime report read"),
	userRule([]string{http.MethodGet}, "/v1/agentruntime/reports/channels", "agent runtime report read"),

	userRule([]string{http.MethodPost}, "/v1/compact", "manual compaction"),
	userRule([]string{http.MethodGet, http.MethodPost, http.MethodPatch}, "/v1/workspace/files", "workspace-scoped file access"),
	userRule([]string{http.MethodGet, http.MethodPost, http.MethodPatch}, "/v1/workspace/files/*", "workspace-scoped file access"),
}

// focusEndpointRules is everything a paired mobile device (RoleFocus) may
// call (docs/decisions/mobile-remote.md §4). It is a table of its own, not an
// access level in defaultEndpointPolicyRules, so adding a user route never
// widens what a phone can do. Handlers keep their own checks on top: creating
// a pipeline and turning goal mode on still need the admin role there.
var focusEndpointRules = []EndpointPolicyRule{
	publicRule([]string{http.MethodGet}, "/v1/healthz", "health probe"),
	focusRule([]string{http.MethodGet}, "/v1/auth/whoami", "device auth status"),
	focusRule([]string{http.MethodGet, http.MethodPost}, "/v1/focus/pipelines", "focus pipeline list/create"),
	focusRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id", "focus pipeline read"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/gates/:gate", "focus gate action"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/cards/:card", "focus card state"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/findings", "focus developer finding"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/advance", "focus manual stage pass"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/stop", "focus pipeline stop"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/resume", "focus pipeline resume"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/cleanup", "focus pipeline worktree cleanup"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/qa", "focus Q&A"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/goal", "focus goal mode"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/plan", "focus plan edit"),
	// Focus-first phase 2 (W10): a phone answers a critical stop, sends an
	// instruction while a turn runs, and takes a decision back. Each names
	// its pipeline in the path, and the handler loads that pipeline first;
	// the answer is recorded as the phone's (focusAnswerSource).
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/critical", "focus critical stop answer"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/instruct", "focus instruction while a turn runs"),
	focusRule([]string{http.MethodPost}, "/v1/focus/pipelines/:id/cards/:card/reopen", "focus decision taken back"),
	// What the pipeline screen reads besides the pipeline, scoped by the
	// pipeline in the path (internal/apihandlers/focus_reads.go): never the
	// /v1/admin/sessions routes the desktop console reads them from.
	focusRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/session", "focus pipeline session read"),
	focusRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/history", "focus pipeline transcript read"),
	focusRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/checkpoints", "focus pipeline checkpoint list"),
	focusRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/checkpoints/:turn/diff", "focus pipeline turn diff"),
	// Only the development memories this pipeline recorded as memory_used.
	focusRule([]string{http.MethodGet}, "/v1/focus/pipelines/:id/memory", "focus pipeline first-turn memory read"),
	focusRule([]string{http.MethodGet}, "/v1/focus/templates", "focus template list"),
	focusRule([]string{http.MethodGet}, "/v1/focus/folders", "folders registered for phones"),
	focusRule([]string{http.MethodGet}, "/v1/focus/readiness", "whether a focus task can run here end to end"),
	// Session ids only, of pipelines the phone can list anyway
	// (internal/tarsserver/focus_events.go) — not /v1/events/stream.
	focusRule([]string{http.MethodGet}, "/v1/focus/events", "which focus pipeline or chat changed, as it changes"),
	// Focus chats (docs/plans/focus-chat, C7): every chat, never DELETE. A
	// phone creates one only in a registered folder and never with a tier
	// (the handler checks). Its turns go through the chat routes below,
	// held to focus sessions by focusDeviceScope.
	focusRule([]string{http.MethodGet, http.MethodPost}, "/v1/focus/chats", "focus chat list/create"),
	focusRule([]string{http.MethodGet, http.MethodPatch}, "/v1/focus/chats/:id", "focus chat read, rename, archive, edit"),
	focusRule([]string{http.MethodPost}, "/v1/focus/chats/:id/seen", "focus chat seen"),
	focusRule([]string{http.MethodGet}, "/v1/focus/chats/:id/history", "focus chat transcript"),
	focusRule([]string{http.MethodPost}, "/v1/focus/chats/:id/draft-task", "focus chat task draft"),
	// The device's one chat session for a plain question outside a focus
	// task (docs/decisions/mobile-remote.md §8). Neither route takes a
	// session id — the handler resolves "my session" from the device id on
	// the request (internal/apihandlers/remote_chat.go).
	focusRule([]string{http.MethodPost}, "/v1/remote/chat/session", "device chat session ensure"),
	focusRule([]string{http.MethodGet}, "/v1/remote/chat/history", "device chat session history"),
	// Vibe (easy) mode from the phone (docs/plans/vibe-mode-redesign unit 6).
	// Every id here names a record in the easy project store, never a
	// session or a folder, and creating one takes only an idea: the server
	// picks the folder (internal/tarsserver/easy_projects.go). An easy
	// project's pipeline is a focus pipeline, so its plan gate, the leader's
	// questions, its transcript and its turn feed are the focus routes above
	// and below. Not here on purpose: DELETE /v1/easy/projects/:id (moves a
	// folder on the desk) and DELETE /v1/easy/projects/:id/preview (the
	// phone starts a preview and the 10-minute idle sweep ends it).
	focusRule([]string{http.MethodGet}, "/v1/easy/readiness", "whether this desk can make a vibe project"),
	focusRule([]string{http.MethodGet, http.MethodPost}, "/v1/easy/projects", "vibe project list/create"),
	focusRule([]string{http.MethodGet, http.MethodPatch}, "/v1/easy/projects/:id", "vibe project read, rename, archive"),
	focusRule([]string{http.MethodPost}, "/v1/easy/projects/:id/changes", "vibe project change"),
	focusRule([]string{http.MethodGet}, "/v1/easy/projects/:id/versions", "vibe project versions"),
	focusRule([]string{http.MethodPost}, "/v1/easy/projects/:id/versions/:commit/restore", "vibe project going back"),
	// The running app on the phone (unit 7, docs/decisions/vibe-phone-preview.md):
	// start and read the preview, and get a one-use ticket into the preview
	// relay, which serves the app on its own origin. The phone never gets
	// the app's loopback address.
	focusRule([]string{http.MethodGet, http.MethodPost}, "/v1/easy/projects/:id/preview", "vibe project preview start and status"),
	focusRule([]string{http.MethodPost}, "/v1/easy/projects/:id/preview/ticket", "vibe project preview relay ticket"),
	// The routes below name a session. Their handlers let a phone reach only
	// focus pipeline sessions, or (§8) the device's own chat session
	// (internal/tarsserver/focus_device_scope.go).
	focusRule([]string{http.MethodPost}, "/v1/chat", "chat turn in a focus pipeline or device chat session"),
	focusRule([]string{http.MethodGet}, "/v1/chat/stream", "turn feed of a focus session"),
	focusRule([]string{http.MethodPost}, "/v1/chat/cancel", "cancel a focus session's turn"),
	focusRule([]string{http.MethodPost}, "/v1/chat/permissions/:id", "answer a focus turn's permission question"),
	focusRule([]string{http.MethodGet}, "/v1/chat/activity", "running turns and questions of focus sessions"),
	focusRule([]string{http.MethodPost}, "/v1/ops/approvals/:id/approve", "approve a focus session's queued tool call"),
	focusRule([]string{http.MethodPost}, "/v1/ops/approvals/:id/reject", "reject a focus session's queued tool call"),
}

func publicRule(methods []string, pattern, note string) EndpointPolicyRule {
	return EndpointPolicyRule{Methods: methods, Pattern: pattern, Access: EndpointAccessPublic, Note: note}
}

func userRule(methods []string, pattern, note string) EndpointPolicyRule {
	return EndpointPolicyRule{Methods: methods, Pattern: pattern, Access: EndpointAccessUser, Note: note}
}

func focusRule(methods []string, pattern, note string) EndpointPolicyRule {
	return EndpointPolicyRule{Methods: methods, Pattern: pattern, Access: EndpointAccessFocus, Note: note}
}

func ResolveEndpointAccess(method, path string) EndpointAccess {
	method = normalizeEndpointMethod(method)
	path = normalizeEndpointPath(path)
	for _, rule := range defaultEndpointPolicyRules {
		if endpointMethodsMatch(method, rule.Methods) && endpointPatternMatches(rule.Pattern, path) {
			return rule.Access
		}
	}
	return EndpointAccessAdmin
}

func EndpointAllowsRole(method, path, role string) bool {
	switch strings.TrimSpace(strings.ToLower(role)) {
	case RoleAdmin:
		return true
	case RoleUser:
		access := ResolveEndpointAccess(method, path)
		return access == EndpointAccessUser || access == EndpointAccessPublic
	case RoleFocus:
		return focusEndpointAllows(method, path)
	case "":
		return ResolveEndpointAccess(method, path) == EndpointAccessPublic
	default:
		return false
	}
}

// focusEndpointAllows reports whether a paired device may call method path.
func focusEndpointAllows(method, path string) bool {
	method = normalizeEndpointMethod(method)
	path = normalizeEndpointPath(path)
	for _, rule := range focusEndpointRules {
		if endpointMethodsMatch(method, rule.Methods) && endpointPatternMatches(rule.Pattern, path) {
			return true
		}
	}
	return false
}

func endpointMethodsMatch(method string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, candidate := range allowed {
		normalized := normalizeEndpointMethod(candidate)
		if normalized == method {
			return true
		}
		if method == http.MethodHead && normalized == http.MethodGet {
			return true
		}
	}
	return false
}

func endpointPatternMatches(pattern, path string) bool {
	pattern = normalizeEndpointPath(pattern)
	path = normalizeEndpointPath(path)
	if strings.HasSuffix(pattern, "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return prefix != "" && strings.HasPrefix(path, prefix)
	}
	if strings.Contains(pattern, ":") {
		return endpointSegmentPatternMatches(pattern, path)
	}
	return path == pattern
}

func endpointSegmentPatternMatches(pattern, path string) bool {
	patternParts := strings.Split(strings.Trim(pattern, "/"), "/")
	pathParts := strings.Split(strings.Trim(path, "/"), "/")
	if len(patternParts) != len(pathParts) {
		return false
	}
	for idx, patternPart := range patternParts {
		if strings.HasPrefix(patternPart, ":") {
			if pathParts[idx] == "" {
				return false
			}
			continue
		}
		if patternPart != pathParts[idx] {
			return false
		}
	}
	return true
}

func normalizeEndpointMethod(method string) string {
	trimmed := strings.TrimSpace(method)
	if trimmed == "" {
		return http.MethodGet
	}
	return strings.ToUpper(trimmed)
}

func normalizeEndpointPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "/"
	}
	if idx := strings.Index(trimmed, "?"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return trimmed
}
