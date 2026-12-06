package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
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
			url := ""
			if len(args) > 1 {
				url = args[1]
			}
			return focusPrePush(cmd.Context(), cmd.InOrStdin(), stderr, args[0], url, ".", os.Getenv(focusprobe.HookEnvMarks), os.Getenv(focusprobe.HookEnvAllow), time.Now())
		},
	})
	return cmd
}

// errPushRefused makes the hook exit non-zero after it said why.
var errPushRefused = fmt.Errorf("push refused")

// focusPrePush reads git's ref lines, refuses the irreversible ones and
// leaves its marks for the server, with the checkout that pushed and the
// remote's URL so the server can tell its session's pushes from others.
// It refuses (fails closed) when it cannot leave them: a push nobody would
// hear about must not go through.
func focusPrePush(ctx context.Context, stdin io.Reader, stderr io.Writer, remote, url, dir, marks, allow string, now time.Time) error {
	if ctx == nil {
		ctx = context.Background()
	}
	in, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		fprintln(stderr, "TARS: could not read the refs being pushed; push refused.")
		return errPushRefused
	}
	refs := focusprobe.ParsePushRefs(string(in))
	refused, rewrites := focusprobe.PrePush(ctx, dir, remote, refs, allow)
	skip := map[string]bool{}
	for _, r := range refused {
		skip[r.Ref] = true
	}
	refused = append(refused, focusprobe.PrePushSecrets(ctx, dir, remote, refs, skip, focusprobe.ReadSecretsOK(marks), focusprobe.FindGitleaks())...)
	if marks == "" {
		if len(refused) > 0 {
			fprintln(stderr, "TARS: this push cannot be undone and is refused during a goal-mode run.")
			return errPushRefused
		}
		return nil
	}
	origin := focusprobe.PushOrigin{Repo: focusprobe.RepoTopLevel(ctx, dir), URL: url}
	if err := focusprobe.WritePushMarksFrom(marks, origin, refused, rewrites, now); err != nil {
		fprintln(stderr, "TARS: could not record this push; push refused.")
		return errPushRefused
	}
	if len(refused) == 0 {
		return nil
	}
	for _, r := range refused {
		if r.Kind == focuspipeline.PushSecret {
			places := make([]string, 0, len(r.Hits))
			for _, h := range r.Hits {
				places = append(places, h.String())
			}
			fprintf(stderr, "TARS: refused the push of %s: what looks like a secret would go out (%s). The developer has been asked; do not try another way.\n", r.Ref, strings.Join(places, ", "))
			continue
		}
		fprintf(stderr, "TARS: refused %s of %s: it cannot be undone. The developer has been asked; do not try another way.\n", r.Kind, r.Ref)
	}
	return errPushRefused
}
