package apptool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/session"
)

// sessions_history never reads a focus pipeline's own team for a model.
func TestSessionsHistoryRefusesAPrivateSession(t *testing.T) {
	store := session.NewStore(t.TempDir())
	owner, _ := store.Create("a task")
	priv, err := store.CreatePrivate(session.PrivateOwner{OwnerSessionID: owner.ID, Purpose: session.PrivateQA})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{priv.ID, owner.ID} {
		if err := session.AppendMessage(store.TranscriptPath(id), session.Message{Role: "user", Content: "SECRET " + id, Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	tool := NewSessionsHistoryTool(store)
	result, err := tool.Execute(context.Background(), json.RawMessage(`{"session_id":"`+priv.ID+`"}`))
	if err != nil || !result.IsError || strings.Contains(result.Text(), "SECRET") {
		t.Fatalf("private = %s, %v", result.Text(), err)
	}
	result, err = tool.Execute(context.Background(), json.RawMessage(`{"session_id":"`+owner.ID+`"}`))
	if err != nil || result.IsError || !strings.Contains(result.Text(), "SECRET") {
		t.Fatalf("ordinary = %s, %v", result.Text(), err)
	}
}
