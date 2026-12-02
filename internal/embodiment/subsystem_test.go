package embodiment

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/config"
	"github.com/rs/zerolog"
)

func TestSubsystemNoop(t *testing.T) {
	t.Run("disabled config does not start", func(t *testing.T) {
		before := runtime.NumGoroutine()
		subsystem := New(config.EmbodimentConfig{}, zerolog.New(io.Discard))
		if err := subsystem.Start(context.Background()); err != nil {
			t.Fatalf("start disabled subsystem: %v", err)
		}
		subsystem.Stop()
		after := runtime.NumGoroutine()
		if after > before {
			t.Fatalf("disabled subsystem started goroutines: before=%d after=%d", before, after)
		}
		if status := subsystem.Status(); status.Enabled {
			t.Fatalf("disabled subsystem status = %+v", status)
		}
	})

	t.Run("enabled config without enabled providers stays inactive", func(t *testing.T) {
		subsystem := New(config.EmbodimentConfig{
			Enabled: true,
			Providers: []config.EmbodimentProviderConfig{{
				Name:         "host",
				Enabled:      false,
				Transport:    "webhook",
				Capabilities: []string{"hearing"},
			}},
		}, zerolog.New(io.Discard))
		if err := subsystem.Start(context.Background()); err != nil {
			t.Fatalf("start empty subsystem: %v", err)
		}
		defer subsystem.Stop()
		if status := subsystem.Status(); status.Enabled {
			t.Fatalf("empty subsystem status = %+v", status)
		}
	})
}

func TestSubsystemIngestOwnerVoiceTriggersCognition(t *testing.T) {
	rt := &fakeCognitionRuntime{waitCh: make(chan struct{})}
	subsystem := NewWithOptions(config.EmbodimentConfig{
		Enabled: true,
		Providers: []config.EmbodimentProviderConfig{{
			Name:               "stackchan",
			Enabled:            true,
			Transport:          "webhook",
			Capabilities:       []string{"hearing", "speech"},
			MinTriggerInterval: "0s",
		}},
	}, zerolog.New(io.Discard), Options{
		Runtime:          rt,
		DefaultSessionID: "sess_main",
		DefaultAgent:     "embodied",
		Now:              func() time.Time { return time.Date(2026, 5, 17, 12, 30, 0, 0, time.UTC) },
	})

	result, err := subsystem.IngestPayload(context.Background(), "stackchan", map[string]any{
		"x-embodiment": true,
		"modality":     "audio",
		"owner":        "owner",
		"summary":      "Owner asked for a status update.",
	})
	if err != nil {
		t.Fatalf("IngestPayload: %v", err)
	}
	if !result.Decision.Trigger || result.Decision.Mode != GateModeDirective {
		t.Fatalf("expected directive trigger, got %+v", result.Decision)
	}
	if !result.CognitionResult.Triggered || result.CognitionResult.RunID == "" {
		t.Fatalf("expected cognition run, got %+v", result.CognitionResult)
	}
	req := rt.lastSpawn()
	if req.SessionID != "sess_main" || req.Agent != "embodied" {
		t.Fatalf("unexpected spawn request: %+v", req)
	}
	if !strings.Contains(req.SystemPromptAppend, "너는 몸이 있다") {
		t.Fatalf("expected embodied system prompt append, got %q", req.SystemPromptAppend)
	}
	close(rt.waitCh)
}

func TestSubsystemIngestAmbientObservationDoesNotTrigger(t *testing.T) {
	rt := &fakeCognitionRuntime{waitCh: make(chan struct{})}
	subsystem := NewWithOptions(config.EmbodimentConfig{
		Enabled: true,
		Providers: []config.EmbodimentProviderConfig{{
			Name:         "host",
			Enabled:      true,
			Transport:    "webhook",
			Capabilities: []string{"hearing"},
		}},
	}, zerolog.New(io.Discard), Options{Runtime: rt})

	result, err := subsystem.IngestPayload(context.Background(), "host", map[string]any{
		"x-embodiment": true,
		"modality":     "sensor",
		"owner":        "none",
		"summary":      "Ambient noise.",
	})
	if err != nil {
		t.Fatalf("IngestPayload: %v", err)
	}
	if result.Decision.Trigger || result.Decision.Mode != GateModeObservation {
		t.Fatalf("ambient should stay observation, got %+v", result.Decision)
	}
	if rt.spawnCount() != 0 {
		t.Fatalf("ambient observation spawned %d runs", rt.spawnCount())
	}
	close(rt.waitCh)
}

