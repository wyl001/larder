package ui

import "time"

// formatTime renders a stored time in the local zone; the library stores UTC
// so the display is the only place a time zone matters.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func formatOptional(t *time.Time, empty string) string {
	if t == nil || t.IsZero() {
		return empty
	}
	return formatTime(*t)
}
