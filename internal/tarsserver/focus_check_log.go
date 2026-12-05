package tarsserver

import (
	"github.com/devlikebear/tars/internal/focuspipeline"
)

// Failing checks' logs for the PR stages (focus-first-autonomy.md §4). The
// poller reads the job log of each failing check that has no finding card
// yet and puts it on the probe, so the card and the fix turn carry the
// failing tests and the lines around them instead of a name and a link.

// focusCheckLogsPerProbe bounds how many logs one probe reads: each is a gh
// call of up to focusprobe's timeout, and the probe waits for them.
const focusCheckLogsPerProbe = 4

// attachCheckLogs returns probe with Log set on the failing checks whose
// log matters now (focuspipeline.ChecksNeedingLog). A log is read once per
// check and head commit and kept on the poller; a job whose run is still
// going is marked pending while other checks still run, so its card waits
// for the log, and is given up on once nothing runs any more.
func (d *focusDriver) attachCheckLogs(p focuspipeline.Pipeline, probe focuspipeline.PRProbe, dir string, poller *focusPoller) focuspipeline.PRProbe {
	if d.checkLog == nil || dir == "" {
		return probe
	}
	need := focuspipeline.ChecksNeedingLog(p, probe)
	if len(need) == 0 {
		return probe
	}
	// The probe's slice is shared with its caller: write to a copy.
	probe.Checks = append([]focuspipeline.PRCheck(nil), probe.Checks...)
	if poller.logs == nil {
		poller.logs = map[string]focuspipeline.CheckLog{}
	}
	running := focuspipeline.ChecksPending(probe)
	read := 0
	for _, i := range need {
		ch := &probe.Checks[i]
		key := ch.Name + "@" + probe.HeadOID
		if kept, ok := poller.logs[key]; ok {
			ch.Log = &kept
			continue
		}
		got := focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogSkipped}
		if read < focusCheckLogsPerProbe {
			read++
			got = d.checkLog(d.ctx, dir, ch.URL)
		}
		if d.ctx.Err() != nil {
			return probe
		}
		if got.Pending {
			if running {
				ch.Log = &got
				continue
			}
			// Nothing runs any more, and gh still has no log.
			got = focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogFailed}
		}
		poller.logs[key] = got
		ch.Log = &got
	}
	return probe
}