func TestSubsystemTriggerObservationsAreProviderScoped(t *testing.T) {
	rt := &fakeCognitionRuntime{waitCh: make(chan struct{})}
	subsystem := NewWithOptions(config.EmbodimentConfig{
		Enabled: true,
		Providers: []config.EmbodimentProviderConfig{
			{
				Name:                "host",
				Enabled:             true,
				Transport:           "webhook",
				Capabilities:        []string{"hearing"},
				TriggerObservations: true,
				MinTriggerInterval:  "0s",
			},
			{
				Name:                "stackchan",
				Enabled:             true,
				Transport:           "webhook",
				Capabilities:        []string{"hearing"},
				TriggerObservations: false,
				MinTriggerInterval:  "0s",
			},
		},
	}, zerolog.New(io.Discard), Options{
		Runtime:          rt,
		DefaultSessionID: "sess_main",
	})
	defer close(rt.waitCh)

	stackchanResult, err := subsystem.IngestPayload(context.Background(), "stackchan", map[string]any{
		"x-embodiment": true,
		"modality":     "audio",
		"owner":        "stranger",
		"summary":      "A stranger made a quiet noise.",
	})
	if err != nil {
		t.Fatalf("IngestPayload stackchan: %v", err)
	}
	if stackchanResult.Decision.Trigger {
		t.Fatalf("stackchan observation should not trigger, got %+v", stackchanResult.Decision)
	}
	if rt.spawnCount() != 0 {
		t.Fatalf("stackchan observation spawned %d runs", rt.spawnCount())
	}

	hostResult, err := subsystem.IngestPayload(context.Background(), "host", map[string]any{
		"x-embodiment": true,
		"modality":     "audio",
		"owner":        "unknown",
		"summary":      "The host microphone heard speech.",
	})
	if err != nil {
		t.Fatalf("IngestPayload host: %v", err)
	}
	if !hostResult.Decision.Trigger || !hostResult.CognitionResult.Triggered {
		t.Fatalf("host observation should trigger, decision=%+v cognition=%+v", hostResult.Decision, hostResult.CognitionResult)
	}
	if rt.spawnCount() != 1 {
		t.Fatalf("host observation spawned %d runs, want 1", rt.spawnCount())
	}
}

type recordingDispatcher struct{ actions []BodyAction }

func (d *recordingDispatcher) Dispatch(_ context.Context, _ ProviderDescriptor, action BodyAction) error {
	d.actions = append(d.actions, action)
	return nil
}

func TestSubsystemActRoutesWithoutAgentTurn(t *testing.T) {
	dispatcher := &recordingDispatcher{}
	subsystem := NewWithOptions(config.EmbodimentConfig{
		Enabled: true,
		Providers: []config.EmbodimentProviderConfig{
			{Name: "stackchan", Enabled: true, Transport: "mcp", Endpoint: "tars-stackchan", Capabilities: []string{"expression"}},
		},
	}, zerolog.New(io.Discard), Options{ActionDispatcher: dispatcher})

	res := subsystem.Act(context.Background(), "stackchan", BodyAction{Kind: ActionExpress, Payload: map[string]any{"emotion": "happy"}})
	if !res.Delivered || len(dispatcher.actions) != 1 || dispatcher.actions[0].Kind != ActionExpress {
		t.Fatalf("result = %+v actions = %+v", res, dispatcher.actions)
	}
}

func TestSubsystemActDropsUnknownProvider(t *testing.T) {
	dispatcher := &recordingDispatcher{}
	subsystem := NewWithOptions(config.EmbodimentConfig{Enabled: true}, zerolog.New(io.Discard), Options{ActionDispatcher: dispatcher})
	res := subsystem.Act(context.Background(), "ghost", BodyAction{Kind: ActionExpress, Payload: map[string]any{"emotion": "happy"}})
	if !res.Dropped || res.Reason != "unknown_provider" || len(dispatcher.actions) != 0 {
		t.Fatalf("result = %+v", res)
	}
}

type refusingCognitionRuntime struct {
	fakeCognitionRuntime
	err error
}

func (r *refusingCognitionRuntime) Spawn(ctx context.Context, req agentruntime.SpawnRequest) (agentruntime.Run, error) {
	if r.err != nil {
		return agentruntime.Run{}, r.err
	}
	return r.fakeCognitionRuntime.Spawn(ctx, req)
}

// A refused percept ran nothing, so sending it again must not find the
// trigger already used and be answered as if it had been handled.
func TestSubsystemRefusedPerceptDoesNotUseItsTrigger(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		trigger bool
	}{
		"refused":           {fmt.Errorf("refused: %w", agentruntime.ErrSessionRefused), true},
		"failed, as it was": {errors.New("spawn failed"), false},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &refusingCognitionRuntime{fakeCognitionRuntime: fakeCognitionRuntime{waitCh: make(chan struct{})}, err: tc.err}
			defer close(rt.waitCh)
			now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
			subsystem := NewWithOptions(config.EmbodimentConfig{
				Enabled: true,
				Providers: []config.EmbodimentProviderConfig{{
					Name: "stackchan", Enabled: true, Transport: "webhook", Capabilities: []string{"hearing"},
					MinTriggerInterval: "30s", MaxTriggersPerHour: 1,
				}},
			}, zerolog.New(io.Discard), Options{Runtime: rt, DefaultSessionID: "main", Now: func() time.Time { return now }})
			percept := map[string]any{"x-embodiment": true, "modality": "audio", "owner": "owner", "summary": "hello"}

			for range 2 {
				_, err := subsystem.IngestPayload(context.Background(), "stackchan", percept)
				if tc.trigger && !errors.Is(err, tc.err) {
					t.Fatalf("error = %v", err)
				}
			}
			rt.err = nil
			result, err := subsystem.IngestPayload(context.Background(), "stackchan", percept)
			if err != nil || result.CognitionResult.Triggered != tc.trigger {
				t.Fatalf("sent again = %+v, %v", result, err)
			}
			// What did run still counts toward both limits.
			result, err = subsystem.IngestPayload(context.Background(), "stackchan", percept)
			if err != nil || result.Decision.Trigger {
				t.Fatalf("after a run = %+v, %v", result, err)
			}
		})
	}
}
