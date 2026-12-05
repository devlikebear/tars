package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/spf13/cobra"
)

// newFocusCommand is `tars focus`, the commands git's hooks call back into
// during a focus pipeline's turn (internal/tarsserver/focus_irreversible.go).
// Hidden: nobody types them.
func newFocusCommand(stderr io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "focus",
		Short:  "Commands git hooks run during a focus pipeline's turn",
		Hidden: true,
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "pre-push <remote> [url]",
		Short: "Refuse an irreversible push (git's pre-push hook)",
		Args:  cobra.RangeArgs(1, 2),
		// Its exit code is the hook's answer; cobra's usage text would only
		// confuse the agent reading git's output.
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return focusPrePush(cmd.Context(), cmd.InOrStdin(), stderr, args[0], ".", os.Getenv(focusprobe.HookEnvMarks), os.Getenv(focusprobe.HookEnvAllow), time.Now())
		},
	})
	return cmd
}

// errPushRefused makes the hook exit non-zero after it said why.
var errPushRefused = fmt.Errorf("push refused")

// focusPrePush reads git's ref lines, refuses the irreversible ones and
// leaves its marks for the server. It refuses (fails closed) when it cannot
// leave them: a push nobody would hear about must not go through.
func focusPrePush(ctx context.Context, stdin io.Reader, stderr io.Writer, remote, dir, marks, allow string, now time.Time) error {
	if ctx == nil {
		ctx = context.Background()
	}
	in, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		fprintln(stderr, "TARS: could not read the refs being pushed; push refused.")
		return errPushRefused
	}
	refused, rewrites := focusprobe.PrePush(ctx, dir, remote, focusprobe.ParsePushRefs(string(in)), allow)
	if marks == "" {
		if len(refused) > 0 {
			fprintln(stderr, "TARS: this push cannot be undone and is refused during a goal-mode run.")
			return errPushRefused
		}
		return nil
	}
	if err := focusprobe.WritePushMarks(marks, refused, rewrites, now); err != nil {
		fprintln(stderr, "TARS: could not record this push; push refused.")
		return errPushRefused
	}
	if len(refused) == 0 {
		return nil
	}
	for _, r := range refused {
		fprintf(stderr, "TARS: refused %s of %s: it cannot be undone. The developer has been asked; do not try another way.\n", r.Kind, r.Ref)
	}
	return errPushRefused
}
