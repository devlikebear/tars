package startup

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStateJSCallsThePageWithTheState(t *testing.T) {
	js := FailedState(ReasonTimeout, "  exit status 1: boom </script>\n").JS()
	const head, tail = "window.tarsStartup && window.tarsStartup(", ");"
	if !strings.HasPrefix(js, head) || !strings.HasSuffix(js, tail) {
		t.Fatalf("unexpected script: %s", js)
	}
	var got State
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(js, head), tail)), &got); err != nil {
		t.Fatalf("argument is not JSON: %v", err)
	}
	want := State{Phase: Failed, Reason: ReasonTimeout, Detail: "exit status 1: boom </script>"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// The detail is a tool's output: it must not be able to end a script.
	if strings.Contains(js, "</script>") {
		t.Fatalf("script carries a raw closing tag: %s", js)
	}
}

func TestStateJSLeavesOutEmptyFields(t *testing.T) {
	if got, want := (State{Phase: Starting}).JS(), `window.tarsStartup && window.tarsStartup({"phase":"starting"});`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestFailedStateKeepsTheEndOfALongDetail(t *testing.T) {
	long := strings.Repeat("가", maxDetail) + "the end"
	got := FailedState(ReasonStartFailed, long)
	if len(got.Detail) > maxDetail {
		t.Fatalf("detail is %d bytes, over %d", len(got.Detail), maxDetail)
	}
	if !strings.HasSuffix(got.Detail, "the end") {
		t.Fatalf("detail lost its end: %q", got.Detail[len(got.Detail)-20:])
	}
	if strings.ContainsRune(got.Detail, '�') {
		t.Fatal("detail was cut inside a character")
	}
}

func TestParse(t *testing.T) {
	cases := map[string]Action{
		"tars:startup:state": AskState,
		"tars:startup:retry": Retry,
	}
	for message, want := range cases {
		if got, ok := Parse(message); !ok || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", message, got, ok, want)
		}
	}
	for _, message := range []string{"", "tars:startup:", "tars:startup:retry ", "tars:open-external:https://example.com", "wails:x"} {
		if _, ok := Parse(message); ok {
			t.Errorf("Parse(%q) accepted", message)
		}
	}
}
