package usage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/textutil"
)

// SummaryFilter narrows the entries a summary counts. The zero value keeps
// every entry.
type SummaryFilter struct {
	// SessionID keeps only calls tagged with this chat session.
	SessionID string
	// RunID keeps only calls made by this agent run. A subagent run's calls
	// carry no session id; their run id is recorded as "<run id>:<agent>",
	// which matches too.
	RunID string
}

func (t *Tracker) Summary(period, groupBy string) (Summary, error) {
	return t.SummaryFiltered(period, groupBy, SummaryFilter{})
}

// SummaryFiltered is Summary restricted to the entries that match filter.
func (t *Tracker) SummaryFiltered(period, groupBy string, filter SummaryFilter) (Summary, error) {
	if t == nil {
		return Summary{}, fmt.Errorf("usage tracker is nil")
	}

	now := t.nowFn().UTC()
	start, normalizedPeriod, err := periodRange(period, now)
	if err != nil {
		return Summary{}, err
	}

	group := normalizeGroupBy(groupBy)
	sessionID := strings.TrimSpace(filter.SessionID)
	runID := strings.TrimSpace(filter.RunID)
	out := Summary{
		Period:    normalizedPeriod,
		GroupBy:   group,
		SessionID: sessionID,
	}
	rows := map[string]*SummaryRow{}
	for _, entry := range t.readEntriesInRange(start, now) {
		if sessionID != "" && strings.TrimSpace(entry.SessionID) != sessionID {
			continue
		}
		if runID != "" && !entryBelongsToRun(entry.RunID, runID) {
			continue
		}
		applySummaryEntry(&out, rows, entry, group)
	}
	out.Rows = materializeSummaryRows(rows)
	return out, nil
}

func applySummaryEntry(out *Summary, rows map[string]*SummaryRow, entry Entry, group string) {
	key := summaryKey(entry, group)
	row, ok := rows[key]
	if !ok {
		row = &SummaryRow{Key: key}
		rows[key] = row
	}

	row.Calls++
	row.CostUSD += entry.EstimatedCostUSD
	row.InputTokens += entry.InputTokens
	row.OutputTokens += entry.OutputTokens
	row.CachedTokens += entry.CachedTokens
	row.CacheReadTokens += entry.CacheReadTokens
	row.CacheWriteTokens += entry.CacheWriteTokens

	out.TotalCalls++
	out.TotalCostUSD += entry.EstimatedCostUSD
	out.TotalInput += entry.InputTokens
	out.TotalOutput += entry.OutputTokens
	out.TotalCached += entry.CachedTokens
	out.TotalCacheRead += entry.CacheReadTokens
	out.TotalCacheWrite += entry.CacheWriteTokens

	if entryUnpriced(entry) {
		row.UnpricedCalls++
		out.TotalUnpricedCalls++
	}
}

// entryUnpriced reports a call whose tokens could not be priced: no rate for
// its model and no cost from the provider. A call that spent nothing has
// nothing missing.
func entryUnpriced(entry Entry) bool {
	return !entry.PricingKnown && entry.InputTokens+entry.OutputTokens > 0
}

func materializeSummaryRows(rows map[string]*SummaryRow) []SummaryRow {
	out := make([]SummaryRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CostUSD == out[j].CostUSD {
			return out[i].Key < out[j].Key
		}
		return out[i].CostUSD > out[j].CostUSD
	})
	return out
}

func (t *Tracker) readEntriesInRange(start, end time.Time) []Entry {
	entries := []Entry{}
	if end.Before(start) {
		return entries
	}

	for day := dayStartUTC(start); !day.After(dayStartUTC(end)); day = day.AddDate(0, 0, 1) {
		for _, item := range readUsageFile(t.usagePathFor(day)) {
			ts := item.Timestamp.UTC()
			if ts.Before(start) || ts.After(end) {
				continue
			}
			entries = append(entries, item)
		}
	}
	return entries
}

