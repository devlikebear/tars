//go:build !windows

package easyproject

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// The console e2e server runs frontend/console/e2e/fake-preview.sh as every
// easy project's development server. These tests run that stand-in through
// the real runner and check it never outlives what started it: a leftover
// one keeps serving after the run, and they piled up by the hundred.

// standIn answers the stand-in's path and a folder its pid files go to, with
// the test's home and git config kept away from the person's.
func standIn(t *testing.T) (path, pidDir string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	path, err := filepath.Abs(filepath.Join("..", "..", "frontend", "console", "e2e", "fake-preview.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !isFile(path) {
		t.Skipf("no stand-in at %s", path)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	pidDir = filepath.Join(t.TempDir(), "pids")
	t.Setenv("TARS_E2E_PREVIEW_PIDS", pidDir)
	return path, pidDir
}

// standInPID waits for the one stand-in's pid file.
func standInPID(t *testing.T, pidDir string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		entries, _ := os.ReadDir(pidDir)
		if len(entries) == 1 {
			pid, err := strconv.Atoi(entries[0].Name())
			if err != nil {
				t.Fatalf("pid file %q", entries[0].Name())
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("pid files = %d, want 1", len(entries))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// waitGone fails unless pid exits within limit.
func waitGone(t *testing.T, pid int, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("stand-in %d still runs after %s", pid, limit)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestStandInPreviewStopsWithThePreview(t *testing.T) {
	path, pidDir := standIn(t)
	ps := &Previews{Runner: ScriptPreviewRunner{Path: path}, LogDir: t.TempDir()}
	defer ps.Close()

	ps.Start(testProjectID, t.TempDir())
	running := waitPreview(t, ps, testProjectID, PreviewRunning)
	pid := standInPID(t, pidDir)

	ps.Stop(testProjectID)
	waitGone(t, pid, 5*time.Second)
	if _, err := (&http.Client{Timeout: time.Second}).Get(running.URL); err == nil {
		t.Fatal("the stopped stand-in still answers")
	}
	if entries, _ := os.ReadDir(pidDir); len(entries) != 0 {
		t.Fatalf("pid files left: %d", len(entries))
	}
}

func TestStandInPreviewExitsWhenItsServerIsKilled(t *testing.T) {
	path, pidDir := standIn(t)
	port, err := FreeLoopbackPort()
	if err != nil {
		t.Fatal(err)
	}
	server := exec.Command(os.Args[0], "-test.run=^$", strconv.Itoa(port)) // #nosec G204 -- the test binary
	server.Env = append(os.Environ(), previewHelperEnv+"=standin", standInPathEnv+"="+path)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	pid := standInPID(t, pidDir)
	if !processAlive(pid) {
		t.Fatal("the stand-in did not start")
	}

	// SIGKILL: the server stops nothing on its way out.
	_ = server.Process.Kill()
	_ = server.Wait()
	waitGone(t, pid, 5*time.Second)
}
