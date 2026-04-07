package lifecycle

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/authzed/spicebox/internal/debuglog"
)

const commandFileTemplate = `---
name: spicebox-grant
description: Grant additional permissions to the current SpiceBox session
allowed-tools:
  - Bash
---

The user wants to grant additional permissions to their SpiceBox session.

Take the user's permission description from $ARGUMENTS and execute the following steps.

If $ARGUMENTS is empty, ask the user what they'd like to grant. When prompting,
note that SpiceBox grants control **tool and network access only** — for example,
running specific commands (e.g., "npm test"), accessing MCP tools (e.g., Linear),
or fetching specific domains. File system path permissions cannot be changed
at runtime.

IMPORTANT: You MUST pass the user's words exactly as provided. Do NOT
interpret, expand, or modify the permission description.

Step 1 — Prepare the grant:

Construct a JSON object with the user's prompt properly escaped
(handle quotes, backslashes, and special characters), then run:

curl -s -X POST http://127.0.0.1:%d/grant/prepare \
  -H "Content-Type: application/json" \
  --data-binary @- <<'PAYLOAD'
{"token": "%s", "prompt": "<user's prompt, JSON-escaped>"}
PAYLOAD

Show the user the "summary" field from the response. This is what
will be granted if they approve.

If the response contains "sandbox_warnings", show them prominently
to the user — these permissions will be granted in SpiceDB but blocked
by the OS sandbox. The user may need to restart SpiceBox to include
these paths in the sandbox profile.

If the response contains an "error" field, show it and stop.

Step 2 — Confirm the grant:

Using the "signed_grant" value from the prepare response, run:

curl -s -X POST http://127.0.0.1:%d/grant/confirm \
  -H "Content-Type: application/json" \
  --data-binary @- <<'PAYLOAD'
{"signed_grant": "<value from prepare response>"}
PAYLOAD

You will be asked to confirm this command. This is expected — the user
must approve the permission grant.

Show the user the final "granted" list from the response.

If any step returns an error, show the error message to the user.
`

func InstallCommandFile(cwd string, port int, sessionToken string) error {
	dir := filepath.Join(cwd, ".claude", "commands")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create commands dir: %w", err)
	}

	content := fmt.Sprintf(commandFileTemplate, port, sessionToken, port)
	path := filepath.Join(dir, "spicebox-grant.md")

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write command file: %w", err)
	}

	debuglog.Printf("installed command file: %s", path)
	return nil
}

func UninstallCommandFile(cwd string) {
	path := filepath.Join(cwd, ".claude", "commands", "spicebox-grant.md")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		debuglog.Printf("failed to remove command file: %v", err)
	} else {
		debuglog.Printf("removed command file: %s", path)
	}
}

func CommandFilePath(cwd string) string {
	return filepath.Join(cwd, ".claude", "commands", "spicebox-grant.md")
}
