// Package machinelock is the machine-wide lock that keeps heavy console
// end-to-end runs (make console-e2e, npm run test:e2e) one at a time on a
// computer. Several focus pipelines and agents' own turns ran the suite side
// by side on 2026-12-13; each run took 1.5–3 times as long and timed out.
//
// The lock is a folder made with mkdir, which is atomic on every file system
// TARS runs on, holding owner.json {pid, token, started}. A holder whose pid
// no longer runs left a stale lock, which the next taker moves aside. The
// same format is written by frontend/console/scripts/e2e-lock.mjs, so the
// server's verification slot and a developer's or agent's make console-e2e
// wait for each other. A process that carries the holder's token
// (EnvHolder) passes straight through: the server hands its token to the
// verification commands it runs, so a make console-e2e inside a server
// verification never waits on the server's own lock.
//
// Standard library only, no flock (macOS has none by default).
package machinelock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DirName is the lock folder's name in the temp directory.
	DirName = "tars-console-e2e.lock"
	// EnvDir overrides the lock folder (tests, or a custom location).
	EnvDir = "TARS_E2E_LOCK_DIR"
	// EnvHolder carries the holder's token to the processes it starts. Its
	// name has no "TOKEN" in it on purpose: the verifier strips variables
	// named like secrets from commands' environment, and this one is an
	// identifier, not a secret.
	EnvHolder = "TARS_E2E_LOCK_HOLDER"
	// OwnerFile is the file inside the lock folder naming its holder.
	OwnerFile = "owner.json"

	defaultPoll = time.Second
	// unnamedGrace is how long a lock folder without a readable owner file
	// counts as being written rather than abandoned.
	unnamedGrace = 10 * time.Second
)

// Owner is what owner.json holds.
type Owner struct {
	PID     int       `json:"pid"`
	Token   string    `json:"token"`
	Started time.Time `json:"started"`
}

// Options tune Acquire; the zero value is fine.
type Options struct {
	// Poll is how often a waiting Acquire looks again (default 1s).
	Poll time.Duration
	// OnWait is called once for each different holder Acquire waits for.
	OnWait func(Owner)
	// Alive reports whether a pid still runs (default: the OS's answer).
	Alive func(pid int) bool
	// PID is the pid written as the holder (default: this process).
	PID int
	// Now is the clock (default time.Now).
	Now func() time.Time
}

// Lock is a held lock.
type Lock struct {
	dir   string
	token string
	// reentrant is a pass-through: the lock belongs to a parent holder and
	// Release leaves it alone.
	reentrant bool
}

// Reentrant reports whether this Lock passed through a parent's lock.
func (l *Lock) Reentrant() bool { return l != nil && l.reentrant }

// Token is the token the lock was taken with.
func (l *Lock) Token() string {
	if l == nil {
		return ""
	}
	return l.token
}

// DefaultDir is the lock folder: $TARS_E2E_LOCK_DIR, else DirName in the
// temp directory.
func DefaultDir() string {
	if dir := strings.TrimSpace(os.Getenv(EnvDir)); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), DirName)
}

// InheritedHolder is the lock token this process was started under
// ($TARS_E2E_LOCK_HOLDER), or "" when it runs outside any holder's run.
func InheritedHolder() string {
	return strings.TrimSpace(os.Getenv(EnvHolder))
}

// NewToken returns a fresh random token.
func NewToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("t%d-%d", os.Getpid(), time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// ReadOwner reads the holder of the lock at dir; ok is false when there is
// no lock folder or its owner file cannot be read.
func ReadOwner(dir string) (Owner, bool) {
	data, err := os.ReadFile(filepath.Join(dir, OwnerFile))
	if err != nil {
		return Owner{}, false
	}
	var o Owner
	if json.Unmarshal(data, &o) != nil || o.PID <= 0 {
		return Owner{}, false
	}
	return o, true
}

// Acquire takes the lock at dir for token, waiting while another live
// holder has it. A lock already held with the same token passes straight
// through (re-entrant). It returns ctx's error when ctx ends first.
func Acquire(ctx context.Context, dir, token string, opt Options) (*Lock, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("machinelock: no lock folder")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("machinelock: no token")
	}
	poll := opt.Poll
	if poll <= 0 {
		poll = defaultPoll
	}
	alive := opt.Alive
	if alive == nil {
		alive = processAlive
	}
	pid := opt.PID
	if pid <= 0 {
		pid = os.Getpid()
	}
	now := opt.Now
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, fmt.Errorf("machinelock: %w", err)
	}
	waitedFor := Owner{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			if err := writeOwner(dir, Owner{PID: pid, Token: token, Started: now().UTC()}); err != nil {
				_ = os.RemoveAll(dir)
				return nil, fmt.Errorf("machinelock: %w", err)
			}
			return &Lock{dir: dir, token: token}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("machinelock: %w", err)
		}
		owner, ok := ReadOwner(dir)
		switch {
		case ok && owner.Token == token:
			return &Lock{dir: dir, token: token, reentrant: true}, nil
		case ok && !alive(owner.PID):
			takeOverStale(dir, owner)
			continue
		case !ok && unnamedTooLong(dir, now()):
			takeOverStale(dir, Owner{})
			continue
		}
		if ok && opt.OnWait != nil && (owner.PID != waitedFor.PID || owner.Token != waitedFor.Token) {
			waitedFor = owner
			opt.OnWait(owner)
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// Release gives the lock back. It removes the folder only while it is still
// this token's; a pass-through lock is left to its holder.
func (l *Lock) Release() error {
	if l == nil || l.reentrant {
		return nil
	}
	owner, ok := ReadOwner(l.dir)
	if !ok || owner.Token != l.token {
		return nil
	}
	return os.RemoveAll(l.dir)
}

func writeOwner(dir string, o Owner) error {
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, OwnerFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, OwnerFile))
}

// unnamedTooLong reports a lock folder with no readable owner that is older
// than unnamedGrace: its writer died between mkdir and writing the owner.
func unnamedTooLong(dir string, now time.Time) bool {
	info, err := os.Stat(dir)
	if err != nil {
		return false
	}
	return now.Sub(info.ModTime()) > unnamedGrace
}

// takeOverStale moves a stale lock aside with one rename, which only one
// taker can win, then removes it. If the folder moved aside turns out to be
// someone else's (a new holder took it between our read and the rename), it
// is put back when the name is still free.
func takeOverStale(dir string, seen Owner) {
	aside := fmt.Sprintf("%s.stale-%d-%s", dir, os.Getpid(), NewToken()[:8])
	if err := os.Rename(dir, aside); err != nil {
		return
	}
	if got, ok := ReadOwner(aside); ok && (got.PID != seen.PID || got.Token != seen.Token) {
		if os.Rename(aside, dir) == nil {
			return
		}
	}
	_ = os.RemoveAll(aside)
}
