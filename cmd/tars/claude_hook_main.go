package main

import (
	"io"

	"github.com/devlikebear/tars/internal/bashedithook"
	"github.com/devlikebear/tars/internal/procscope"
	"github.com/spf13/cobra"
)

// exitCodeError ends the process with code and prints nothing more: the
// command already said what it had to.
type exitCodeError struct{ code int }

func (e exitCodeError) Error() string { return "exit status" }

// newClaudeHookCommand is `tars claude-hook`, the Claude Code hooks a
// claude-code-cli turn's settings point at (pkg/llm, --settings). Hidden:
// nobody types them.
func newClaudeHookCommand(stderr io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "claude-hook",
		Short:  "Commands Claude Code hooks run during a claude-code-cli turn",
		Hidden: true,
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "bash",
		Short: "Refuse a Bash command that edits a file the shell way (PreToolUse hook)",
		Args:  cobra.NoArgs,
		// The exit code and stderr are the hook's answer to Claude Code.
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if code := bashedithook.Run(cmd.InOrStdin(), stderr); code != 0 {
				return exitCodeError{code: code}
			}
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "shell",
		Short: "Join the turn's process scope, then run the command (CLAUDE_CODE_SHELL_PREFIX)",
		// Claude Code passes the whole command as one argument; nothing in
		// it is a flag of ours.
		DisableFlagParsing: true,
		SilenceUsage:       true,
		RunE: func(_ *cobra.Command, args []string) error {
			return runShellPrefix(args)
		},
	})
	return cmd
}

// runShellPrefix joins the scope and becomes the command's shell; it returns
// only when it could not. A variable so tests do not replace themselves.
var runShellPrefix = procscope.RunShellPrefix
