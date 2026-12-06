package tarsserver

import "os"

// claudeCodeFileEditHook is the PreToolUse hook command claude-code-cli
// calls run on Bash (llm.ProviderOptions.ClaudeCodeFileEditHook): this very
// binary's hidden `claude-hook bash`, which refuses file edits made through
// the shell. Empty when the setting is off or the binary cannot be found,
// which adds no hook.
func claudeCodeFileEditHook(enabled bool) string {
	return claudeCodeFileEditHookFor(enabled, os.Executable)
}

func claudeCodeFileEditHookFor(enabled bool, executable func() (string, error)) string {
	if !enabled {
		return ""
	}
	exe, err := executable()
	if err != nil || exe == "" {
		return ""
	}
	return shellQuote(exe) + " claude-hook bash"
}
