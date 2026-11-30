package agentruntime

import (
	"context"
	"testing"

	"github.com/devlikebear/tars/internal/agentruntime/agentruntimetest"
)

func TestRuntimeRequireEnabled(t *testing.T) {
	t.Parallel()

	disabledRuntime := NewRuntime(RuntimeOptions{CheckSession: agentruntimetest.AllowAllSessions(t)})
	enabledRuntime := NewRuntime(RuntimeOptions{CheckSession: agentruntimetest.AllowAllSessions(t), Enabled: true})
	t.Cleanup(func() {
		if disabledRuntime != nil {
			_ = disabledRuntime.Close(context.Background())
		}
		if enabledRuntime != nil {
			_ = enabledRuntime.Close(context.Background())
		}
	})

	tests := []struct {
		name    string
		runtime *Runtime
		wantErr bool
	}{
		{name: "nil runtime", runtime: nil, wantErr: true},
		{name: "disabled runtime", runtime: disabledRuntime, wantErr: true},
		{name: "enabled runtime", runtime: enabledRuntime, wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.runtime.requireEnabled()
			if tt.wantErr && err == nil {
				t.Fatal("expected disabled runtime error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if tt.wantErr && err.Error() != "agent runtime is disabled" {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
