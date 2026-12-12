//go:build windows

package procscope

import (
	"context"
	"errors"
	"time"
)

// Scope does nothing on Windows: TARS does not track process trees there,
// and killing by guess would be worse than leaving a process running.
type Scope struct{ token string }

// New returns a scope that only carries its marker.
func New(prefix string) *Scope { return &Scope{token: newToken(prefix)} }

// Token is the scope's marker value.
func (s *Scope) Token() string {
	if s == nil {
		return ""
	}
	return s.token
}

// Env is the KEY=VALUE marker entry.
func (s *Scope) Env() string {
	if s == nil || s.token == "" {
		return ""
	}
	return EnvKey + "=" + s.token
}

// JoinEnv is nil on Windows: there is no join socket.
func (s *Scope) JoinEnv() []string { return nil }

// ShellPrefixScript is "" on Windows: there is no join socket.
func (s *Scope) ShellPrefixScript([]string) string { return "" }

// Join does nothing on Windows.
func Join(context.Context, string) error { return nil }

// RunShellPrefix is never configured on Windows (no claude-code-cli shell
// prefix is set there).
func RunShellPrefix([]string) error {
	return errors.New("procscope: shell prefix is not supported on Windows")
}

// Add does nothing on Windows.
func (s *Scope) Add(int) {}

// Close does nothing on Windows.
func (s *Scope) Close(context.Context, time.Duration) int { return 0 }

// KillGroup does nothing on Windows, which has no POSIX process groups.
func KillGroup(int, time.Duration) {}
