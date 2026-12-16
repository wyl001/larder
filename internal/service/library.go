// Package service holds the application's rules for saving, editing and
// checking resources. It owns ordering, validation and de-duplication; the
// store owns SQL and the platform package owns system calls.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/platform"
	"github.com/wyl001/larder/internal/store"
)

// Library applies the resource rules. Every write runs inside one
// store.Access callback, so the check that decides what to write and the
// write itself cannot be separated by another operation.
type Library struct {
	database *store.Store
	now      func() time.Time
	newID    func() string
}

// New returns a Library over database.
func New(database *store.Store) *Library {
	return &Library{database: database, now: storedNow, newID: randomID}
}

// Now is the clock the service reads, so a caller can name a file after the
// moment the app considers current instead of calling time.Now separately.
func (l *Library) Now() time.Time { return l.now() }

// storedNow is the clock the service writes with. Timestamps are stored as
// UTC milliseconds, so the value a caller sees for a new record equals the
// one read back from the database.
func storedNow() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func randomID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// A timestamp fallback keeps the app working; the ID stays unique
		// enough for a local library, and the error would only occur when
		// the system cannot provide randomness at all.
		return fmt.Sprintf("r-%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Draft is what the user filled in before saving.
type Draft struct {
	Type domain.Type
	Name string
	Note string
	// Path is set for local resources (file, folder, image, video).
	Path string
	// URL is set for web resources (URL, Git repository).
	URL string
}

// SaveResult reports what Save did, so the window can say so without asking
// the store again.
type SaveResult struct {
	Resource domain.Resource
	Created  bool
}

// ErrNothingToOpen reports that a resource has no reference this computer
// can open.
var ErrNothingToOpen = errors.New("没有可打开的资源")

// Save creates a resource, or returns the record that already has the same
// reference. A duplicate keeps the original title and note: the user
// confirmed that saving an existing reference must not overwrite them.
func (l *Library) Save(ctx context.Context, draft Draft) (SaveResult, error) {
	return l.saveWithMetadata(ctx, draft, "{}")
}

// saveWithMetadata is Save with the stored metadata already decided. A local
// resource keeps the file description Save records; a web resource uses what
// the caller learned about the page.
func (l *Library) saveWithMetadata(ctx context.Context, draft Draft, metadata string) (SaveResult, error) {
	reference, err := resolve(draft)
	if err != nil {
		return SaveResult{}, err
	}
	name := strings.TrimSpace(draft.Name)
	if name == "" {
		name = reference.fallbackName()
	}
	note := strings.TrimSpace(draft.Note)

	var result SaveResult
	err = l.database.Access(ctx, func(session *store.Session) error {
		// The time is taken inside the callback: a task that waited for the
		// gate must not write a time older than one already stored.
		now := l.now()
		if metadata == "" || metadata == "{}" {
			metadata = metadataJSON(reference, draft.Type, now)
		}
		candidate := store.NewResource{
			Resource: domain.Resource{
				ID:        l.newID(),
				Type:      draft.Type,
				Name:      name,
				URI:       reference.uri,
				Path:      reference.canonical,
				Note:      note,
				Status:    domain.StatusUnknown,
				CreatedAt: now,
				UpdatedAt: now,
			},
			ReferenceKey:   reference.key,
			SourcePlatform: reference.platform,
			Metadata:       metadata,
			SearchText:     searchText(name, reference, note),
		}
		existing, found, err := session.FindByReference(reference.key)
		if err != nil {
			return err
		}
		if found {
			if existing.DeletedAt != nil {
				// The same reference is in the recycle bin. Saving it again
				// means the user wants it back, so it is restored rather than
				// duplicated; the record keeps its original name and note.
				if err := session.RestoreResource(existing.ID); err != nil {
					return err
				}
				existing.DeletedAt = nil
			}
			result = SaveResult{Resource: existing, Created: false}
			return nil
		}
		if err := session.InsertResource(candidate); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				// Another writer took the reference between the lookup and
				// the insert; the lookup is the only way to learn which
				// record owns it now.
				existing, found, err := session.FindByReference(reference.key)
				if err != nil {
					return err
				}
				if found {
					if existing.DeletedAt != nil {
						if err := session.RestoreResource(existing.ID); err != nil {
							return err
						}
						existing.DeletedAt = nil
					}
					result = SaveResult{Resource: existing, Created: false}
					return nil
				}
			}
			return err
		}
		result = SaveResult{Resource: candidate.Resource, Created: true}
		return nil
	})
	return result, err
}

