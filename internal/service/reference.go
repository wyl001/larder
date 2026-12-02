package service

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/platform"
)

// reference is the identity of what the user wants to save, already in the
// form stored by the database.
type reference struct {
	key       string
	uri       string
	platform  string
	canonical string
}

func (r reference) fallbackName() string {
	if r.canonical != "" {
		return filepath.Base(r.canonical)
	}
	return r.uri
}

// resolve turns a draft into its reference, rejecting a type that does not
// match the data the user supplied.
func resolve(draft Draft) (reference, error) {
	switch {
	case draft.Type.Local():
		if strings.TrimSpace(draft.URL) != "" {
			return reference{}, fmt.Errorf("%w：%s不能是网址", domain.ErrInvalid, draft.Type)
		}
		return resolveLocal(draft.Path, draft.Type)
	case draft.Type.Link():
		if strings.TrimSpace(draft.Path) != "" {
			return reference{}, fmt.Errorf("%w：%s需要网址而不是路径", domain.ErrInvalid, draft.Type)
		}
		if draft.Type == domain.TypeURL && strings.TrimSpace(draft.URL) == "" {
			return reference{}, fmt.Errorf("%w：请填写网址", domain.ErrInvalid)
		}
		return resolveWeb(draft.URL)
	default:
		return reference{}, fmt.Errorf("%w：未知资源类型 %q", domain.ErrInvalid, draft.Type)
	}
}

func resolveLocal(path string, kind domain.Type) (reference, error) {
	// Not trimmed: a system picker returns an exact path, and a leading or
	// trailing space can belong to the file name.
	if path == "" {
		return reference{}, fmt.Errorf("%w：请选择%s", domain.ErrInvalid, kind)
	}
	local, err := platform.NewLocalRef(path)
	if err != nil {
		return reference{}, fmt.Errorf("%w：%v", domain.ErrInvalid, err)
	}
	return reference{
		key:       local.Key(),
		uri:       local.URI,
		platform:  local.Platform,
		canonical: local.Canonical,
	}, nil
}

func resolveWeb(raw string) (reference, error) {
	web, err := platform.NewWebRef(raw)
	if err != nil {
		return reference{}, fmt.Errorf("%w：%v", domain.ErrInvalid, err)
	}
	return reference{key: web.Key(), uri: web.URL, platform: "web"}, nil
}

// openResource performs the system request for a saved resource.
func openResource(r domain.Resource) error {
	switch {
	case r.Type.Link():
		return platform.OpenURL(r.URI)
	case r.Type.Local():
		path, err := platform.PathFromURI(r.URI)
		if err != nil {
			return err
		}
		if state, _ := platform.CheckPath(path); state != platform.PathPresent {
			return fmt.Errorf("%w：%s 已不存在，请使用重新定位", domain.ErrUnavailable, path)
		}
		return platform.OpenPath(path)
	default:
		return ErrNothingToOpen
	}
}

// searchText folds the text a search compares against: the name, the
// readable path, the address and the note. It is written whenever those
// change, so a later search never has to read a file or scan the library.
func searchText(name string, ref reference, note string) string {
	parts := []string{name, ref.canonical, ref.uri, note}
	return strings.ToLower(strings.Join(parts, "\n"))
}

// referenceOf reconstructs the stored reference from a resource, so an edit
// can rebuild the search text without renormalizing what the user chose.
func referenceOf(r domain.Resource) reference {
	path, err := platform.PathFromURI(r.URI)
	if err != nil {
		// A web reference: the address is its own identity.
		return reference{key: "web:" + r.URI, uri: r.URI, platform: "web"}
	}
	return reference{
		key:       platform.CurrentPlatform() + ":" + path,
		uri:       r.URI,
		platform:  platform.CurrentPlatform(),
		canonical: path,
	}
}

// metadataJSON describes a local resource as it was when saved: extension,
// size and modification time. It is not a copy of the file, and it never
// decides identity; reference_key does. Web addresses have no metadata.
func metadataJSON(ref reference, kind domain.Type, saved time.Time) string {
	if !kind.Local() || ref.canonical == "" {
		return "{}"
	}
	meta, err := platform.ReadMetadata(ref.canonical)
	if err != nil {
		// The path may vanish between choosing and saving; the record is
		// still valid and will be reported as missing when checked.
		return "{}"
	}
	encoded, err := json.Marshal(struct {
		Extension string `json:"extension"`
		Size      int64  `json:"size"`
		Modified  int64  `json:"modified"`
		Saved     int64  `json:"saved"`
	}{meta.Ext, meta.Size, meta.ModTime.UTC().UnixMilli(), saved.UTC().UnixMilli()})
	if err != nil {
		return "{}"
	}
	return string(encoded)
}
