package main

import (
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
)

// checkDoctorDevMemory reports development memory in one line: off, or on
// with the last run's counts and the confirmed and candidate memories per
// repository (never any session text).
func checkDoctorDevMemory(report *doctorReport, cfg config.Config) {
	if !cfg.DevMemoryEnabled {
		report.add("ok", "dev memory", "off")
		return
	}
	memories := ""
	if counts, err := devmemory.MemoryCounts(cfg.WorkspaceDir); err == nil {
		memories = "; memories: " + devmemory.FormatMemoryCounts(counts)
	} else {
		memories = "; the memory files cannot be read"
	}
	last, ok, err := devmemory.LastRun(cfg.WorkspaceDir)
	switch {
	case err != nil:
		report.add("warn", "dev memory", "on; the run record cannot be read")
	case !ok:
		report.add("ok", "dev memory", "on; no run yet (nightly in the reflection window, or `tars memory dev run --once`)")
	case last.Error != "":
		report.add("warn", "dev memory", "on; last run "+devmemory.FormatRun(last)+memories)
	default:
		report.add("ok", "dev memory", "on; last run "+devmemory.FormatRun(last)+memories)
	}
}
