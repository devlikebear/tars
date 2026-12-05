package activity

import (
	"context"
	"sync"
	"time"
)

// Cached remembers the last list read, so a list that cannot be read now
// never takes away what is already known.
type Cached[T any] struct {
	read func(context.Context) ([]T, error)

	mu   sync.Mutex
	last []T
	at   time.Time
}

// Last is the list as it was last read; nil before that.
func (l *Cached[T]) Last() []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// Get reads the list again unless that was tried within maxAge. When it
// cannot be read, Get returns the last list together with the error.
func (l *Cached[T]) Get(ctx context.Context, maxAge time.Duration) ([]T, error) {
	l.mu.Lock()
	last, at := l.last, l.at
	l.mu.Unlock()
	if !at.IsZero() && time.Since(at) < maxAge {
		return last, nil
	}
	list, err := l.read(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at = time.Now()
	if err == nil {
		l.last = list
	}
	return l.last, err
}
