package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PathState is the result of looking at a local path now.
type PathState int

const (
	// PathPresent means something exists at the path.
	PathPresent PathState = iota
	// PathMissing means nothing exists at the path.
	PathMissing
	// PathUnreadable means the path exists but cannot be used, as when
	// permissions deny access or the volume is not mounted.
	PathUnreadable
)

// CheckPath looks at path without following it into the file's contents.
// It is called only when the user opens, reveals or refreshes a resource.
func CheckPath(path string) (PathState, error) {
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return PathPresent, nil
	case errors.Is(err, fs.ErrNotExist):
		return PathMissing, nil
	case errors.Is(err, fs.ErrPermission):
		return PathUnreadable, err
	default:
		// Network shares and removable volumes report their own errors;
		// they are not the same as a missing file.
		return PathUnreadable, err
	}
}

// Metadata is what the app records about a local resource when the user
// saves it: enough to recognise the file later without rescanning it, and
// never a copy of its contents.
type Metadata struct {
	Size    int64
	ModTime time.Time
	Ext     string
}

func ReadMetadata(path string) (Metadata, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Metadata{}, err
	}
	return Metadata{
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Ext:     strings.ToLower(filepath.Ext(path)),
	}, nil
}
