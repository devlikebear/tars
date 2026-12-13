package session

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// A focus_private session belongs to a focus pipeline: a bot's
// conversation, the pipeline's Q&A or second opinion, or its second
// engine's conversation. It is hidden, and
// nothing changes it through the ordinary store methods, which refuse it
// with ErrSessionPrivate. Only the pipeline's own turns may use it, with a
// PrivateAccess that names it exactly. Its lifetime follows its owner.
//
// This is not a security boundary: anything that can read the workspace,
// including tools and the shell, can still read its files.
const KindFocusPrivate = "focus_private"

// ErrSessionPrivate refuses a change to a focus_private session.
var ErrSessionPrivate = errors.New("this session belongs to a focus task and cannot be changed here")

// PrivatePurpose says what a focus_private session is for.
type PrivatePurpose string

const (
	PrivateBot           PrivatePurpose = "bot"
	PrivateQA            PrivatePurpose = "qa"
	PrivateSecondOpinion PrivatePurpose = "second_opinion"
	// PrivateEngine is the conversation the second engine works in after
	// a focus pipeline switched engines for a step that kept failing, or,
	// keyed by BotID, the conversation of one engine generation of a task
	// handed to another engine.
	PrivateEngine PrivatePurpose = "engine"
)

// IsPrivate reports a focus_private session. Its kind alone decides, so a
// session an older TARS saved without its owner is still private.
func (s Session) IsPrivate() bool { return strings.TrimSpace(s.Kind) == KindFocusPrivate }

// PrivateOwner describes a focus_private session to create.
type PrivateOwner struct {
	// OwnerSessionID is the pipeline's own session.
	OwnerSessionID string
	Purpose        PrivatePurpose
	// BotID names the bot of a PrivateBot session; a PrivateEngine
	// session may use it for its engine generation's key.
	BotID string
	Title string
}

