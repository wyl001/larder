package ui

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
)

// ViewMode is how the content area shows resources: a compact list for names
// and paths, or a visual grid for images and other card-like resources.
type ViewMode int

const (
	ViewModeList ViewMode = iota
	ViewModeGrid
)

func (m ViewMode) String() string {
	if m == ViewModeGrid {
		return "grid"
	}
	return "list"
}

// workspacePreferences is the small UI-only file kept beside the library. It
// is not product data and is not part of a backup.
type workspacePreferences struct {
	ViewMode      ViewMode
	InspectorOpen bool
}

func defaultPreferences() workspacePreferences {
	return workspacePreferences{ViewMode: ViewModeList, InspectorOpen: true}
}

type preferencesFile struct {
	ViewMode      string `json:"viewMode,omitempty"`
	InspectorOpen *bool  `json:"inspectorOpen,omitempty"`
}

func loadPreferences(path string) workspacePreferences {
	prefs := defaultPreferences()
	if path == "" {
		return prefs
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return prefs
	}
	var file preferencesFile
	if err := json.Unmarshal(data, &file); err != nil {
		return prefs
	}
	if file.ViewMode == "grid" {
		prefs.ViewMode = ViewModeGrid
	}
	if file.InspectorOpen != nil {
		prefs.InspectorOpen = *file.InspectorOpen
	}
	return prefs
}

func savePreferences(path string, prefs workspacePreferences) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(preferencesFile{
		ViewMode:      prefs.ViewMode.String(),
		InspectorOpen: &prefs.InspectorOpen,
	}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ensureUIState marks the window's preferences as settled. The defaults are
// the signals' own values (ensureSignals), so this writes nothing while a view
// is being made; a loaded preference file has already set them.
func (a *App) ensureUIState() {
	a.uiStateReady = true
}

// LoadUIPreferences reads the window's view mode and inspector preference.
// A missing or damaged file leaves the defaults in place.
func (a *App) LoadUIPreferences(path string) {
	a.ensureSignals()
	prefs := loadPreferences(path)
	a.PrefsPath = path
	a.ViewMode.Set(prefs.ViewMode)
	a.InspectorOpen.Set(prefs.InspectorOpen)
	a.uiStateReady = true
}

func (a *App) saveUIPreferences() {
	path := a.PrefsPath
	if path == "" {
		return
	}
	// The file is a few hundred bytes. Saving it here, on the main thread,
	// keeps two quick toggles from racing on the same temporary file and
	// arriving out of order; the write is not on any typing path.
	prefs := workspacePreferences{ViewMode: a.ViewMode.Peek(), InspectorOpen: a.InspectorOpen.Peek()}
	if err := savePreferences(path, prefs); err != nil {
		log.Printf("保存界面偏好失败：%v", err)
	}
}

func (a *App) toggleViewMode(mode ViewMode) {
	if a.ViewMode.Peek() == mode {
		return
	}
	a.ViewMode.Set(mode)
	if mode == ViewModeList {
		// Grid previews are not drawn in the list; releasing them lets a
		// window kept in list mode hold no thumbnail pixels. Returning to the
		// grid decodes the visible cards again.
		a.Thumbs.reset()
		a.thumbs = nil
	}
	a.saveUIPreferences()
}

func (a *App) toggleInspector() {
	a.InspectorOpen.Set(!a.InspectorOpen.Peek())
	a.saveUIPreferences()
}
