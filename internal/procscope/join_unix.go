//go:build !windows

package procscope

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// joinTimeout bounds how long RunShellPrefix waits for the scope's answer
// before it runs the command anyway.
const joinTimeout = 2 * time.Second

// errNotJoined is the scope's refusal: the process does not descend from a
// member.
var errNotJoined = errors.New("procscope: not admitted to the scope")

// JoinEnv opens the scope's join socket, the first time, and returns the
// environment entry that points at it (SockEnvKey). Nil when the scope is
// closed or the socket cannot be opened: what the run starts then only
// reaches the scope through the process tree, as before.
func (s *Scope) JoinEnv() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if s.listener == nil {
		dir, listener, err := listenJoin()
		if err != nil {
			return nil
		}
		s.sockDir, s.listener = dir, listener
		go s.serveJoins(listener)
	}
	return []string{SockEnvKey + "=" + filepath.Join(s.sockDir, "s")}
}

// ShellPrefixScript writes, next to the join socket, an executable script
// that execs argv followed by the arguments it is given, and returns its
// path. Claude Code takes CLAUDE_CODE_SHELL_PREFIX as one path and passes no
// arguments of the prefix's own (measured on 2.1.331), and exec keeps the
// pid, so the script is the process that joins. "" when the scope is closed,
// the socket could not be opened or the script could not be written.
func (s *Scope) ShellPrefixScript(argv []string) string {
	if s == nil || len(argv) == 0 || len(s.JoinEnv()) == 0 {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.listener == nil {
		return ""
	}
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}
	path := filepath.Join(s.sockDir, "shell-prefix")
	script := "#!/bin/sh\nexec " + strings.Join(quoted, " ") + " \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		return ""
	}
	return path
}

// listenJoin opens a unix socket in a new private (0700) folder. macOS takes
// at most 104 bytes for a socket path, so a long temporary folder falls back
// to /tmp.
func listenJoin() (string, *net.UnixListener, error) {
	dir, err := os.MkdirTemp("", "tars-ps-")
	if err == nil && len(dir) > 90 {
		_ = os.RemoveAll(dir)
		dir, err = os.MkdirTemp("/tmp", "tars-ps-")
	}
	if err != nil {
		return "", nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "s"), Net: "unix"})
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, listener, nil
}

func (s *Scope) serveJoins(listener *net.UnixListener) {
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return
		}
		go s.answerJoin(conn)
	}
}

// answerJoin admits the connecting process when the kernel's word for its
// pid shows it descends from a member (admitted), and says so.
func (s *Scope) answerJoin(conn *net.UnixConn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(joinTimeout))
	answer := "no\n"
	if pid, err := peerPID(conn); err == nil && s.admit(context.Background(), pid) {
		answer = "ok\n"
	}
	_, _ = conn.Write([]byte(answer))
}

// admit adds pid, with its start time, when it descends from a member.
func (s *Scope) admit(ctx context.Context, pid int) bool {
	if pid <= 1 || pid == syscall.Getpgrp() {
		return false
	}
	out, err := psOutput(ctx, processTableArgs...)
	if err != nil {
		return false
	}
	table := parseTable(out)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !admitted(s.members, table, s.protected, pid) {
		return false
	}
	s.members[pid] = table[pid].start
	return true
}

// closeJoin stops taking joins and removes the socket's folder. Called with
// s.mu held.
func (s *Scope) closeJoin() {
	if s.listener == nil {
		return
	}
	_ = s.listener.Close()
	_ = os.RemoveAll(s.sockDir)
	s.listener = nil
}

// Join asks the scope listening at path to take the calling process. It
// returns nil only when the scope said yes.
func Join(ctx context.Context, path string) error {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(line) != "ok" {
		return errNotJoined
	}
	return nil
}

// RunShellPrefix is what a claude-code-cli run's CLAUDE_CODE_SHELL_PREFIX
// runs (`tars claude-hook shell`). Claude Code starts the prefix in a session
// and process group of its own, with the whole command as one argument
// (measured on 2.1.331), so this process's pid is the group a command's
// `cmd &` keeps after its shell exits. It joins the scope named by
// SockEnvKey first — before the command can start anything — and then
// becomes the shell (exec, same pid). Joining is best effort: with no
// socket, no answer within joinTimeout or a refusal, the command runs all
// the same. It returns only when the exec fails.
func RunShellPrefix(args []string) error {
	return runShellPrefix(args, shellPrefixDeps{
		getenv:   os.Getenv,
		exists:   fileExists,
		lookPath: exec.LookPath,
		join:     Join,
		exec:     syscall.Exec,
	})
}

// shellPrefixDeps is what RunShellPrefix reaches outside itself.
type shellPrefixDeps struct {
	getenv   func(string) string
	exists   func(string) bool
	lookPath func(string) (string, error)
	join     func(context.Context, string) error
	exec     func(string, []string, []string) error
}

func runShellPrefix(args []string, deps shellPrefixDeps) error {
	if len(args) == 0 {
		return errors.New("procscope: no command to run")
	}
	if path := deps.getenv(SockEnvKey); path != "" {
		ctx, cancel := context.WithTimeout(context.Background(), joinTimeout)
		_ = deps.join(ctx, path)
		cancel()
	}
	argv := prefixArgv(args, deps.getenv, deps.exists)
	bin := argv[0]
	if !strings.Contains(bin, "/") {
		found, err := deps.lookPath(bin)
		if err != nil {
			return err
		}
		bin = found
	}
	if err := deps.exec(bin, argv, os.Environ()); err != nil {
		return fmt.Errorf("procscope: run %s: %w", argv[0], err)
	}
	return nil
}