// Edit changes the fields the user may change in place: the title and the
// note. The reference is changed only by Relocate.
func (l *Library) Edit(ctx context.Context, id, name, note string) (domain.Resource, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Resource{}, fmt.Errorf("%w：名称不能为空", domain.ErrInvalid)
	}
	note = strings.TrimSpace(note)
	var updated domain.Resource
	err := l.database.Access(ctx, func(session *store.Session) error {
		current, err := session.Get(id)
		if err != nil {
			return err
		}
		now := l.now()
		// The reference is unchanged by an edit, so its URI, path and note
		// are all this record has; rebuild the search text from them.
		text := searchText(name, referenceOf(current), note)
		if err := session.UpdateDetails(id, name, note, now, text); err != nil {
			return err
		}
		updated, err = session.Get(id)
		updated.Path = readablePath(updated.URI)
		return err
	})
	return updated, err
}

// Delete moves a saved reference to the recycle bin. It never deletes, moves
// or recycles the file itself; the user confirmed that rule. The record keeps
// its note, collections and tags, so Restore brings all of them back.
func (l *Library) Delete(ctx context.Context, id string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		return session.DeleteResource(id, l.now())
	})
}

// RestoreDeleted takes a record out of the recycle bin.
func (l *Library) RestoreDeleted(ctx context.Context, id string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		return session.RestoreResource(id)
	})
}

// Purge permanently removes one record that is already in the recycle bin.
func (l *Library) Purge(ctx context.Context, id string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		return session.PurgeResource(id)
	})
}

// EmptyTrash permanently removes every record in the recycle bin and reports
// how many were removed.
func (l *Library) EmptyTrash(ctx context.Context) (int, error) {
	var removed int
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		removed, err = session.PurgeDeleted()
		return err
	})
	return removed, err
}

// Relocate points an existing record at a new local path. The record keeps
// its identifier, note, collections and tags; a new path that another record
// already uses is reported as a conflict instead of merging the two.
func (l *Library) Relocate(ctx context.Context, id, path string) (domain.Resource, error) {
	reference, err := resolveLocal(path, domain.TypeFile)
	if err != nil {
		return domain.Resource{}, err
	}
	if state, statErr := platform.CheckPath(reference.canonical); state != platform.PathPresent {
		if statErr != nil {
			return domain.Resource{}, fmt.Errorf("%w：%v", domain.ErrInvalid, statErr)
		}
		return domain.Resource{}, fmt.Errorf("%w：所选路径不存在", domain.ErrInvalid)
	}
	var updated domain.Resource
	err = l.database.Access(ctx, func(session *store.Session) error {
		current, err := session.Get(id)
		if err != nil {
			return err
		}
		// Relocating is for paths this computer can open. A web record keeps
		// its address; turning it into a file reference would leave its type
		// and its reference disagreeing.
		if current.Type.Link() {
			return fmt.Errorf("%w：网址收藏不能重新定位到本地路径", domain.ErrInvalid)
		}
		// The version is read inside the callback, so two tasks cannot
		// publish an edit time older than one already written.
		now := l.now()
		if current.URI == reference.uri {
			// The same path chosen again: nothing to change, and no conflict
			// against the record itself. The readable path is filled like
			// every other returned resource.
			updated = current
			updated.Path = readablePath(updated.URI)
			return nil
		}
		if err := session.Relocate(id, current.URI, reference.uri, reference.key, reference.platform,
			searchText(current.Name, reference, current.Note), now, now); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				// Name the record that holds the reference, so the message
				// tells the user which of two records to keep.
				if owner, found, findErr := session.FindByReference(reference.key); findErr == nil && found {
					return fmt.Errorf("%w：该位置已被「%s」收藏", domain.ErrConflict, owner.Name)
				}
			}
			return err
		}
		updated, err = session.Get(id)
		updated.Path = readablePath(updated.URI)
		return err
	})
	return updated, err
}

