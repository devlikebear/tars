//go:build !windows

package tarsserver

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// A focus verify command that backgrounds a child (an e2e server started by
// `make console-e2e`, say) leaves nothing running once the verification run
// ends: the next task's verification must not find its ports taken.
func TestFocusVerificationStopsBackgroundChildren(t *testing.T) {
	isolateGitEnv(t)
	d, _, store, id := testFocusDriver(t, func(int, string) string { return focusReport("all done", true) }, &fakeVerifier{result: passAll})
	d.verify = focusVerifyCommand(store)
	pidFile := filepath.Join(t.TempDir(), "pid")
	command := "sleep 300 >/dev/null 2>&1 & echo $! > " + strconv.Quote(pidFile)
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.Plan.Verify = []string{command}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveTasks(id, session.SessionTasks{
		Contract: &session.TaskContract{Goal: "goal", Status: session.ContractStatusApproved, VerificationCommands: []string{command}},
		Tasks:    []session.Task{{ID: "1", Title: "t1", Status: "pending"}},
	}); err != nil {
		t.Fatal(err)
	}

	d.start(id, sendTurn("Plan approved. Start the build stage with task 1."), "")
	waitDriverIdle(t, d, id)

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("verify command never ran: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 {
		t.Fatalf("pid file = %q", raw)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		t.Fatalf("background child %d of a verify command outlived the verification", pid)
	}
	if p := pipelineOf(t, store, id); p.Current != focuspipeline.StagePR {
		t.Fatalf("verification did not pass: current = %s", p.Current)
	}
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
