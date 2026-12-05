package activity

import (
	"context"
	"net/http"
	"sort"
)

// Task is one focus task of GET /v1/focus/pipelines (focus-first phase 2:
// with "Show all screens" off the console is focus mode only, and the shell
// names and opens a session by the task it belongs to).
type Task struct {
	SessionID string `json:"session_id"`
	// QASessionID is the task's hidden Q&A session, whose turns and
	// questions belong to the task too.
	QASessionID string `json:"qa_session_id,omitempty"`
	Title       string `json:"title"`
	Goal        string `json:"goal"`
	UpdatedAt   string `json:"updated_at"`
}

// Name is how the menu calls a task: its title, else its goal's first line.
func (t Task) Name() string {
	if t.Title != "" {
		return t.Title
	}
	for i, r := range t.Goal {
		if r == '\n' {
			return t.Goal[:i]
		}
	}
	return t.Goal
}

// Tasks lists every focus task, newest change first.
func (c *Client) Tasks(ctx context.Context) ([]Task, error) {
	var list []Task
	err := c.do(ctx, http.MethodGet, "/v1/focus/pipelines", false, nil, &list)
	sort.SliceStable(list, func(i, j int) bool { return list[i].UpdatedAt > list[j].UpdatedAt })
	return list, err
}

// TaskOf finds the task that sessionID belongs to: the task's own session
// or its Q&A session.
func TaskOf(tasks []Task, sessionID string) (Task, bool) {
	if sessionID == "" {
		return Task{}, false
	}
	for _, t := range tasks {
		if t.SessionID == sessionID || (t.QASessionID != "" && t.QASessionID == sessionID) {
			return t, true
		}
	}
	return Task{}, false
}

// TaskList remembers the last tasks read, like ProjectList.
type TaskList = Cached[Task]

// NewTaskList reads the tasks with read (Client.Tasks).
func NewTaskList(read func(context.Context) ([]Task, error)) *TaskList {
	return &Cached[Task]{read: read}
}
