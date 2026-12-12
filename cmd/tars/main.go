package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/devlikebear/tars/internal/buildinfo"
	"github.com/devlikebear/tars/internal/envloader"
	"github.com/spf13/cobra"
)

func main() {
	bootstrapEnv()
	runOnMainThread(func() {
		// Exit here, inside fn: on macOS mainthread.Init calls os.Exit(0)
		// as soon as fn returns, so a code set for after it never reached
		// the caller and every failing command exited 0 — git's pre-push
		// hook and Claude Code's hooks included.
		os.Exit(exitStatus(newRootCommand(os.Stdin, os.Stdout, os.Stderr).Execute(), os.Stderr))
	})
}

// exitStatus turns the root command's error into the process's exit code,
// printing the error unless the command chose its own code.
func exitStatus(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var coded exitCodeError
	if errors.As(err, &coded) {
		return coded.code
	}
	_, _ = fmt.Fprintln(stderr, err)
	return 1
}

func bootstrapEnv() {
	envloader.Load(".env", ".env.secret")
}

func newRootCommand(stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	clientOpts := defaultClientOptions()
	showVersion := false
	cmd := &cobra.Command{
		Use:   "tars",
		Short: "Web console and automation CLI for tars",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if showVersion {
				_, err := fmt.Fprintln(stdout, buildinfo.Summary())
				return err
			}
			if clientOpts.message != "" {
				return clientCommandRunner(cmd.Context(), stdin, stdout, stderr, clientOpts)
			}
			return consoleCommandRunner(cmd.Context(), stdout, stderr, clientOpts)
		},
	}
	// Wire stdin so subcommands using cmd.InOrStdin() (e.g. `tars init
	// reset`'s confirmation prompt) read from the caller-supplied
	// reader rather than os.Stdin. Without this, programmatic invokers
	// (tests, scripted automation) couldn't pipe answers in.
	cmd.SetIn(stdin)
	bindClientFlags(cmd, &clientOpts)
	cmd.Flags().BoolVar(&showVersion, "version", false, "print version and exit")
	cmd.AddCommand(newInitCommand(stdout, stderr))
	cmd.AddCommand(newOnboardCommand(stdout, stderr))
	cmd.AddCommand(newDoctorCommand(stdout, stderr))
	cmd.AddCommand(newServiceCommand(stdout, stderr))
	cmd.AddCommand(newServeCommand(stdout, stderr))
	cmd.AddCommand(newStatusCommand(stdout, stderr))
	cmd.AddCommand(newHealthCommand(stdout, stderr))
	cmd.AddCommand(newCronCommand(stdout, stderr))
	cmd.AddCommand(newApproveCommand(stdout, stderr))
	cmd.AddCommand(newAuthCommand(stdin, stdout, stderr))
	cmd.AddCommand(newRemoteCommand(stdout, stderr))
	cmd.AddCommand(newAssistantCommand(stdout, stderr))
	cmd.AddCommand(newSkillCommand(stdout, stderr))
	cmd.AddCommand(newPluginCommand(stdout, stderr))
	cmd.AddCommand(newMCPCommand(stdout, stderr))
	cmd.AddCommand(newTemplateCommand(stdout, stderr))
	cmd.AddCommand(newTaskCommand(stdout, stderr))
	cmd.AddCommand(newFocusCommand(stderr))
	cmd.AddCommand(newClaudeHookCommand(stderr))
	cmd.AddCommand(newInitiativeCommand(stdout, stderr))
	cmd.AddCommand(newEmbedCommand(stdout))
	cmd.AddCommand(newMemoryCommand(stdout))
	cmd.AddCommand(newPackCommand(stdin, stdout, stderr))
	cmd.AddCommand(newUpdateCommand(stdin, stdout, stderr))
	cmd.AddCommand(newVersionCommand(stdout))
	return cmd
}

func newVersionCommand(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print build version",
		RunE: func(_ *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(stdout, buildinfo.Summary())
			return err
		},
	}
}
