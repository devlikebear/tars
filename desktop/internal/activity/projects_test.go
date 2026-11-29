package activity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devlikebear/tars/desktop/internal/server"
)

func TestProjects(t *testing.T) {
	var got recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = recorded{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		_, _ = w.Write([]byte(`{"projects":[
			{"id":"todo","name":"Todo","status":"ready","session_id":"s2","changes":[{"request":"blue","session_id":"s2","at":"2026-11-20T00:00:00Z"}],"board":{"state":"done"}},
			{"id":"lamp","name":"Lamp","status":"starting","board":{"state":"starting"}}
		],"counts":{"done":1},"archived":0}`))
	}))
	defer srv.Close()
	list, err := NewClient(server.Config{URL: srv.URL, Token: "user-tok", AdminToken: "admin-tok"}, nil).Projects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// No limit: every project is needed to match a session; a user token is enough.
	if got.Method != http.MethodGet || got.Path != "/v1/easy/projects" || got.Query != "" || got.Auth != "Bearer user-tok" {
		t.Fatalf("listing sent %+v", got)
	}
	if len(list) != 2 || list[0].ID != "todo" || list[0].Name != "Todo" || list[0].SessionID != "s2" ||
		len(list[0].Changes) != 1 || list[0].Changes[0].SessionID != "s2" || list[1].ID != "lamp" {
		t.Fatalf("projects = %+v", list)
	}
}

func TestProjectOf(t *testing.T) {
	projects := []Project{{ID: "starting"}, {ID: "todo", SessionID: "s3", Changes: []ProjectChange{{SessionID: "s2"}, {SessionID: "s3"}}}}
	for session, want := range map[string]string{"s3": "todo", "s2": "todo", "other": "", "": ""} {
		p, ok := ProjectOf(projects, session)
		if p.ID != want || ok != (want != "") {
			t.Errorf("ProjectOf(%q) = %q, %v; want %q", session, p.ID, ok, want)
		}
	}
}

// An unreadable list keeps what was last read and is not asked for again
// until it is due; a click (maxAge 0) always asks.
func TestProjectListSurvivesFailures(t *testing.T) {
	reads := 0
	var answer []Project
	var failure error
	list := NewProjectList(func(context.Context) ([]Project, error) {
		reads++
		return answer, failure
	})
	get := func(maxAge time.Duration) []Project {
		t.Helper()
		got, err := list.Get(context.Background(), maxAge)
		if err != nil && !errors.Is(err, failure) {
			t.Fatalf("error = %v, want %v", err, failure)
		}
		return got
	}

	failure = errors.New("unreadable")
	if got := get(time.Hour); got != nil || reads != 1 {
		t.Fatalf("never read: %v after %d reads", got, reads)
	}
	if got := get(time.Hour); got != nil || reads != 1 {
		t.Fatalf("a failed read is not repeated before it is due: %v after %d reads", got, reads)
	}
	answer, failure = []Project{{ID: "todo"}}, nil
	if got := get(0); len(got) != 1 || reads != 2 {
		t.Fatalf("fresh read: %v after %d reads", got, reads)
	}
	answer, failure = nil, errors.New("gone again")
	if got := get(0); len(got) != 1 || got[0].ID != "todo" || reads != 3 {
		t.Fatalf("a failure keeps the last list: %v after %d reads", got, reads)
	}
	if got := list.Last(); len(got) != 1 || reads != 3 {
		t.Fatalf("Last = %v after %d reads", got, reads)
	}
}
