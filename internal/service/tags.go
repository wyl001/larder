package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

// Tags returns every tag, ordered by name.
func (l *Library) Tags(ctx context.Context) ([]domain.Tag, error) {
	var list []domain.Tag
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		list, err = session.ListTags()
		return err
	})
	return list, err
}

// CreateTag adds a tag. A name that already exists is reused rather than
// reported as a failure: tags are labels, and the user means the same label.
func (l *Library) CreateTag(ctx context.Context, name string) (domain.Tag, bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Tag{}, false, fmt.Errorf("%w：标签名称不能为空", domain.ErrInvalid)
	}
	var tag domain.Tag
	created := false
	err := l.database.Access(ctx, func(session *store.Session) error {
		existing, found, err := session.FindTagByName(name)
		if err != nil {
			return err
		}
		if found {
			tag = existing
			return nil
		}
		tag = domain.Tag{ID: l.newID(), Name: name}
		if err := session.InsertTag(tag); err != nil {
			if !errors.Is(err, domain.ErrConflict) {
				return err
			}
			// Another writer took the name first; the lookup finds its row.
			existing, found, err := session.FindTagByName(name)
			if err != nil {
				return err
			}
			if found {
				tag = existing
				return nil
			}
			// The name was taken but its row cannot be read back, which only
			// happens if the database changed under this transaction's feet.
			return fmt.Errorf("%w：标签「%s」已存在但无法读取", domain.ErrConflict, name)
		}
		created = true
		return nil
	})
	return tag, created, err
}

// RenameTag changes a tag's name; a name used by another tag is a conflict.
func (l *Library) RenameTag(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w：标签名称不能为空", domain.ErrInvalid)
	}
	return l.database.Access(ctx, func(session *store.Session) error {
		return session.RenameTag(id, name)
	})
}

// DeleteTag removes a tag and its associations, keeping the resources.
func (l *Library) DeleteTag(ctx context.Context, id string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		return session.DeleteTag(id)
	})
}

// SetResourceTags replaces a resource's tags, creating any tag name that does
// not exist yet, so the detail panel can accept new labels directly.
func (l *Library) SetResourceTags(ctx context.Context, resourceID string, names []string) ([]domain.Tag, error) {
	cleaned := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		cleaned = append(cleaned, name)
	}
	var result []domain.Tag
	err := l.database.Access(ctx, func(session *store.Session) error {
		if _, err := session.Get(resourceID); err != nil {
			return err
		}
		ids := make([]string, 0, len(cleaned))
		for _, name := range cleaned {
			tag, found, err := session.FindTagByName(name)
			if err != nil {
				return err
			}
			if !found {
				tag = domain.Tag{ID: l.newID(), Name: name}
				if err := session.InsertTag(tag); err != nil {
					if !errors.Is(err, domain.ErrConflict) {
						return err
					}
					tag, found, err = session.FindTagByName(name)
					if err != nil {
						return err
					}
					if !found {
						return fmt.Errorf("%w：标签「%s」已存在但无法读取", domain.ErrConflict, name)
					}
				}
			}
			ids = append(ids, tag.ID)
		}
		if err := session.SetResourceTags(resourceID, ids); err != nil {
			return err
		}
		var err error
		result, err = session.TagsOf(resourceID)
		return err
	})
	return result, err
}

// TagsOf lists the tags a resource carries.
func (l *Library) TagsOf(ctx context.Context, resourceID string) ([]domain.Tag, error) {
	var list []domain.Tag
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		list, err = session.TagsOf(resourceID)
		return err
	})
	return list, err
}

// Details loads the collections and tags of one resource for the detail
// panel, so the panel does not run a query per field.
func (l *Library) Details(ctx context.Context, id string) (domain.Resource, []domain.Collection, []domain.Tag, error) {
	var (
		resource    domain.Resource
		collections []domain.Collection
		tags        []domain.Tag
	)
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		if resource, err = session.Get(id); err != nil {
			return err
		}
		if collections, err = session.CollectionsOf(id); err != nil {
			return err
		}
		tags, err = session.TagsOf(id)
		return err
	})
	if err != nil {
		return domain.Resource{}, nil, nil, err
	}
	resource.Path = readablePath(resource.URI)
	return resource, collections, tags, nil
}
