package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// `tars task watch` prints one line per unfinished task and prints again
// only what changed. Every value is a fact the server already recorded —
// the pipeline JSON (PR facts and CI from the focus poller's probe) — and
// /v1/focus/events only says when to read again. It runs no gh and asks
// no model; a fact the server does not have prints as "-".

// taskWatchLine is one task's line.
type taskWatchLine struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Gone is set on the one line printed when a task leaves the watched
	// set (it finished without --all, or was deleted); nothing else is.
	Gone     bool               `json:"gone,omitempty"`
	Phase    string             `json:"phase,omitempty"`
	Stage    string             `json:"stage,omitempty"`
	Gate     string             `json:"gate,omitempty"`
	GoalMode string             `json:"goal_mode,omitempty"`
	Critical *taskWatchCritical `json:"critical,omitempty"`
	PR       *taskWatchPR       `json:"pr,omitempty"`
	CI       *taskWatchCI       `json:"ci,omitempty"`
	// GoalDismissed counts the findings goal mode itself dismissed
	// (focuspipeline.GoalDismissedFindings); shown only when there are any.
	GoalDismissed int `json:"goal_dismissed,omitempty"`
}

type taskWatchCritical struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

type taskWatchPR struct {
	Number int    `json:"number"`
	State  string `json:"state,omitempty"`
}

// taskWatchCI is the PR's checks on its head as the last probe saw them.
// NoCI says the PR has never had a check. FailedCount is used only when
// the check names could not be read (the list's counts); Failing names
// them otherwise.
type taskWatchCI struct {
	Passed      int      `json:"passed"`
	Pending     int      `json:"pending"`
	Failing     []string `json:"failing,omitempty"`
	FailedCount int      `json:"failed_count,omitempty"`
	NoCI        bool     `json:"no_ci,omitempty"`
}

// Values of taskWatchLine.GoalMode.
const (
	watchGoalOn        = "on"
	watchGoalOff       = "off"
	watchGoalAfterPlan = "after-plan"
)

// taskWatchLineOf reads p into its line.
func taskWatchLineOf(p focuspipeline.Pipeline, title string) taskWatchLine {
	line := taskWatchLine{
		ID:       p.SessionID,
		Title:    strings.TrimSpace(title),
		Phase:    taskPhase(p),
		Stage:    string(p.Current),
		Gate:     p.OpenGate,
		GoalMode: watchGoalModeOf(p),

		GoalDismissed: len(focuspipeline.GoalDismissedFindings(p)),
	}
	if c := p.Critical; c != nil && p.GoalHeld() {
		line.Critical = &taskWatchCritical{Kind: c.Kind, Reason: c.Reason}
	}
	if pr := p.PR; pr != nil && pr.Number > 0 {
		line.PR = &taskWatchPR{Number: pr.Number, State: pr.State}
		line.CI = watchCIOf(*pr)
	}
	return line
}

func watchGoalModeOf(p focuspipeline.Pipeline) string {
	switch {
	case p.GoalMode != nil && p.GoalMode.Enabled:
		return watchGoalOn
	case p.GoalMode == nil && p.GoalAfterPlan:
		return watchGoalAfterPlan
	}
	return watchGoalOff
}

// watchCIOf is nil when the server recorded nothing about the PR's checks
// yet.
func watchCIOf(pr focuspipeline.PRInfo) *taskWatchCI {
	if len(pr.Checks) == 0 {
		if pr.NoCI {
			return &taskWatchCI{NoCI: true}
		}
		return nil
	}
	ci := &taskWatchCI{}
	for _, c := range pr.Checks {
		switch c.State {
		case focuspipeline.CheckPass, focuspipeline.CheckSkipped:
			ci.Passed++
		case focuspipeline.CheckFail:
			ci.Failing = append(ci.Failing, c.Name)
		default:
			ci.Pending++
		}
	}
	return ci
}