// Refresh checks the resource now, as the user asked, and records the
// result. Only this call, Open and Reveal look at a path: the app never
// scans the library at startup.
func (l *Library) Refresh(ctx context.Context, id string) (domain.Resource, error) {
	var current domain.Resource
	if err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		current, err = session.Get(id)
		return err
	}); err != nil {
		return domain.Resource{}, err
	}

	status, checkErr := checkResource(current)
	applied, err := l.recordStatus(ctx, current, status)
	if err != nil {
		return domain.Resource{}, err
	}
	if !applied {
		// The record changed while the check ran, so its result is about a
		// reference the user no longer has. The newer state wins.
		return l.Get(ctx, current.ID)
	}
	updated, err := l.Get(ctx, current.ID)
	if err != nil {
		return domain.Resource{}, err
	}
	if checkErr != nil && updated.Status == domain.StatusUnavailable {
		// The path exists but cannot be used: report why, without calling it
		// missing, so the user can act on the actual reason.
		return updated, fmt.Errorf("%w：%v", domain.ErrUnavailable, checkErr)
	}
	return updated, nil
}

func checkResource(r domain.Resource) (domain.Status, error) {
	if r.Type.Link() {
		// A web address is not fetched here: the app does not go online to
		// draw a list, and a site that refuses a request is not a missing
		// resource.
		return domain.StatusActive, nil
	}
	path, err := platform.PathFromURI(r.URI)
	if err != nil {
		return domain.StatusUnavailable, err
	}
	switch state, statErr := platform.CheckPath(path); state {
	case platform.PathPresent:
		return domain.StatusActive, nil
	case platform.PathMissing:
		return domain.StatusMissing, statErr
	default:
		return domain.StatusUnavailable, statErr
	}
}

// Open asks the system to open the resource and records the access time.
// Success means the system accepted the request, not that an application
// finished loading it.
func (l *Library) Open(ctx context.Context, id string) error {
	var resource domain.Resource
	if err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		resource, err = session.Get(id)
		return err
	}); err != nil {
		return err
	}
	if err := openResource(resource); err != nil {
		return err
	}
	// Opening is a user action, so the path is checked before the request:
	// a missing file is reported as missing rather than as an open failure.
	if err := l.database.Access(ctx, func(session *store.Session) error {
		return session.MarkOpened(resource.ID, l.now())
	}); err != nil {
		return err
	}
	return nil
}

// Reveal shows a local resource in the system file manager.
func (l *Library) Reveal(ctx context.Context, id string) error {
	var resource domain.Resource
	if err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		resource, err = session.Get(id)
		return err
	}); err != nil {
		return err
	}
	if resource.Type.Link() {
		return fmt.Errorf("%w：网址没有本地位置", domain.ErrInvalid)
	}
	path, err := platform.PathFromURI(resource.URI)
	if err != nil {
		return err
	}
	return platform.Reveal(path)
}

// Get reads one resource for the window, with its path rendered readably.
func (l *Library) Get(ctx context.Context, id string) (domain.Resource, error) {
	var resource domain.Resource
	if err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		resource, err = session.Get(id)
		return err
	}); err != nil {
		return domain.Resource{}, err
	}
	resource.Path = readablePath(resource.URI)
	return resource, nil
}

// readablePath renders a stored reference as a local path, empty when the
// reference is a web address.
func readablePath(uri string) string {
	path, err := platform.PathFromURI(uri)
	if err != nil {
		return ""
	}
	return path
}

// recordStatus writes a check result made for an earlier version of the
// record, reporting whether the record still matched. Refresh uses it, and
// a test can call it with a stale copy to prove a late result is refused.
func (l *Library) recordStatus(ctx context.Context, stale domain.Resource, status domain.Status) (bool, error) {
	var applied bool
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		applied, err = session.UpdateStatus(stale.ID, stale.URI, stale.UpdatedAt, status, l.now())
		return err
	})
	return applied, err
}
