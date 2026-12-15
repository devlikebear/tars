package apptool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeFocusTasks struct {
	calls []string
	err   error
}

func (f *fakeFocusTasks) List(_ context.Context, archived bool) (any, error) {
	f.calls = append(f.calls, "list:"+map[bool]string{true: "archived", false: "board"}[archived])
	return []string{"t1"}, f.err
}

func (f *fakeFocusTasks) Plan(_ context.Context, id, action string) (any, error) {
	f.calls = append(f.calls, "plan:"+id+":"+action)
	return map[string]string{"token": "tok"}, f.err
}

func (f *fakeFocusTasks) Act(_ context.Context, id, action, token string, force bool, leaveOut []string) (any, error) {
	f.calls = append(f.calls, "act:"+id+":"+action+":"+token+":"+map[bool]string{true: "force", false: "-"}[force]+":"+strings.Join(leaveOut, ","))
	return map[string]bool{"ok": true}, f.err
}

func (f *fakeFocusTasks) Unarchive(_ context.Context, id string) (any, error) {
	f.calls = append(f.calls, "unarchive:"+id)
	return nil, f.err
}

func TestFocusTasksTool(t *testing.T) {
	m := &fakeFocusTasks{}
	tool := NewFocusTasksTool(m)
	run := func(params string) Result {
		t.Helper()
		res, err := tool.Execute(context.Background(), json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, p := range []string{
		`{"action":"list"}`,
		`{"action":"list","archived":true}`,
		`{"action":"plan","session_id":"s1"}`,
		`{"action":"plan","session_id":"s1","plan_action":"delete"}`,
		`{"action":"delete","session_id":"s1","token":"tok","force":true,"leave_out":["a","b"]}`,
		`{"action":"unarchive","session_id":"s1"}`,
	} {
		if res := run(p); res.IsError {
			t.Fatalf("%s: %s", p, res.Text())
		}
	}
	want := "list:board|list:archived|plan:s1:archive|plan:s1:delete|act:s1:delete:tok:force:a,b|unarchive:s1"
	if got := strings.Join(m.calls, "|"); got != want {
		t.Fatalf("calls = %s", got)
	}

	for name, p := range map[string]string{
		"no token":   `{"action":"archive","session_id":"s1"}`,
		"no id":      `{"action":"plan"}`,
		"bad action": `{"action":"wipe"}`,
		"bad json":   `{"action":1}`,
	} {
		if res := run(p); !res.IsError {
			t.Errorf("%s must be an error", name)
		}
	}
	m.err = errors.New("the cleanup plan changed")
	if res := run(`{"action":"archive","session_id":"s1","token":"x"}`); !res.IsError || !strings.Contains(res.Text(), "plan changed") {
		t.Fatalf("error passes through: %s", res.Text())
	}
	if res, _ := NewFocusTasksTool(nil).Execute(context.Background(), json.RawMessage(`{"action":"list"}`)); !res.IsError {
		t.Fatal("no manager is an error")
	}
}