// taskWatchText renders a line; "-" stands for a fact the server lacks.
func taskWatchText(l taskWatchLine) string {
	if l.Gone {
		return l.ID + "  gone"
	}
	dash := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "-"
		}
		return s
	}
	critical := "-"
	if c := l.Critical; c != nil {
		critical = dash(c.Kind) + "/" + dash(c.Reason)
	}
	pr := "-"
	if l.PR != nil {
		pr = "#" + strconv.Itoa(l.PR.Number) + " " + dash(strings.ToLower(l.PR.State))
	}
	ci := "-"
	if c := l.CI; c != nil {
		switch {
		case c.NoCI:
			ci = "none"
		default:
			ci = fmt.Sprintf("passed:%d pending:%d failing:", c.Passed, c.Pending)
			switch {
			case len(c.Failing) > 0:
				ci += strings.Join(c.Failing, ",")
			case c.FailedCount > 0:
				ci += strconv.Itoa(c.FailedCount)
			default:
				ci += "0"
			}
		}
	}
	if l.GoalDismissed > 0 {
		ci += fmt.Sprintf(" dismissed=%d", l.GoalDismissed)
	}
	return fmt.Sprintf("%s  %-8s %-9s gate=%s goal=%s critical=%s pr=%s ci=%s  %s",
		l.ID, dash(l.Phase), dash(l.Stage), dash(l.Gate), dash(l.GoalMode), critical, pr, ci, dash(l.Title))
}

// taskWatchListItem is the part of GET /v1/focus/pipelines watch reads.
type taskWatchListItem struct {
	SessionID string                  `json:"session_id"`
	Title     string                  `json:"title"`
	Current   string                  `json:"current"`
	OpenGate  string                  `json:"open_gate"`
	GoalMode  bool                    `json:"goal_mode"`
	Phase     string                  `json:"phase"`
	Critical  *focuspipeline.Critical `json:"critical"`
	PR        *struct {
		Number int                       `json:"number"`
		State  string                    `json:"state"`
		Checks focuspipeline.CheckCounts `json:"checks"`
	} `json:"pr"`
}

// watchLineFromList is a task's line when its pipeline could not be read:
// the list's own facts, failing checks counted rather than named.
func watchLineFromList(it taskWatchListItem) taskWatchLine {
	line := taskWatchLine{ID: it.SessionID, Title: strings.TrimSpace(it.Title), Phase: it.Phase, Stage: it.Current, Gate: it.OpenGate, GoalMode: watchGoalOff}
	if it.GoalMode {
		line.GoalMode = watchGoalOn
	}
	if c := it.Critical; c != nil {
		line.Critical = &taskWatchCritical{Kind: c.Kind, Reason: c.Reason}
	}
	if pr := it.PR; pr != nil && pr.Number > 0 {
		line.PR = &taskWatchPR{Number: pr.Number, State: pr.State}
		ch := pr.Checks
		if ch.Passed+ch.Failed+ch.Pending > 0 {
			line.CI = &taskWatchCI{Passed: ch.Passed, Pending: ch.Pending, FailedCount: ch.Failed}
		}
	}
	return line
}

// readTaskWatch reads the watched tasks' lines, in the server's list
// order: unfinished ones, finished ones too with all.
func readTaskWatch(ctx context.Context, api taskAPI, all bool) ([]taskWatchLine, error) {
	var items []taskWatchListItem
	if err := api.Do(ctx, http.MethodGet, "/v1/focus/pipelines", nil, &items); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	lines := []taskWatchLine{}
	for _, it := range items {
		if !all && it.Phase == "finished" {
			continue
		}
		var p focuspipeline.Pipeline
		if err := api.Do(ctx, http.MethodGet, "/v1/focus/pipelines/"+url.PathEscape(it.SessionID), nil, &p); err != nil || p.SessionID == "" {
			lines = append(lines, watchLineFromList(it))
			continue
		}
		lines = append(lines, taskWatchLineOf(p, it.Title))
	}
	return lines, nil
}

