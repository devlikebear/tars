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
		{"other tool", "cron", `{"action":"list"}`, false},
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
