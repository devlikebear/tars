package procscope

import (
	"reflect"
	"testing"
)

func TestAdmittedNeedsALiveMemberAncestor(t *testing.T) {
	table := map[int]proc{
		100: {pid: 100, ppid: 1, pgid: 100, start: "a"},   // member
		200: {pid: 200, ppid: 100, pgid: 200, start: "b"}, // its child
		300: {pid: 300, ppid: 200, pgid: 300, start: "c"}, // grandchild
		400: {pid: 400, ppid: 1, pgid: 400, start: "d"},   // a user's process
		500: {pid: 500, ppid: 400, pgid: 500, start: "e"}, // and its child
		600: {pid: 600, ppid: 700, pgid: 600, start: "f"}, // parent not running
		800: {pid: 800, ppid: 900, pgid: 800, start: "g"}, // reused parent pid
		900: {pid: 900, ppid: 1, pgid: 900, start: "new"},
		950: {pid: 950, ppid: 960, pgid: 950, start: "h"}, // parent added gone
		960: {pid: 960, ppid: 1, pgid: 960, start: "i"},
	}
	members := map[int]string{100: "a", 700: "x", 900: "old", 960: ""}
	cases := []struct {
		pid       int
		protected map[int]bool
		want      bool
	}{
		{pid: 200, want: true},
		{pid: 300, want: true},
		{pid: 500, want: false},
		{pid: 400, want: false},
		{pid: 600, want: false},
		{pid: 800, want: false},
		{pid: 950, want: false},
		{pid: 999, want: false}, // not running
		{pid: 1, want: false},
		{pid: 200, protected: map[int]bool{200: true}, want: false},
	}
	for _, tc := range cases {
		if got := admitted(members, table, tc.protected, tc.pid); got != tc.want {
			t.Errorf("admitted(%d) = %v, want %v", tc.pid, got, tc.want)
		}
	}
	// A loop in the table ends.
	loop := map[int]proc{10: {pid: 10, ppid: 11}, 11: {pid: 11, ppid: 10}}
	if admitted(map[int]string{}, loop, nil, 10) {
		t.Fatal("a parent loop was admitted")
	}
}

func TestPrefixArgvPicksTheShellClaudeCodeWould(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(k string) string { return values[k] }
	}
	all := func(string) bool { return true }
	only := func(paths ...string) func(string) bool {
		return func(p string) bool {
			for _, want := range paths {
				if p == want {
					return true
				}
			}
			return false
		}
	}
	cases := []struct {
		name   string
		env    map[string]string
		exists func(string) bool
		want   string
	}{
		{"claude shell first", map[string]string{"CLAUDE_CODE_SHELL": "/opt/bin/bash", "SHELL": "/bin/zsh"}, all, "/opt/bin/bash"},
		{"SHELL zsh", map[string]string{"SHELL": "/usr/local/bin/zsh"}, all, "/usr/local/bin/zsh"},
		{"SHELL fish is skipped", map[string]string{"SHELL": "/usr/local/bin/fish"}, all, "/bin/zsh"},
		{"relative SHELL is skipped", map[string]string{"SHELL": "zsh"}, only("/bin/bash"), "/bin/bash"},
		{"missing SHELL file", map[string]string{"SHELL": "/nowhere/zsh"}, only("/bin/sh"), "/bin/sh"},
		{"nothing exists", nil, only(), "/bin/sh"},
	}
	for _, tc := range cases {
		got := prefixArgv([]string{"echo hi"}, env(tc.env), tc.exists)
		want := []string{tc.want, "-c", "echo hi"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", tc.name, got, want)
		}
	}
	if got := prefixArgv([]string{"/bin/echo", "a"}, env(nil), all); !reflect.DeepEqual(got, []string{"/bin/echo", "a"}) {
		t.Errorf("program and arguments: %v", got)
	}
}
