package focuspipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/devlikebear/tars/internal/bots"
)

// Bots on stages (docs/decisions/vibe-coder-identity.md, "Amendment
// 2026-11-29: how bots are built"). A stage may name the bot that does it,
// and the pipeline keeps its own full copy of each bot it names, so a later
// edit, deletion or lost approval changes nothing in it.
//
// This file holds the data and its file format. Nothing runs a bot, and
// tarsserver refuses to create a pipeline that names one.
//
// The copies are in an unexported field: every JSON encoding of a Pipeline
// (API responses, events) leaves them out. Only encodePipeline writes them.

// MaxBots is how many different bots one pipeline may name.
const MaxBots = 6

// ErrBotData is bot data that does not fit together, or a write that would
// change or drop it. It never says what the data holds.
var ErrBotData = errors.New("the pipeline's bot data is not valid")

// PipelineBot is what people may see of a bot a pipeline names.
type PipelineBot struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	Tier string `json:"tier,omitempty"`
}

// botSnapshot is what only the server sees of a pipeline's bots.
type botSnapshot struct {
	Records []bots.Record `json:"records"`
}

func (s *botSnapshot) clone() *botSnapshot {
	if s == nil {
		return nil
	}
	return &botSnapshot{Records: slices.Clone(s.Records)}
}

// HasBots reports whether p is a pipeline with bots: its stages' turns run
// in private sessions, and its own session keeps no shared memory.
func (p Pipeline) HasBots() bool { return p.hasBots() }

// hasBots reports whether any part of p says that it has bots. Such a
// pipeline is never written as a plain file.
func (p Pipeline) hasBots() bool {
	return len(p.Bots) > 0 || p.botSnapshot != nil ||
		slices.ContainsFunc(p.Stages, func(s Stage) bool { return s.Bot != "" })
}

// WithBots gives a new pipeline its copy of the bots its stages name.
// records are exactly those bots, in the order the stages first name them,
// each as bots.Store.Resolve returned it.
func WithBots(p Pipeline, records []bots.Record) (Pipeline, error) {
	next := p.clone()
	next.botSnapshot = &botSnapshot{Records: slices.Clone(records)}
	next.Bots = publicBots(records)
	if err := next.checkBots(); err != nil {
		return p, err
	}
	return next, nil
}

// BotRecord is the pipeline's own copy of a bot it names.
func (p Pipeline) BotRecord(id string) (bots.Record, bool) {
	if p.botSnapshot == nil {
		return bots.Record{}, false
	}
	i := slices.IndexFunc(p.botSnapshot.Records, func(r bots.Record) bool { return r.ID == id })
	if i < 0 {
		return bots.Record{}, false
	}
	return p.botSnapshot.Records[i], true
}

func publicBots(records []bots.Record) []PipelineBot {
	out := make([]PipelineBot, 0, len(records))
	for _, r := range records {
		out = append(out, PipelineBot{ID: r.ID, Name: r.Name, Role: r.Role, Tier: r.Tier})
	}
	return out
}

// checkBots reports whether the stages, the public list and the copies name
// the same bots. The records' own content was checked when they were
// resolved and is not checked again: a copy must stay readable when the
// rules for new records change.
func (p Pipeline) checkBots() error {
	var named []string
	for _, s := range p.Stages {
		if s.Bot == "" || slices.Contains(named, s.Bot) {
			continue
		}
		if !bots.ValidID(s.Bot) || s.Bot == bots.CheckerID {
			return ErrBotData
		}
		named = append(named, s.Bot)
	}
	if len(named) == 0 || len(named) > MaxBots || p.botSnapshot == nil {
		return ErrBotData
	}
	copied := make([]string, 0, len(p.botSnapshot.Records))
	for _, r := range p.botSnapshot.Records {
		copied = append(copied, r.ID)
	}
	if !slices.Equal(named, copied) || !slices.Equal(p.Bots, publicBots(p.botSnapshot.Records)) {
		return ErrBotData
	}
	return nil
}

// sameBots reports whether next keeps exactly the stages' bots and the
// copies that prev has.
func sameBots(prev, next Pipeline) bool {
	assigned := func(p Pipeline) map[StageID]string {
		out := map[StageID]string{}
		for _, s := range p.Stages {
			out[s.ID] = s.Bot
		}
		return out
	}
	before, after := assigned(prev), assigned(next)
	if len(before) != len(after) {
		return false
	}
	for id, bot := range before {
		if now, ok := after[id]; !ok || now != bot {
			return false
		}
	}
	if prev.botSnapshot == nil || next.botSnapshot == nil {
		return false
	}
	return slices.EqualFunc(prev.botSnapshot.Records, next.botSnapshot.Records, func(a, b bots.Record) bool {
		return a.Version() == b.Version()
	})
}

// A pipeline with bots is saved as a JSON array:
//
//	["tars-focus-bots-1", <the pipeline>, <the bot copies>]
//
// One file, so both are always written together. It is an array so that a
// TARS from before bots cannot decode it: that TARS would ignore the fields
// it does not know, run the stages without their bots, and drop the fields
// when it saved. Every other pipeline keeps its plain JSON object, byte for
// byte.
//
// Decoding is strict. A file with another tag, an unknown field, or bot data
// that does not fit together is unreadable, so nothing runs it and nothing
// writes over it. Change the tag whenever either part gains a field: without
// that, a TARS that does not know the field reports bad bot data instead of
// a newer file.
const botFileTag = "tars-focus-bots-1"

var (
	errBotFileTag  = errors.New("the pipeline was saved by a TARS this one cannot read")
	errBotFileData = errors.New("the pipeline's bot file cannot be read")
)

// isBotFile reports whether raw is some version of the array format. No
// plain pipeline starts with a bracket.
func isBotFile(raw []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(raw, " \t\r\n"), []byte("["))
}

func encodePipeline(p Pipeline) ([]byte, error) {
	if !p.hasBots() {
		return json.Marshal(p)
	}
	if err := p.checkBots(); err != nil {
		return nil, err
	}
	return json.Marshal([]any{botFileTag, p, p.botSnapshot})
}

// decodePipeline reads either format. sessionID is the one the file is
// named for. Errors from the bot format are fixed texts: a decoder's error
// can quote what it read, and these reach responses and logs.
func decodePipeline(raw []byte, sessionID string) (Pipeline, error) {
	if !isBotFile(raw) {
		var p Pipeline
		if err := json.Unmarshal(raw, &p); err != nil {
			return Pipeline{}, err
		}
		if p.hasBots() {
			// Bots without their copies: never run as if there were none.
			return Pipeline{}, errBotFileData
		}
		return p, nil
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return Pipeline{}, errBotFileData
	}
	var tag string
	if len(parts) == 0 || json.Unmarshal(parts[0], &tag) != nil || tag != botFileTag {
		return Pipeline{}, errBotFileTag
	}
	if len(parts) != 3 {
		return Pipeline{}, errBotFileData
	}
	var p Pipeline
	var snapshot *botSnapshot
	if strictUnmarshal(parts[1], &p) != nil || strictUnmarshal(parts[2], &snapshot) != nil {
		return Pipeline{}, errBotFileData
	}
	p.botSnapshot = snapshot
	if p.SessionID != sessionID || p.checkBots() != nil {
		return Pipeline{}, errBotFileData
	}
	return p, nil
}

func strictUnmarshal(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errBotFileData
	}
	return nil
}
