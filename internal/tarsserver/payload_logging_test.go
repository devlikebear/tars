package tarsserver

import (
	"bytes"
	"strings"
	"testing"

	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

func TestApplyPayloadLogging(t *testing.T) {
	prev := llm.PayloadLoggingEnabled()
	t.Cleanup(func() { llm.SetPayloadLogging(prev) })

	var buf bytes.Buffer
	logger := zerolog.New(&buf)

	applyPayloadLogging(logger, true)
	if !llm.PayloadLoggingEnabled() {
		t.Fatal("opt-in on must turn payload logging on")
	}
	if !strings.Contains(buf.String(), "llm.log_payloads is on") {
		t.Fatalf("expected a warning when on, got %q", buf.String())
	}

	buf.Reset()
	applyPayloadLogging(logger, false)
	if llm.PayloadLoggingEnabled() {
		t.Fatal("opt-in off must turn payload logging off")
	}
	if buf.Len() != 0 {
		t.Fatalf("no warning expected when off, got %q", buf.String())
	}
}
