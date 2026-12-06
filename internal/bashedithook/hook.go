package bashedithook

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// BlockExit is the exit code Claude Code reads as "refuse this tool call and
// show stderr to the model".
const BlockExit = 2

// maxInput bounds what the hook reads from stdin.
const maxInput = 1 << 20

type hookInput struct {
	ToolName  string `json:"tool_name"`
	Cwd       string `json:"cwd"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

// Run reads a PreToolUse hook's JSON from stdin and returns the exit code:
// BlockExit with the reason on stderr when the Bash command is refused, 0
// otherwise. Input it cannot read is allowed.
func Run(stdin io.Reader, stderr io.Writer) int {
	data, err := io.ReadAll(io.LimitReader(stdin, maxInput))
	if err != nil {
		return 0
	}
	var in hookInput
	if err := json.Unmarshal(data, &in); err != nil {
		return 0
	}
	if name := strings.TrimSpace(in.ToolName); name != "" && name != "Bash" {
		return 0
	}
	reason, blocked := Check(in.ToolInput.Command, in.Cwd)
	if !blocked {
		return 0
	}
	_, _ = fmt.Fprintln(stderr, reason)
	return BlockExit
}
