package tools

import (
	"encoding/json"
	"strings"
)

// readOnlyActions are the actions of a multi-action tool that only read. A
// tool like "memory" saves, searches and gets through one name, so it cannot
// be marked read-only as a whole (RecoveryPolicyForTool keeps it unsafe); a
// single call can, by its action. Only actions that change nothing belong
// here.
//
// Each entry was checked against the tool's own dispatch code:
//   - memory search/get: read the memory files and the index.
//   - cron list/get/runs: read the jobs file and a job's run log (the store
//     creates its empty folder if missing; no record is written).
//   - tasks plan_get/list: read the session's tasks file.
//   - workspace list/get: stat and read the system-prompt files.
//   - session status/agents: in-memory values (the turn's session id and
//     message count; the runtime's executor list).
//   - session list/history: session.Store.ListReadOnly and GetReadOnly (the
//     index read and normalized in memory, never saved; no artifact folder
//     created or moved) and the transcript read.
//
// Left out on purpose: session runs (its own "action" also cancels a run).
var readOnlyActions = map[string]map[string]bool{
	"memory":    {"search": true, "get": true},
	"cron":      {"list": true, "get": true, "runs": true},
	"tasks":     {"plan_get": true, "list": true},
	"workspace": {"list": true, "get": true},
	"session":   {"status": true, "agents": true, "list": true, "history": true},
}

// ReadOnlyActionCall reports whether a call of the tool named name with args
// only reads: the tool is listed in readOnlyActions under its exact name
// (aliases such as memory_save are not looked through) and args is a JSON
// object whose "action" is one of its read actions, normalized the way the
// tool dispatches it. Anything else — an unknown tool, a missing, non-string
// or write action, arguments that do not parse — is false.
func ReadOnlyActionCall(name string, args json.RawMessage) bool {
	actions, ok := readOnlyActions[strings.TrimSpace(name)]
	if !ok {
		return false
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(args, &payload); err != nil || payload == nil {
		return false
	}
	raw, ok := payload["action"]
	if !ok {
		return false
	}
	var action string
	if err := json.Unmarshal(raw, &action); err != nil {
		return false
	}
	return actions[strings.ToLower(strings.TrimSpace(action))]
}
