//go:build e2e

// This file is compiled only for end-to-end measurements. It links the
// automation plugin, which a release build leaves out, and lets the
// measurement point the app at a prepared library instead of the user's own.
package main

import (
	"os"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

func init() {
	if dir := os.Getenv("LARDER_DATA_DIR"); dir != "" {
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
}
