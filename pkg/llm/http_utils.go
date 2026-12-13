package llm

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/devlikebear/tars/internal/secrets"
	zlog "github.com/rs/zerolog/log"
)

const (
	defaultHTTPTimeout = 30 * time.Second
	sseBufferSize      = 1024
	sseMaxBufferSize   = 1024 * 1024
	maxDebugPayloadLen = 100000
	maxDebugDeltaLen   = 4000
)

// payloadLogging is the owner's opt-in (llm.log_payloads) to write the text
// a model is sent and answers into the debug log. Off by default: at debug
// level the payload logs carry only metadata (provider, status, length).
var payloadLogging atomic.Bool

// SetPayloadLogging turns writing payload text into the debug log on or off.
// Even when on, the text is redacted for secret-shaped strings, cut to a
// fixed length and written only at debug level.
func SetPayloadLogging(on bool) { payloadLogging.Store(on) }

// PayloadLoggingEnabled reports whether payload text goes into the debug log.
func PayloadLoggingEnabled() bool { return payloadLogging.Load() }

func checkHTTPStatus(resp *http.Response, label string) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	logLLMResponsePayload(label, resp.StatusCode, string(respBody))

	return newHTTPError(label, resp.StatusCode, string(respBody))
}

func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

func createSSEScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, sseBufferSize), sseMaxBufferSize)
	return scanner
}

func logLLMRequestPayload(provider string, payload []byte) {
	if len(payload) == 0 {
		return
	}
	logLLMPayload(provider, "llm request payload", string(payload))
}

func logLLMResponsePayload(provider string, status int, payload string) {
	evt := zlog.Debug().Str("provider", strings.TrimSpace(provider)).Int("status", status).Int("payload_len", len(payload))
	if PayloadLoggingEnabled() && strings.TrimSpace(payload) != "" {
		evt = evt.Str("payload", truncateForLog(secrets.RedactText(payload), maxDebugPayloadLen))
	}
	evt.Msg("llm response payload")
}

func logLLMStreamPayload(provider, payload string) {
	if strings.TrimSpace(payload) == "" {
		return
	}
	logLLMPayload(provider, "llm stream payload", payload)
}

func logLLMPayload(provider, message, payload string) {
	evt := zlog.Debug().Str("provider", strings.TrimSpace(provider)).Int("payload_len", len(payload))
	if PayloadLoggingEnabled() && strings.TrimSpace(payload) != "" {
		evt = evt.Str("payload", truncateForLog(secrets.RedactText(payload), maxDebugPayloadLen))
	}
	evt.Msg(strings.TrimSpace(message))
}

// logLLMStreamDelta logs one streamed piece of the answer: its length always,
// its text only with the payload-logging opt-in, redacted and cut.
func logLLMStreamDelta(provider, message, delta string) {
	evt := zlog.Debug().Str("provider", strings.TrimSpace(provider)).Int("delta_len", len(delta))
	if PayloadLoggingEnabled() {
		evt = evt.Str("delta", truncateForLog(secrets.RedactText(delta), maxDebugDeltaLen))
	}
	evt.Msg(message)
}
