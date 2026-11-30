package tarsserver

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/prompt"
	"github.com/devlikebear/tars/internal/secrets"
	"github.com/rs/zerolog"
)

// A CLI provider keeps the system prompt its own session began with: Claude
// Code reuses the one it recorded until it compacts, whatever later calls
// pass, and antigravity-cli is sent none when it resumes. So a resumed turn
// says what changed since in its own message, in the turn context, which is
// never saved or shown. A session.UpstreamInstructions fingerprint per
// section says what the upstream session was given, so nothing is sent again
// while it stays the same.
//
// The old text stays in the upstream session behind that block. Where that
// will not do — the role changes, something that gave permission is
// withdrawn, or a changed section may hold a secret — the turn starts a fresh
// upstream session instead.
//
// The clock, recall and a goal's remaining budget are turn context already
// and must never become a section: the block would go out on every turn.
//
// After it compacts, Claude Code takes the current system prompt, which
// every call still passes. How antigravity-cli compacts is not known and its
// stream does not say when it does; the block is as exposed to that as the
// first prompt always was, and is not repeated on a guess.

// Names of the sections that are not prompt.StaticSections. They are stored
// in session files.
const (
	instructionToolRules       = "Tool rules"
	instructionSkills          = "Skills"
	instructionOverride        = "Session Prompt Override"
	instructionStyle           = "TARS Style Controls"
	instructionMutationConsent = "Autonomous workspace mutation consent"
	instructionGoal            = "Active Session Goal"
	instructionCritic          = "Critic agent"
	instructionAgentRole       = "Agent role"
)

// optionalInstructions are the sections a prompt may not have. A session
// whose instructions are not known is told which of them are not set.
var optionalInstructions = []string{
	instructionOverride, instructionMutationConsent, instructionGoal, instructionCritic, instructionSkills,
}

// roleInstructions say who the assistant is. A different role does not
// continue the old one's session.
var roleInstructions = map[string]bool{prompt.SectionIdentity: true, instructionAgentRole: true}

// withdrawnInstructions must not linger once removed. A goal pre-approves
// plans, consent allows changes, and an override can say anything.
var withdrawnInstructions = map[string]bool{
	instructionOverride: true, instructionMutationConsent: true, instructionGoal: true,
}

const (
	instructionsOpen  = "<session-instructions>"
	instructionsClose = "</session-instructions>"

	// undeliveredMark starts the fingerprint of a section that went out on a
	// turn not known to have succeeded: the upstream session may have that
	// text, the one before it, or both.
	undeliveredMark = "?"
	// unknownInstructions is the key that says the upstream session may also
	// have sections no fingerprint names.
	unknownInstructions = ""
)

// instructionSection is one named part of the system prompt.
type instructionSection struct {
	name string
	text string
	// inStyle sections are only tracked: the style section says it.
	inStyle bool
}

func staticInstructions(sections []prompt.StaticSection) []instructionSection {
	out := make([]instructionSection, 0, len(sections)+6)
	for _, s := range sections {
		out = append(out, instructionSection{name: s.Name, text: s.Text})
	}
	return out
}

// instructionsPrompt is the system prompt the sections make up.
func instructionsPrompt(sections []instructionSection) string {
	var b strings.Builder
	for _, s := range sections {
		if !s.inStyle {
			b.WriteString(s.text)
		}
	}
	return b.String()
}

// mayHoldSecret reports whether the redactor would change the section. A
// block never repeats such text: the redactor leaves parts of a long secret
// in place, and masks plain instructions that only look like one.
func (s instructionSection) mayHoldSecret() bool { return secrets.RedactText(s.text) != s.text }

// instructionFingerprints is what to store once the sections are delivered.
// They are keyed, so a fingerprint cannot be used to test a guess at what a
// section says.
func instructionFingerprints(key []byte, sections []instructionSection) map[string]string {
	out := make(map[string]string, len(sections))
	for _, s := range sections {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(s.name + "\x00" + strings.TrimSpace(s.text)))
		out[s.name] = hex.EncodeToString(mac.Sum(nil)[:16])
	}
	return out
}

const instructionKeyBytes = 32

var (
	instructionKeysMu sync.Mutex
	instructionKeys   = map[string][]byte{}
)

