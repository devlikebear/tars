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
var readOnlyActions = map[string]map[string]bool{
	"memory": {"search": true, "get": true},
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
