package apptool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// FocusTaskManager is the focus_tasks tool's way into the server's focus
// task cleanup (tarsserver/focus_task_cleanup.go): the same functions the
// console's archive and delete buttons use.
type FocusTaskManager interface {
	// List returns the focus tasks on the board, or the archived ones.
	List(ctx context.Context, archived bool) (any, error)
	// Plan returns what archiving or deleting the task would remove, with
	// warnings and the token acting needs.
	Plan(ctx context.Context, sessionID, action string) (any, error)
	// Act archives or deletes the task by the plan the token names.
	Act(ctx context.Context, sessionID, action, token string, force bool, leaveOut []string) (any, error)
	// Unarchive puts an archived task back on the board.
	Unarchive(ctx context.Context, sessionID string) (any, error)
}

type focusTasksInput struct {
	Action    string   `json:"action"`
	SessionID string   `json:"session_id,omitempty"`
	Token     string   `json:"token,omitempty"`
	Force     bool     `json:"force,omitempty"`
	LeaveOut  []string `json:"leave_out,omitempty"`
	Archived  bool     `json:"archived,omitempty"`
}

// NewFocusTasksTool lets a chat list, archive, restore and delete focus
// tasks. Archiving and deleting also remove what the task left: its
// worktree, its local branches, its pull request's remote branch (never
// while the PR is open), its temporary folders and its artifacts. Acting
// takes the token of a plan the tool showed first, so nothing is removed
// that was not listed; a task still working needs force and is stopped
// first.
func NewFocusTasksTool(m FocusTaskManager) Tool {
	return Tool{
		Name: "focus_tasks",
		Description: "Manage focus tasks (the focus board): list them, archive or delete one, or restore an archived one. " +
			"Archive and delete also remove what the task left behind: its worktree (uncommitted changes are lost), its local branches, " +
			"its pull request's remote branch (kept while the PR is open), temporary folders and artifacts. " +
			"Always call action \"plan\" first and show the person the items and warnings; then call \"archive\" or \"delete\" with the plan's token, " +
			"only when the person asked for it. leave_out lists item ids to keep. A task still working (needs_force) is stopped first: " +
			"pass force only after the person confirmed that. Deleting cannot be undone; archiving can (\"unarchive\") but the removed worktree and branches stay gone.",
		Parameters: json.RawMessage(`{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["list","plan","archive","unarchive","delete"]},
    "session_id":{"type":"string","description":"the task's session id (from list)"},
    "plan_action":{"type":"string","enum":["archive","delete"],"description":"with action plan: which plan to show (default archive)"},
    "token":{"type":"string","description":"the token of the plan shown for this action"},
    "force":{"type":"boolean","description":"stop a task that is still working; only after the person confirmed"},
    "leave_out":{"type":"array","items":{"type":"string"},"description":"plan item ids to keep"},
    "archived":{"type":"boolean","description":"with action list: list the archived tasks"}
  },
  "required":["action"],
  "additionalProperties":false
}`),
		Execute: func(ctx context.Context, params json.RawMessage) (Result, error) {
			if m == nil {
				return JSONTextResult(map[string]any{"message": "focus tasks are unavailable on this server"}, true), nil
			}
			var raw struct {
				focusTasksInput
				PlanAction string `json:"plan_action,omitempty"`
			}
			if err := json.Unmarshal(params, &raw); err != nil {
				return JSONTextResult(map[string]any{"message": fmt.Sprintf("invalid arguments: %v", err)}, true), nil
			}
			in := raw.focusTasksInput
			id := strings.TrimSpace(in.SessionID)
			needID := func() (Result, bool) {
				if id == "" {
					return JSONTextResult(map[string]any{"message": "session_id is required"}, true), false
				}
				return Result{}, true
			}
			var out any
			var err error
			switch strings.TrimSpace(in.Action) {
			case "list":
				out, err = m.List(ctx, in.Archived)
			case "plan":
				if res, ok := needID(); !ok {
					return res, nil
				}
				action := strings.TrimSpace(raw.PlanAction)
				if action == "" {
					action = "archive"
				}
				out, err = m.Plan(ctx, id, action)
			case "archive", "delete":
				if res, ok := needID(); !ok {
					return res, nil
				}
				if strings.TrimSpace(in.Token) == "" {
					return JSONTextResult(map[string]any{"message": "call action \"plan\" first and pass its token"}, true), nil
				}
				out, err = m.Act(ctx, id, in.Action, in.Token, in.Force, in.LeaveOut)
			case "unarchive":
				if res, ok := needID(); !ok {
					return res, nil
				}
				out, err = m.Unarchive(ctx, id)
			default:
				return JSONTextResult(map[string]any{"message": "action must be list, plan, archive, unarchive or delete"}, true), nil
			}
			if err != nil {
				return JSONTextResult(map[string]any{"message": err.Error(), "detail": out}, true), nil
			}
			return JSONTextResult(out, false), nil
		},
	}
}
