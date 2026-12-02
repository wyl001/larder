//go:build !e2e

// The release build has no dialog stubs: every picker and save dialog is the
// system's own, answered by the user. See stub_e2e.go for the e2e variant.

package main

func stubPick(string) (string, bool) { return "", false }

func stubSave(string) (string, bool) { return "", false }
