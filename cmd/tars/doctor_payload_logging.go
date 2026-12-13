package main

import "github.com/devlikebear/tars/internal/config"

// checkDoctorLLMPayloadLogging says, only when the owner turned on
// llm.log_payloads, that conversations are written to the log. Off (the
// default) it adds nothing: debug logs then keep only metadata.
func checkDoctorLLMPayloadLogging(report *doctorReport, cfg config.Config) {
	if !cfg.LLMLogPayloads {
		return
	}
	report.add("warn", "llm payload logging", "on (llm.log_payloads): conversations, file contents and the person's own words are written to the log at debug level; bot drafting is off while the log level is debug")
}
