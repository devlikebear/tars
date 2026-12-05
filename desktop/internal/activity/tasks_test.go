package activity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/devlikebear/tars/desktop/internal/server"
)

func TestTasks(t *testing.T) {
	var got recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = recorded{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		_, _ = w.Write([]byte(`[
			{"session_id":"old","title":"","goal":"Fix the login\nand more","updated_at":"2026-12-01T00:00:00Z"},
			{"session_id":"new","qa_session_id":"new-qa","title":"Ship it","goal":"x","updated_at":"2026-12-04T00:00:00Z"}
		]`))
	}))
	defer srv.Close()
	list, err := NewClient(server.Config{URL: srv.URL, Token: "user-tok", AdminToken: "admin-tok"}, nil).Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodGet || got.Path != "/v1/focus/pipelines" || got.Auth != "Bearer user-tok" {
		t.Fatalf("listing sent %+v", got)
	}
	if len(list) != 2 || list[0].SessionID != "new" || list[1].SessionID != "old" {
		t.Fatalf("tasks not newest first: %+v", list)
	}
	if list[0].Name() != "Ship it" || list[1].Name() != "Fix the login" {
		t.Fatalf("names = %q, %q", list[0].Name(), list[1].Name())
	}
}

func TestTaskOf(t *testing.T) {
	tasks := []Task{{SessionID: "a", QASessionID: "a-qa"}, {SessionID: "b"}}
	for _, tc := range []struct {
		id   string
		want string
		ok   bool
	}{{"a", "a", true}, {"a-qa", "a", true}, {"b", "b", true}, {"c", "", false}, {"", "", false}} {
		got, ok := TaskOf(tasks, tc.id)
		if ok != tc.ok || got.SessionID != tc.want {
			t.Errorf("TaskOf(%q) = %+v, %v", tc.id, got, ok)
		}
	}
}

func TestTaskListSurvivesFailures(t *testing.T) {
	fail := false
	list := NewTaskList(func(context.Context) ([]Task, error) {
		if fail {
			return nil, context.DeadlineExceeded
		}
		return []Task{{SessionID: "a"}}, nil
	})
	if _, err := list.Get(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	fail = true
	got, err := list.Get(context.Background(), 0)
	if err == nil || len(got) != 1 || len(list.Last()) != 1 {
		t.Fatalf("a failed read took the list away: %+v, %v", got, err)
	}
}
