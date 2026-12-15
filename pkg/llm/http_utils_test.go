package llm

import (
	"bytes"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/secrets"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

// captureDebugLog points the global logger at a buffer at debug level and
// sets the payload-logging opt-in, restoring both when the test ends.
func captureDebugLog(t *testing.T, payloads bool) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prevLogger := zlog.Logger
	prevPayloads := PayloadLoggingEnabled()
	zlog.Logger = zerolog.New(&buf).Level(zerolog.DebugLevel)
	SetPayloadLogging(payloads)
	t.Cleanup(func() {
		zlog.Logger = prevLogger
		SetPayloadLogging(prevPayloads)
	})
	return &buf
}

// testSecret builds a registered secret at run time, so no key-shaped
// literal sits in the source.
func testSecret(t *testing.T, name string) string {
	t.Helper()
	secrets.ResetForTests()
	t.Cleanup(secrets.ResetForTests)
	value := strings.Join([]string{"tok", name, "value", "1234567890abcdef"}, "-")
	secrets.RegisterNamed("OPENAI_API_KEY", value)
	return value
}

func logEveryPayloadKind(marker string) {
	logLLMRequestPayload("openai", []byte(`{"message":"request `+marker+`"}`))
	logLLMResponsePayload("openai", 200, `{"answer":"response `+marker+`"}`)
	logLLMStreamPayload("openai", `{"delta":"stream `+marker+`"}`)
	logLLMStreamDelta("openai", "llm stream delta", "delta "+marker)
}

func TestPayloadLoggingIsOffByDefault(t *testing.T) {
	if PayloadLoggingEnabled() {
		t.Fatal("payload logging must be off unless the owner turns it on")
	}
}

func TestPayloadLogsKeepOnlyMetadataWithoutOptIn(t *testing.T) {
	buf := captureDebugLog(t, false)
	marker := "PERSONAL-WORDS-MARKER"
	logEveryPayloadKind(marker)

	logged := buf.String()
	if strings.Contains(logged, marker) {
		t.Fatalf("payload text logged without the opt-in: %q", logged)
	}
	if strings.Contains(logged, `"payload":`) || strings.Contains(logged, `"delta":`) {
		t.Fatalf("payload field logged without the opt-in: %q", logged)
	}
	for _, want := range []string{
		`"message":"llm request payload"`,
		`"message":"llm response payload"`,
		`"message":"llm stream payload"`,
		`"message":"llm stream delta"`,
		`"provider":"openai"`,
		`"status":200`,
		`"payload_len":`,
		`"delta_len":`,
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected metadata %q in log, got %q", want, logged)
		}
	}
}

func TestPayloadLogsCarryRedactedTextWithOptIn(t *testing.T) {
	secret := testSecret(t, "optin")
	buf := captureDebugLog(t, true)
	marker := "PERSONAL-WORDS-MARKER " + secret
	logEveryPayloadKind(marker)

	logged := buf.String()
	if strings.Contains(logged, secret) {
		t.Fatalf("secret not redacted: %q", logged)
	}
	for _, want := range []string{
		"request PERSONAL-WORDS-MARKER",
		"response PERSONAL-WORDS-MARKER",
		"stream PERSONAL-WORDS-MARKER",
		"delta PERSONAL-WORDS-MARKER",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected %q in log with the opt-in, got %q", want, logged)
		}
	}
}

func TestPayloadLogsStayOutAboveDebugEvenWithOptIn(t *testing.T) {
	buf := captureDebugLog(t, true)
	zlog.Logger = zlog.Logger.Level(zerolog.InfoLevel)
	logEveryPayloadKind("PERSONAL-WORDS-MARKER")
	if buf.Len() != 0 {
		t.Fatalf("payload logs written above debug level: %q", buf.String())
	}
}

func TestPayloadLogTextIsCut(t *testing.T) {
	buf := captureDebugLog(t, true)
	logLLMStreamDelta("openai", "llm stream delta", strings.Repeat("x", maxDebugDeltaLen*2))
	if strings.Contains(buf.String(), strings.Repeat("x", maxDebugDeltaLen+1)) {
		t.Fatal("delta text not cut to its cap")
	}
}
