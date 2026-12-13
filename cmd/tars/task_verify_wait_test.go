package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

func TestVerifyWaitText(t *testing.T) {
	for _, tc := range []struct {
		w    *focuspipeline.VerifyWait
		want string
	}{
		{nil, ""},
		{&focuspipeline.VerifyWait{}, "next"},
		{&focuspipeline.VerifyWait{Behind: 2}, "2 ahead"},
		{&focuspipeline.VerifyWait{Outside: true, OutsidePID: 4321}, "another e2e run, pid 4321"},
		{&focuspipeline.VerifyWait{Outside: true}, "another e2e run"},
	} {
		if got := verifyWaitText(tc.w); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.w, got, tc.want)
		}
	}
	since := time.Date(2026, 12, 13, 12, 30, 5, 0, time.UTC)
	if got := verifyWaitLine(&focuspipeline.VerifyWait{Since: since, Behind: 1}, time.UTC); got != "waiting to verify since 12:30:05 (1 ahead)" {
		t.Fatalf("line = %q", got)
	}
	if verifyWaitLine(nil, time.UTC) != "" {
		t.Fatal("a line for no wait")
	}
}

func TestTaskStatusPrintsAVerificationWait(t *testing.T) {
	p := watchPipeline("w1", focuspipeline.StageBuild, focuspipeline.StatusActive)
	var out bytes.Buffer
	writeTaskFacts(&out, taskFactsOf(p, "", nil, false), false)
	if strings.Contains(out.String(), "verify:") {
		t.Fatalf("a task that waits for nothing printed a wait:\n%s", out.String())
	}
	p.VerifyWaiting = &focuspipeline.VerifyWait{Since: time.Now(), Behind: 2}
	f := taskFactsOf(p, "", nil, false)
	out.Reset()
	writeTaskFacts(&out, f, false)
	if !strings.Contains(out.String(), "verify: waiting to verify since ") || !strings.Contains(out.String(), "(2 ahead)") {
		t.Fatalf("status:\n%s", out.String())
	}
	raw, _ := json.Marshal(f)
	if !strings.Contains(string(raw), `"verify_waiting":{"since":`) {
		t.Fatalf("json = %s", raw)
	}
}

func TestTaskWatchShowsAVerificationWait(t *testing.T) {
	p := watchPipeline("w1", focuspipeline.StageReview, focuspipeline.StatusActive)
	before := taskWatchLineOf(p, "")
	if strings.Contains(taskWatchText(before), "verify=") {
		t.Fatalf("line = %q", taskWatchText(before))
	}
	p.VerifyWaiting = &focuspipeline.VerifyWait{Since: time.Now(), Outside: true, OutsidePID: 77}
	after := taskWatchLineOf(p, "")
	if !strings.Contains(taskWatchText(after), "verify=waiting(another e2e run, pid 77)") {
		t.Fatalf("line = %q", taskWatchText(after))
	}
	if got := diffTaskWatch([]taskWatchLine{before}, []taskWatchLine{after}); len(got) != 1 {
		t.Fatalf("the wait starting is not a change: %+v", got)
	}
	// The list's shorter line says it too.
	line := watchLineFromList(taskWatchListItem{SessionID: "w1", VerifyWaiting: &focuspipeline.VerifyWait{Behind: 0}})
	if line.VerifyWait != "next" {
		t.Fatalf("list line = %+v", line)
	}
}
