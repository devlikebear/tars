package tarsserver

import (
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

// applyPayloadLogging sets pkg/llm's payload-logging opt-in from
// llm.log_payloads. Off, debug logs keep only metadata about what a model is
// sent and answers; on, the owner asked for the text by name, so say so once.
func applyPayloadLogging(logger zerolog.Logger, on bool) {
	llm.SetPayloadLogging(on)
	if on {
		logger.Warn().Msg("llm.log_payloads is on: what models are sent and answer is written to the log at debug level")
	}
}