// diffTaskWatch is what to print after reading next: every line that is
// new or changed since prev, in next's order, then a gone line for each
// task prev had and next does not.
func diffTaskWatch(prev, next []taskWatchLine) []taskWatchLine {
	before := make(map[string]taskWatchLine, len(prev))
	for _, l := range prev {
		before[l.ID] = l
	}
	var out []taskWatchLine
	now := make(map[string]bool, len(next))
	for _, l := range next {
		now[l.ID] = true
		if old, ok := before[l.ID]; ok && reflect.DeepEqual(old, l) {
			continue
		}
		out = append(out, l)
	}
	for _, l := range prev {
		if !now[l.ID] {
			out = append(out, taskWatchLine{ID: l.ID, Gone: true})
		}
	}
	return out
}

func writeTaskWatchLines(w io.Writer, lines []taskWatchLine, asJSON bool, prefix string) {
	for _, l := range lines {
		if asJSON {
			raw, _ := json.Marshal(l)
			fprintln(w, string(raw))
			continue
		}
		fprintln(w, prefix+taskWatchText(l))
	}
}

// taskStreamer reads a server-sent event stream; the real client does.
type taskStreamer interface {
	StreamSSE(ctx context.Context, method, path string, body any, onData func([]byte) error) error
}

type taskWatchOptions struct {
	all, asJSON, once bool
	// poll is how often it reads with no event (also the fallback while
	// the event stream is down), settle how long it waits after an event
	// for the rest of the same change, backoffMax the longest wait before
	// opening the stream again.
	poll, settle, backoffMax time.Duration
	now                      func() time.Time
}

func defaultTaskWatchOptions() taskWatchOptions {
	return taskWatchOptions{poll: 30 * time.Second, settle: 300 * time.Millisecond, backoffMax: 30 * time.Second, now: time.Now}
}

// runTaskWatch prints the lines, then, unless once, reads again on every
// focus event and every poll and prints what changed, until ctx ends.
func runTaskWatch(ctx context.Context, stdout, stderr io.Writer, api taskAPI, opts taskWatchOptions) error {
	lines, err := readTaskWatch(ctx, api, opts.all)
	if err != nil {
		return err
	}
	if len(lines) == 0 && !opts.asJSON {
		fprintln(stdout, "no tasks")
	}
	writeTaskWatchLines(stdout, lines, opts.asJSON, "")
	if opts.once {
		return nil
	}

	wake := make(chan struct{}, 1)
	poke := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	var wg sync.WaitGroup
	if s, ok := api.(taskStreamer); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			watchFocusEvents(ctx, s, opts.backoffMax, poke)
		}()
	}
	defer wg.Wait()

	poll := time.NewTicker(opts.poll)
	defer poll.Stop()
	lastErr := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-poll.C:
		case <-wake:
			// Let the rest of one change arrive before reading.
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(opts.settle):
			}
			select {
			case <-wake:
			default:
			}
		}
		next, err := readTaskWatch(ctx, api, opts.all)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if msg := err.Error(); msg != lastErr {
				fprintln(stderr, msg)
				lastErr = msg
			}
			continue
		}
		lastErr = ""
		prefix := opts.now().Format("15:04:05") + " "
		writeTaskWatchLines(stdout, diffTaskWatch(lines, next), opts.asJSON, prefix)
		lines = next
	}
}

// watchFocusEvents keeps /v1/focus/events open and pokes on "connected"
// (a change may have been missed while it was down) and on every
// "pipeline" event. A stream that fails or ends is opened again after a
// wait that doubles from one second up to backoffMax and starts over once
// a stream connects; the poll keeps reading meanwhile.
func watchFocusEvents(ctx context.Context, s taskStreamer, backoffMax time.Duration, poke func()) {
	first := min(time.Second, backoffMax)
	wait := first
	for ctx.Err() == nil {
		connected := false
		_ = s.StreamSSE(ctx, http.MethodGet, "/v1/focus/events", nil, func(data []byte) error {
			var evt struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(data, &evt) != nil {
				return nil
			}
			switch evt.Type {
			case "connected":
				connected = true
				poke()
			case "pipeline":
				poke()
			}
			return nil
		})
		if connected {
			wait = first
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait *= 2; wait > backoffMax {
			wait = backoffMax
		}
	}
}