func readUsageFile(path string) []Entry {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()

	entries := []Entry{}
	scanErr := textutil.EachLine(file, func(raw []byte) error {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 {
			return nil
		}
		var item Entry
		if err := json.Unmarshal(line, &item); err != nil {
			return nil
		}
		entries = append(entries, item)
		return nil
	})
	_ = scanErr // best effort: keep the entries read before a read error
	return entries
}

func periodRange(raw string, now time.Time) (time.Time, string, error) {
	mode := strings.TrimSpace(strings.ToLower(raw))
	if mode == "" {
		mode = "today"
	}
	switch mode {
	case "today":
		return dayStartUTC(now), mode, nil
	case "week":
		return dayStartUTC(now).AddDate(0, 0, -6), mode, nil
	case "month":
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), mode, nil
	default:
		return time.Time{}, "", fmt.Errorf("period must be one of: today|week|month")
	}
}

func normalizeGroupBy(raw string) string {
	v := strings.TrimSpace(strings.ToLower(raw))
	switch v {
	case "provider", "model", "source", "project", "run", "shape", "session":
		return v
	default:
		return "provider"
	}
}

func summaryKey(entry Entry, groupBy string) string {
	switch groupBy {
	case "provider":
		return firstNonEmptyTrimmed(entry.Provider, "(none)")
	case "model":
		return firstNonEmptyTrimmed(entry.Model, "(none)")
	case "source":
		return firstNonEmptyTrimmed(entry.Source, "(none)")
	case "run":
		return firstNonEmptyTrimmed(entry.RunID, "(none)")
	case "session":
		return firstNonEmptyTrimmed(entry.SessionID, "(none)")
	case "shape":
		// Tools are rendered ahead of messages in the provider's cached
		// prefix, so these two groups never share a cache entry — not even
		// within a single agent turn.
		if entry.ToolCount > 0 {
			return "with-tools"
		}
		return "no-tools"
	default:
		return firstNonEmptyTrimmed(entry.Provider, "(none)")
	}
}

func dayStartUTC(v time.Time) time.Time {
	t := v.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func firstNonEmptyTrimmed(value string, fallback string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

func entryBelongsToRun(entryRunID, runID string) bool {
	entryRunID = strings.TrimSpace(entryRunID)
	return entryRunID == runID || strings.HasPrefix(entryRunID, runID+":")
}

// SessionCost is one session's recorded cost, and the calls no price was
// known for (missing from CostUSD, not zero).
type SessionCost struct {
	CostUSD       float64
	UnpricedCalls int
}

// SessionCostsSince sums the recorded cost of each session in starts from
// its own start time to now; a session with no calls is absent. The focus
// execution tier report (#1293) reads every pipeline's cost this way, in
// one pass over the usage files from the earliest start.
func (t *Tracker) SessionCostsSince(starts map[string]time.Time) map[string]SessionCost {
	out := map[string]SessionCost{}
	if t == nil || len(starts) == 0 {
		return out
	}
	var earliest time.Time
	for _, s := range starts {
		if earliest.IsZero() || s.Before(earliest) {
			earliest = s
		}
	}
	for _, entry := range t.readEntriesInRange(earliest.UTC(), t.nowFn().UTC()) {
		id := strings.TrimSpace(entry.SessionID)
		start, ok := starts[id]
		if !ok || entry.Timestamp.Before(start) {
			continue
		}
		c := out[id]
		c.CostUSD += entry.EstimatedCostUSD
		if entryUnpriced(entry) {
			c.UnpricedCalls++
		}
		out[id] = c
	}
	return out
}

// SessionEntriesSince returns the calls recorded for one session from since
// to now, oldest first.
func (t *Tracker) SessionEntriesSince(sessionID string, since time.Time) []Entry {
	sessionID = strings.TrimSpace(sessionID)
	if t == nil || sessionID == "" || since.IsZero() {
		return nil
	}
	var out []Entry
	for _, entry := range t.readEntriesInRange(since.UTC(), t.nowFn().UTC()) {
		if strings.TrimSpace(entry.SessionID) == sessionID {
			out = append(out, entry)
		}
	}
	return out
}
