package tools

import (
	"encoding/json"
	"testing"
)

func TestReadOnlyActionCall(t *testing.T) {
	cases := []struct {
		name string
		tool string
		args string
		want bool
	}{
		{"memory search", "memory", `{"action":"search","query":"weather"}`, true},
		{"memory get", "memory", `{"action":"get","target":"memory"}`, true},
		{"action normalized like dispatch", "memory", `{"action":" Search "}`, true},
		{"memory save", "memory", `{"action":"save","content":"x"}`, false},
		{"unknown action", "memory", `{"action":"delete"}`, false},
		{"missing action", "memory", `{"query":"x"}`, false},
		{"non-string action", "memory", `{"action":["search"]}`, false},
		{"not json", "memory", `search`, false},
		{"null", "memory", `null`, false},
		{"alias not looked through", "memory_save", `{"action":"search"}`, false},
		{"tool not in the table", "exec", `{"action":"list"}`, false},
		{"cron alias not looked through", "cron_list", `{"action":"list"}`, false},
		{"case of tool name kept", "Memory", `{"action":"search"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReadOnlyActionCall(tc.tool, json.RawMessage(tc.args)); got != tc.want {
				t.Fatalf("ReadOnlyActionCall(%q, %s) = %v, want %v", tc.tool, tc.args, got, tc.want)
			}
		})
	}
}

// bridgeReadActions and bridgeWriteActions are every action of each listed
// tool, as its own dispatch code names them: the reads must be in the table
// and nothing else may be.
var bridgeReadActions = map[string][]string{
	"memory":    {"search", "get"},
	"cron":      {"list", "get", "runs"},
	"tasks":     {"plan_get", "list"},
	"workspace": {"list", "get"},
	"session":   {"status", "agents"},
}

var bridgeWriteActions = map[string][]string{
	"memory":    {"save"},
	"cron":      {"create", "update", "delete", "run"},
	"tasks":     {"plan_set", "contract_update", "contract_approve", "add", "update", "remove", "evidence_add", "evidence_remove", "clear", "plan_propose", "plan_approve", "plan_pause", "plan_resume", "plan_abort"},
	"workspace": {"set"},
	// list and history may rewrite the session index; runs also cancels.
	"session": {"send", "spawn", "runs", "list", "history"},
}

func TestReadOnlyActionTable(t *testing.T) {
	for name, actions := range bridgeReadActions {
		for _, action := range actions {
			if !ReadOnlyActionCall(name, json.RawMessage(`{"action":"`+action+`"}`)) {
				t.Errorf("%s %s should be read-only", name, action)
			}
		}
		if len(readOnlyActions[name]) != len(actions) {
			t.Errorf("%s: table has %v, expected %v", name, readOnlyActions[name], actions)
		}
	}
	if len(readOnlyActions) != len(bridgeReadActions) {
		t.Errorf("table lists %d tools, expected %d", len(readOnlyActions), len(bridgeReadActions))
	}
	for name, actions := range bridgeWriteActions {
		for _, action := range actions {
			if ReadOnlyActionCall(name, json.RawMessage(`{"action":"`+action+`"}`)) {
				t.Errorf("%s %s must not be read-only", name, action)
			}
		}
	}
}
