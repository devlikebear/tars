package activity

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// Project is one vibe mode project of GET /v1/easy/projects.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// SessionID is the latest run's session; "" until the project is ready.
	SessionID string `json:"session_id"`
	// Changes are the runs after the first one, oldest first.
	Changes []ProjectChange `json:"changes"`
}

// ProjectChange is one change made to a project, by a run of its own.
type ProjectChange struct {
	SessionID string `json:"session_id"`
}

// Projects lists every project that is not archived, newest change first.
// It sends no limit: a running session may belong to any of them.
func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var page struct {
		Projects []Project `json:"projects"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/easy/projects", false, nil, &page)
	return page.Projects, err
}

// ProjectOf finds the project that sessionID is a run of.
func ProjectOf(projects []Project, sessionID string) (Project, bool) {
	if sessionID == "" {
		return Project{}, false
	}
	for _, p := range projects {
		if p.SessionID == sessionID {
			return p, true
		}
		for _, change := range p.Changes {
			if change.SessionID == sessionID {
				return p, true
			}
		}
	}
	return Project{}, false
}

// ProjectList remembers the last projects read, so a list that cannot be
// read now never takes away what is already known.
type ProjectList struct {
	read func(context.Context) ([]Project, error)

	mu   sync.Mutex
	last []Project
	at   time.Time
}

// NewProjectList reads the projects with read (Client.Projects).
func NewProjectList(read func(context.Context) ([]Project, error)) *ProjectList {
	return &ProjectList{read: read}
}

// Last is the list as it was last read; nil before that.
func (l *ProjectList) Last() []Project {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// Get reads the list again unless that was tried within maxAge. When it
// cannot be read, Get returns the last list together with the error.
func (l *ProjectList) Get(ctx context.Context, maxAge time.Duration) ([]Project, error) {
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
