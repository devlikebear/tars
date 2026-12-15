package machinelock

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func lockDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), DirName)
}

func fast(alive func(int) bool, pid int) Options {
	return Options{Poll: 5 * time.Millisecond, Alive: alive, PID: pid}
}

func allAlive(int) bool { return true }

func TestAcquireAndRelease(t *testing.T) {
	dir := lockDir(t)
	l, err := Acquire(context.Background(), dir, "tok-a", fast(allAlive, 101))
	if err != nil {
		t.Fatal(err)
	}
	owner, ok := ReadOwner(dir)
	if !ok || owner.PID != 101 || owner.Token != "tok-a" || owner.Started.IsZero() {
		t.Fatalf("owner = %+v ok=%v", owner, ok)
	}
	if l.Reentrant() || l.Token() != "tok-a" {
		t.Fatalf("lock = %+v", l)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("lock folder left: %v", err)
	}
}

func TestAcquireWaitsThenGets(t *testing.T) {
	dir := lockDir(t)
	first, err := Acquire(context.Background(), dir, "tok-a", fast(allAlive, 101))
	if err != nil {
		t.Fatal(err)
	}
	waited := make(chan Owner, 4)
	got := make(chan *Lock, 1)
	go func() {
		opt := fast(allAlive, 202)
		opt.OnWait = func(o Owner) { waited <- o }
		l, err := Acquire(context.Background(), dir, "tok-b", opt)
		if err != nil {
			t.Error(err)
		}
		got <- l
	}()
	select {
	case o := <-waited:
		if o.PID != 101 {
			t.Fatalf("waited for %+v", o)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("never reported a wait")
	}
	select {
	case <-got:
		t.Fatal("second acquire did not wait")
	case <-time.After(30 * time.Millisecond):
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	select {
	case l := <-got:
		if owner, _ := ReadOwner(dir); owner.Token != "tok-b" {
			t.Fatalf("owner after handover = %+v", owner)
		}
		_ = l.Release()
	case <-time.After(2 * time.Second):
		t.Fatal("second acquire never got the lock")
	}
	if len(waited) != 0 {
		t.Fatalf("OnWait called again for the same holder")
	}
}

func TestAcquireTakesOverStaleLock(t *testing.T) {
	dir := lockDir(t)
	if _, err := Acquire(context.Background(), dir, "dead", fast(allAlive, 999)); err != nil {
		t.Fatal(err)
	}
	alive := func(pid int) bool { return pid != 999 }
	l, err := Acquire(context.Background(), dir, "tok-b", fast(alive, 202))
	if err != nil {
		t.Fatal(err)
	}
	if owner, _ := ReadOwner(dir); owner.Token != "tok-b" || owner.PID != 202 {
		t.Fatalf("owner = %+v", owner)
	}
	matches, _ := filepath.Glob(dir + ".stale-*")
	if len(matches) != 0 {
		t.Fatalf("stale folder left: %v", matches)
	}
	_ = l.Release()
}

func TestAcquireTakesOverAbandonedUnnamedFolder(t *testing.T) {
	dir := lockDir(t)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	opt := fast(allAlive, 202)
	opt.Now = func() time.Time { return time.Now().Add(time.Minute) }
	l, err := Acquire(context.Background(), dir, "tok-b", opt)
	if err != nil {
		t.Fatal(err)
	}
	if owner, _ := ReadOwner(dir); owner.Token != "tok-b" {
		t.Fatalf("owner = %+v", owner)
	}
	_ = l.Release()
}

func TestAcquireSameTokenPassesThrough(t *testing.T) {
	dir := lockDir(t)
	parent, err := Acquire(context.Background(), dir, "tok-a", fast(allAlive, 101))
	if err != nil {
		t.Fatal(err)
	}
	child, err := Acquire(context.Background(), dir, "tok-a", fast(allAlive, 303))
	if err != nil {
		t.Fatal(err)
	}
	if !child.Reentrant() {
		t.Fatal("child should pass through")
	}
	if err := child.Release(); err != nil {
		t.Fatal(err)
	}
	if owner, ok := ReadOwner(dir); !ok || owner.PID != 101 {
		t.Fatalf("pass-through release removed the parent's lock: %+v %v", owner, ok)
	}
	_ = parent.Release()
}

func TestAcquireStopsOnCancel(t *testing.T) {
	dir := lockDir(t)
	held, err := Acquire(context.Background(), dir, "tok-a", fast(allAlive, 101))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := Acquire(ctx, dir, "tok-b", fast(allAlive, 202))
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not end the wait")
	}
	if owner, _ := ReadOwner(dir); owner.Token != "tok-a" {
		t.Fatalf("a cancelled wait touched the lock: %+v", owner)
	}
	_ = held.Release()
}

func TestReleaseLeavesAnotherHoldersLock(t *testing.T) {
	dir := lockDir(t)
	l, err := Acquire(context.Background(), dir, "tok-a", fast(allAlive, 101))
	if err != nil {
		t.Fatal(err)
	}
	// Someone took the lock over (we were thought dead): our release must
	// not remove theirs.
	data, _ := json.Marshal(Owner{PID: 202, Token: "tok-b", Started: time.Now()})
	if err := os.WriteFile(filepath.Join(dir, OwnerFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if owner, ok := ReadOwner(dir); !ok || owner.Token != "tok-b" {
		t.Fatalf("release removed another holder's lock")
	}
}

func TestAcquireRefusesEmptyArguments(t *testing.T) {
	if _, err := Acquire(context.Background(), "", "t", Options{}); err == nil {
		t.Fatal("empty dir accepted")
	}
	if _, err := Acquire(context.Background(), lockDir(t), " ", Options{}); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestDefaultDirAndToken(t *testing.T) {
	t.Setenv(EnvDir, "")
	if filepath.Base(DefaultDir()) != DirName {
		t.Fatalf("DefaultDir = %q", DefaultDir())
	}
	custom := filepath.Join(t.TempDir(), "x")
	t.Setenv(EnvDir, custom)
	if DefaultDir() != custom {
		t.Fatalf("DefaultDir = %q", DefaultDir())
	}
	t.Setenv(EnvHolder, " outer ")
	if InheritedHolder() != "outer" {
		t.Fatalf("InheritedHolder = %q", InheritedHolder())
	}
	t.Setenv(EnvHolder, "")
	if InheritedHolder() != "" {
		t.Fatal("holder without the variable")
	}
	a, b := NewToken(), NewToken()
	if a == "" || a == b {
		t.Fatalf("tokens %q %q", a, b)
	}
}

func TestProcessAlive(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Fatal("this process reads as dead")
	}
	if processAlive(0) || processAlive(-1) {
		t.Fatal("non-pid reads as alive")
	}
}
