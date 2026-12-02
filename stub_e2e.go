//go:build e2e

// This file is compiled only for end-to-end runs. The system's open and save
// dialogs cannot be answered by the automation socket, so a run may prepare
// their answers instead of a person clicking them:
//
//	LARDER_DIALOG_QUEUE=<file>  one answer per line, used in order
//
// Each picker or save dialog takes the next line and rewrites the queue with
// the remaining ones, so the driver can answer a sequence of dialogs without
// restarting the app. An empty queue or an empty line means "cancel", which is
// the same answer the user gets from Cancel in the real dialog.
//
// Nothing here reaches a release build: `go tool mygo build` compiles without
// the e2e tag, as the stage 05 verification already checks for the automation
// plugin.
package main

import (
	"os"
	"strings"
)

// nextDialogAnswer takes the first line of the queue, if a queue is set.
func nextDialogAnswer() (string, bool) {
	path := os.Getenv("LARDER_DIALOG_QUEUE")
	if path == "" {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	lines := strings.SplitN(string(data), "\n", 2)
	answer := strings.TrimSpace(lines[0])
	rest := ""
	if len(lines) > 1 {
		rest = lines[1]
	}
	os.WriteFile(path, []byte(rest), 0o600)
	return answer, true
}

func stubPick(kind string) (string, bool) { return nextDialogAnswer() }

func stubSave(suggested string) (string, bool) { return nextDialogAnswer() }