// CreatePrivate creates a hidden focus_private session owned by an existing
// ordinary session.
func (s *Store) CreatePrivate(o PrivateOwner) (Session, error) {
	switch o.Purpose {
	case PrivateBot:
		if !plainID(o.BotID) {
			return Session{}, fmt.Errorf("a bot's private session needs the bot's id")
		}
	case PrivateEngine:
		if o.BotID != "" && !plainID(o.BotID) {
			return Session{}, fmt.Errorf("an engine's private session key must be a plain id")
		}
	case PrivateQA, PrivateSecondOpinion:
		if o.BotID != "" {
			return Session{}, fmt.Errorf("only a bot's private session names a bot")
		}
	default:
		return Session{}, fmt.Errorf("unknown private session purpose %q", o.Purpose)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Session{}, fmt.Errorf("create sessions directory: %w", err)
	}
	unlock := lockPath(s.indexPath())
	defer unlock()
	index, err := s.loadIndex()
	if err != nil {
		return Session{}, err
	}
	owner, ok := index[o.OwnerSessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if owner.IsPrivate() {
		return Session{}, ErrSessionPrivate
	}
	now := time.Now().UTC()
	sess := Session{
		Title: strings.TrimSpace(o.Title), Kind: KindFocusPrivate, Hidden: true,
		OwnerSessionID: o.OwnerSessionID, PrivatePurpose: o.Purpose, BotID: o.BotID,
		CreatedAt: now, UpdatedAt: now,
	}
	for {
		if sess.ID, err = generateID(); err != nil {
			return Session{}, err
		}
		if _, exists := index[sess.ID]; !exists {
			break
		}
	}
	if sess, _, err = s.applySessionDefaults(sess); err != nil {
		return Session{}, err
	}
	index[sess.ID] = sess
	if err := s.saveIndex(index); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// plainID is a non-empty id with no spaces, path parts or control bytes.
func plainID(id string) bool {
	return id != "" && !strings.Contains(id, "..") && !strings.ContainsFunc(id, func(r rune) bool {
		return r <= ' ' || r == '/' || r == '\\' || r == 0x7f
	})
}

// PrivateAccess lets a pipeline's own turn use one focus_private session.
// Only server code makes one; nothing in a request, role or message can.
type PrivateAccess struct {
	sessionID, owner string
	purpose          PrivatePurpose
	botID            string
}

// NewPrivateAccess names the one session a turn may use, and what it must
// have been saved as.
func NewPrivateAccess(sessionID, owner string, purpose PrivatePurpose, botID string) PrivateAccess {
	return PrivateAccess{sessionID: sessionID, owner: owner, purpose: purpose, botID: botID}
}

// Allows reports that sess is the private session a names. A session saved
// without its owner is never allowed.
func (a PrivateAccess) Allows(sess Session) bool {
	return sess.IsPrivate() && a.sessionID != "" && a.owner != "" &&
		sess.ID == a.sessionID && sess.OwnerSessionID == a.owner &&
		sess.PrivatePurpose == a.purpose && sess.BotID == a.botID
}

// sessionLookup finds the session a store method may change.
type sessionLookup func(index map[string]Session, id string) (Session, error)

// writableSession is index[id] for a store method that changes it.
func writableSession(index map[string]Session, id string) (Session, error) {
	sess, ok := index[id]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if sess.IsPrivate() {
		return Session{}, ErrSessionPrivate
	}
	return sess, nil
}

// refusePrivate checks id for a method that changes files, not the index.
func (s *Store) refusePrivate(id string) error {
	unlock := lockPath(s.indexPath())
	defer unlock()
	index, err := s.loadIndex()
	if err != nil {
		return err
	}
	if sess, ok := index[id]; ok && sess.IsPrivate() {
		return ErrSessionPrivate
	}
	return nil
}

// DeletePrivateOwnedBy deletes the focus_private sessions owner owns. It is
// how a deleted pipeline's own sessions go. It must not run under the index
// lock (the delete hook does): it takes it.
func (s *Store) DeletePrivateOwnedBy(owner string) (int, error) {
	if !plainID(owner) {
		return 0, fmt.Errorf("an owner id is required")
	}
	return s.deletePrivate(func(sess Session, _ map[string]Session) bool { return sess.OwnerSessionID == owner })
}

// SweepOrphanPrivate deletes focus_private sessions whose saved owner is
// missing from the index. It never guesses: an index that cannot be read is
// an error, and a private session with no saved owner (an older TARS drops
// the field) is kept.
func (s *Store) SweepOrphanPrivate() (int, error) {
	// A missing index reads as empty, which deletes nothing.
	return s.deletePrivate(func(sess Session, index map[string]Session) bool {
		if sess.OwnerSessionID == "" {
			return false
		}
		_, ok := index[sess.OwnerSessionID]
		return !ok
	})
}

func (s *Store) deletePrivate(match func(Session, map[string]Session) bool) (int, error) {
	unlock := lockPath(s.indexPath())
	index, err := s.loadIndex()
	if err != nil {
		unlock()
		return 0, err
	}
	var ids []string
	for id, sess := range index {
		if sess.IsPrivate() && match(sess, index) {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		delete(index, id)
	}
	if len(ids) > 0 {
		if err := s.saveIndex(index); err != nil {
			unlock()
			return 0, err
		}
	}
	for _, id := range ids {
		_ = os.Remove(s.TranscriptPath(id))
		if path := s.tasksPath(id); path != "" {
			_ = os.Remove(path)
		}
	}
	unlock()
	for _, id := range ids {
		s.notifyDeleted(id)
	}
	return len(ids), nil
}

// privateSessionFor finds the one private session access names; anything
// else, ordinary sessions included, is refused.
func privateSessionFor(access PrivateAccess) sessionLookup {
	return func(index map[string]Session, id string) (Session, error) {
		sess, ok := index[id]
		if !ok {
			return Session{}, ErrSessionNotFound
		}
		if !access.Allows(sess) {
			return Session{}, ErrSessionPrivate
		}
		return sess, nil
	}
}

// What a pipeline's own turn in its private session saves on it. Each takes
// the PrivateAccess that names the session, and changes nothing else.

// TouchPrivate is Touch for the private session access names.
func (s *Store) TouchPrivate(access PrivateAccess, id string, updatedAt time.Time) error {
	return s.touch(privateSessionFor(access), id, updatedAt)
}

// SetPrivateLastCompactionMode is SetLastCompactionMode for the private
// session access names.
func (s *Store) SetPrivateLastCompactionMode(access PrivateAccess, id, mode string) error {
	return s.setLastCompactionMode(privateSessionFor(access), id, mode)
}

// SetPrivateUpstreamSession is SetUpstreamSession for the private session
// access names.
func (s *Store) SetPrivateUpstreamSession(access PrivateAccess, id, kind, upstreamID string, instructions map[string]string) error {
	_, err := s.putUpstreamSession(privateSessionFor(access), id, nil, kind, upstreamID, instructions)
	return err
}

// SwapPrivateUpstreamSession is SwapUpstreamSession for the private session
// access names.
func (s *Store) SwapPrivateUpstreamSession(access PrivateAccess, id, priorID, kind, upstreamID string, instructions map[string]string) (bool, error) {
	return s.putUpstreamSession(privateSessionFor(access), id, &priorID, kind, upstreamID, instructions)
}
