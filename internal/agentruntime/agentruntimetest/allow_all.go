// Package agentruntimetest has helpers for tests that build an agent runtime.
// They need a testing.TB, so nothing outside a test can call them.
package agentruntimetest

import (
	"testing"

	"github.com/devlikebear/tars/internal/session"
)

// AllowAllSessions is a RuntimeOptions.CheckSession for a test that is not
// about which sessions may run an agent.
func AllowAllSessions(tb testing.TB) func(*session.Store, string) error {
	tb.Helper()
	return func(*session.Store, string) error { return nil }
}