// instructionKey returns the workspace's fingerprint key, made on first use
// and kept apart from the session files. Without one that can be read or
// saved, a key for this process is used. A new key matches no fingerprint
// saved before, so each session's next resumed turn starts fresh.
func instructionKey(workspaceDir string, logger zerolog.Logger) []byte {
	path := filepath.Join(workspaceDir, "_shared", "instruction-fingerprint.key")
	instructionKeysMu.Lock()
	defer instructionKeysMu.Unlock()
	if key := instructionKeys[path]; key != nil {
		return key
	}
	key, err := os.ReadFile(path)
	if err != nil || len(key) != instructionKeyBytes {
		key = make([]byte, instructionKeyBytes)
		_, _ = rand.Read(key) // never fails
		if err := writeInstructionKey(path, key); err != nil {
			logger.Warn().Err(err).Msg("save the instruction fingerprint key failed; resumed sessions start fresh after a restart")
		}
	}
	instructionKeys[path] = key
	return key
}

// writeInstructionKey saves the key whole or not at all.
func writeInstructionKey(path string, key []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".instruction-key-*") // 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(key)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// undelivered marks every fingerprint as one the upstream session may or may
// not have.
func undelivered(fingerprints map[string]string) map[string]string {
	if fingerprints == nil {
		return nil
	}
	out := make(map[string]string, len(fingerprints))
	for name, fp := range fingerprints {
		out[name] = undeliveredMark + strings.TrimPrefix(fp, undeliveredMark)
	}
	return out
}

// instructionPlan is what a resumed turn does about its instructions.
type instructionPlan struct {
	// fresh: do not resume.
	fresh bool
	// block goes in the turn context; empty when nothing changed.
	block string
	// pending is what to store before the call. It equals what is stored
	// when nothing changed.
	pending map[string]string
}

// planInstructions compares what the upstream session was given (stored; nil
// when not known) with the current sections and their fingerprints.
func planInstructions(stored map[string]string, current []instructionSection, fingerprints map[string]string) instructionPlan {
	_, unknown := stored[unknownInstructions]
	unknown = unknown || stored == nil
	pending := maps.Clone(stored)
	if pending == nil {
		pending = map[string]string{}
	}
	if unknown {
		pending[unknownInstructions] = undeliveredMark
	}

	var changed []instructionSection
	present := make(map[string]bool, len(current))
	for _, s := range current {
		present[s.name] = true
		fp := fingerprints[s.name]
		have, known := stored[s.name]
		// A role sent but not confirmed is the same role if it has not
		// changed since.
		if roleInstructions[s.name] && (known || !unknown) && strings.TrimPrefix(have, undeliveredMark) != fp {
			return instructionPlan{fresh: true}
		}
		if unknown || have != fp {
			if s.mayHoldSecret() {
				return instructionPlan{fresh: true}
			}
			changed = append(changed, s)
			pending[s.name] = undeliveredMark + fp
		}
	}
	var removed []string
	gone := func(name string) {
		present[name] = true // listed once
		removed = append(removed, name)
	}
	for _, name := range slices.Sorted(maps.Keys(stored)) {
		if name == unknownInstructions || present[name] {
			continue
		}
		if roleInstructions[name] || withdrawnInstructions[name] {
			return instructionPlan{fresh: true}
		}
		gone(name)
		pending[name] = undeliveredMark
	}
	if unknown {
		for _, name := range optionalInstructions {
			if !present[name] {
				gone(name)
			}
		}
	}
	return instructionPlan{block: formatInstructionsBlock(changed, removed, unknown), pending: pending}
}

// formatInstructionsBlock words the block. Recall and earlier replies can
// repeat what an old version led to, so it says which wins.
func formatInstructionsBlock(changed []instructionSection, removed []string, all bool) string {
	if len(changed) == 0 && len(removed) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(instructionsOpen + "\n")
	if all {
		b.WriteString("These are all of your current standing instructions. They replace all earlier ones. Anything not listed here is no longer in effect.\n")
	} else {
		b.WriteString("Some of your standing instructions have changed. Each section below replaces every earlier version of the section with the same name. Instructions not mentioned here stay as they were.\n")
	}
	b.WriteString("Follow the current version wherever you find an older one: in the system prompt, an earlier message, or recalled context. Earlier replies and recalled notes may reflect an old version; do not rely on them where they differ.\n")
	for _, s := range changed {
		if s.inStyle {
			continue
		}
		b.WriteString("\n<section name=\"" + s.name + "\">\n" + strings.TrimSpace(s.text) + "\n</section>\n")
	}
	if len(removed) > 0 {
		b.WriteString("\nNot in effect now. Do not follow any earlier version of:\n")
		for _, name := range removed {
			b.WriteString("- " + name + "\n")
		}
	}
	b.WriteString(instructionsClose)
	return b.String()
}

// appendToTurnContext puts block at the end of a message's turn context.
func appendToTurnContext(content, block string) string {
	if block == "" {
		return content
	}
	const end = "\n</turn-context>"
	if body, ok := strings.CutSuffix(content, end); ok {
		return body + "\n\n" + block + end
	}
	return content + turnContextOpen + block + end
}
