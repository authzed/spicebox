package proxy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
)

// ApprovalRequest is sent from the checker when a tool needs user approval.
type ApprovalRequest struct {
	ToolName  string
	ToolInput json.RawMessage
	Response  chan bool // true = approve, false = deny
}

// Approver handles interactive approval for tool_use blocks.
// It prompts the user via /dev/tty so it works even when stdin/stdout
// are connected to the child process.
type Approver struct {
	Requests chan ApprovalRequest
}

// NewApprover creates a new approver and starts the prompt loop.
func NewApprover() *Approver {
	a := &Approver{
		Requests: make(chan ApprovalRequest),
	}
	go a.promptLoop()
	return a
}

func (a *Approver) promptLoop() {
	// Open /dev/tty for direct terminal I/O, independent of stdin/stdout.
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		debuglog.Printf("approver: failed to open /dev/tty: %v (approvals will auto-deny)", err)
		for req := range a.Requests {
			req.Response <- false
		}
		return
	}
	defer func() { _ = tty.Close() }()

	reader := bufio.NewReader(tty)

	for req := range a.Requests {
		// Format input compactly.
		inputStr := string(req.ToolInput)
		if len(inputStr) > 300 {
			inputStr = inputStr[:300] + "..."
		}
		var pretty map[string]any
		if json.Unmarshal(req.ToolInput, &pretty) == nil {
			if formatted, err := json.MarshalIndent(pretty, "  ", "  "); err == nil {
				inputStr = string(formatted)
				if len(inputStr) > 300 {
					inputStr = inputStr[:300] + "..."
				}
			}
		}

		_, _ = fmt.Fprintf(tty, "\n\033[1;33m⚡ Approve tool call: %s\033[0m\n", req.ToolName)
		_, _ = fmt.Fprintf(tty, "  %s\n", inputStr)
		_, _ = fmt.Fprintf(tty, "\033[1m[y]es / [n]o: \033[0m")

		line, _ := reader.ReadString('\n')
		answer := strings.TrimSpace(strings.ToLower(line))

		approved := answer == "y" || answer == "yes"
		if approved {
			_, _ = fmt.Fprintf(tty, "\033[32m✓ Approved\033[0m\n\n")
		} else {
			_, _ = fmt.Fprintf(tty, "\033[31m✗ Denied\033[0m\n\n")
		}

		req.Response <- approved
	}
}
