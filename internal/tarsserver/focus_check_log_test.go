package tarsserver

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

type fakeCheckLogs struct {
	mu     sync.Mutex
	urls   []string
	answer func(url string, n int) focuspipeline.CheckLog
}

func (f *fakeCheckLogs) read(_ context.Context, _ string, url string) focuspipeline.CheckLog {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.urls = append(f.urls, url)
	return f.answer(url, len(f.urls))
}

func (f *fakeCheckLogs) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.urls)
}

func failingCheck(name string) focuspipeline.PRCheck {
	return focuspipeline.PRCheck{Name: name, State: focuspipeline.CheckFail, URL: "https://x.test/o/r/actions/runs/1/job/" + name}
}

func prFindings(p focuspipeline.Pipeline) []focuspipeline.PRFinding {
	var out []focuspipeline.PRFinding
	for _, c := range p.Cards {
		if c.Kind != focuspipeline.CardFinding {
			continue
		}
		var f focuspipeline.PRFinding
		_ = json.Unmarshal(c.Payload, &f)
		out = append(out, f)
	}
	return out
}

func TestFocusPRPollReadsAFailingChecksLogOnce(t *testing.T) {
	logs := &fakeCheckLogs{answer: func(string, int) focuspipeline.CheckLog {
		return focuspipeline.CheckLog{Excerpt: "--- FAIL: TestA", FailedTests: []string{"TestA"}}
	}}
	d, store, id, prober, _ := testPRDriver(t, always(foundPR(focuspipeline.PRStateOpen, failingCheck("test"))))
	d.checkLog = logs.read
	d.watchPR(id)
	waitFor(t, "repeated polls", func() bool { return prober.count() >= 5 })
	found := prFindings(pipelineOf(t, store, id))
	if len(found) != 1 || found[0].LogExcerpt != "--- FAIL: TestA" || len(found[0].FailedTests) != 1 {
		t.Fatalf("findings = %+v", found)
	}
	if n := logs.count(); n != 1 {
		t.Fatalf("log read %d times, want once", n)
	}
}

func TestFocusPRPollWaitsForARunningJobsLog(t *testing.T) {
	logs := &fakeCheckLogs{answer: func(_ string, n int) focuspipeline.CheckLog {
		if n < 3 {
			return focuspipeline.CheckLog{Pending: true}
		}
		return focuspipeline.CheckLog{Excerpt: "FAIL"}
	}}
	running := focuspipeline.PRCheck{Name: "e2e", State: focuspipeline.CheckPending}
	d, store, id, _, _ := testPRDriver(t, always(foundPR(focuspipeline.PRStateOpen, failingCheck("test"), running)))
	d.checkLog = logs.read
	d.watchPR(id)
	waitFor(t, "the finding with its log", func() bool { return findingCount(pipelineOf(t, store, id)) == 1 })
	if got := prFindings(pipelineOf(t, store, id))[0]; got.LogExcerpt != "FAIL" || logs.count() != 3 {
		t.Fatalf("finding = %+v after %d reads", got, logs.count())
	}
}

func TestFocusPRPollGivesUpOnALogWhenNothingRuns(t *testing.T) {
	logs := &fakeCheckLogs{answer: func(string, int) focuspipeline.CheckLog { return focuspipeline.CheckLog{Pending: true} }}
	checks := []focuspipeline.PRCheck{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		checks = append(checks, failingCheck(name))
	}
	d, store, id, prober, _ := testPRDriver(t, always(foundPR(focuspipeline.PRStateOpen, checks...)))
	d.checkLog = logs.read
	d.watchPR(id)
	waitFor(t, "repeated polls", func() bool { return prober.count() >= 4 })
	found := prFindings(pipelineOf(t, store, id))
	if len(found) != 6 {
		t.Fatalf("findings = %d", len(found))
	}
	reasons := map[string]int{}
	for _, f := range found {
		reasons[f.LogUnavailable]++
	}
	if reasons[focuspipeline.CheckLogFailed] != focusCheckLogsPerProbe || reasons[focuspipeline.CheckLogSkipped] != 2 {
		t.Fatalf("reasons = %v", reasons)
	}
	if n := logs.count(); n != focusCheckLogsPerProbe {
		t.Fatalf("log read %d times", n)
	}
}

func TestAttachCheckLogsWithoutAReader(t *testing.T) {
	d := &focusDriver{ctx: context.Background()}
	probe := foundPR(focuspipeline.PRStateOpen, failingCheck("test"))
	if got := d.attachCheckLogs(focuspipeline.Pipeline{Current: focuspipeline.StagePRReview}, probe, "dir", &focusPoller{}); got.Checks[0].Log != nil {
		t.Fatal("a log without a reader")
	}
}
