package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

// BatchResult reports what a batch operation did. Succeeded counts the
// records it changed; Failed names each record it could not, with the reason,
// so a partially applied batch is visible instead of looking complete.
type BatchResult struct {
	Succeeded int
	Failed    []string
}

// Summary is the notice the window shows after a batch. It names the action,
// the successes and, when something failed, the first few reasons.
func (r BatchResult) Summary(action string) string {
	if len(r.Failed) == 0 {
		return fmt.Sprintf("%s完成：%d 条", action, r.Succeeded)
	}
	shown := r.Failed
	if len(shown) > 3 {
		shown = shown[:3]
	}
	message := fmt.Sprintf("%s完成：成功 %d 条，失败 %d 条（%s）",
		action, r.Succeeded, len(r.Failed), strings.Join(shown, "；"))
	if len(r.Failed) > len(shown) {
		message += "…"
	}
	return message
}

func batchNames(names []string) []string {
	cleaned := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		cleaned = append(cleaned, name)
	}
	return cleaned
}

// DeleteMany moves several records to the recycle bin in one operation. It
// never touches the files they refer to.
func (l *Library) DeleteMany(ctx context.Context, ids []string) BatchResult {
	var result BatchResult
	err := l.database.Access(ctx, func(session *store.Session) error {
		now := l.now()
		for _, id := range ids {
			if err := session.DeleteResource(id, now); err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			result.Succeeded++
		}
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, err.Error())
	}
	return result
}

// AddTagsToMany adds tag names to several records, keeping the tags each one
// already had. A name that does not exist is created once and shared by the
// whole batch.
func (l *Library) AddTagsToMany(ctx context.Context, ids []string, names []string) BatchResult {
	cleaned := batchNames(names)
	var result BatchResult
	if len(cleaned) == 0 {
		return result
	}
	err := l.database.Access(ctx, func(session *store.Session) error {
		tagIDs := make([]string, 0, len(cleaned))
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
			tagIDs = append(tagIDs, tag.ID)
		}
		for _, id := range ids {
			if _, err := session.Get(id); err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			current, err := session.TagsOf(id)
			if err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			merged := make([]string, 0, len(current)+len(tagIDs))
			seen := map[string]bool{}
			for _, tag := range current {
				if !seen[tag.ID] {
					seen[tag.ID] = true
					merged = append(merged, tag.ID)
				}
			}
			for _, tagID := range tagIDs {
				if !seen[tagID] {
					seen[tagID] = true
					merged = append(merged, tagID)
				}
			}
			if err := session.SetResourceTags(id, merged); err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			result.Succeeded++
		}
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, err.Error())
	}
	return result
}

// AddCollectionsToMany adds collections to several records, keeping the ones
// each record already belonged to.
func (l *Library) AddCollectionsToMany(ctx context.Context, ids []string, collectionIDs []string) BatchResult {
	wanted := dedupe(collectionIDs)
	var result BatchResult
	if len(wanted) == 0 {
		return result
	}
	err := l.database.Access(ctx, func(session *store.Session) error {
		for _, id := range ids {
			if _, err := session.Get(id); err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			current, err := session.CollectionsOf(id)
			if err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			merged := make([]string, 0, len(current)+len(wanted))
			seen := map[string]bool{}
			for _, collection := range current {
				if !seen[collection.ID] {
					seen[collection.ID] = true
					merged = append(merged, collection.ID)
				}
			}
			for _, collectionID := range wanted {
				if !seen[collectionID] {
					seen[collectionID] = true
					merged = append(merged, collectionID)
				}
			}
			if err := session.SetResourceCollections(id, merged); err != nil {
				result.Failed = append(result.Failed, batchReason(session, id, err))
				continue
			}
			result.Succeeded++
		}
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, err.Error())
	}
	return result
}

// RefreshMany checks several records and records each result. Missing paths
// are a successful check with a MISSING status; a path that exists but cannot
// be used is reported as a failure for that record.
func (l *Library) RefreshMany(ctx context.Context, ids []string) BatchResult {
	var result BatchResult
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			result.Failed = append(result.Failed, err.Error())
			break
		}
		resource, err := l.Refresh(ctx, id)
		if err != nil {
			name := resource.Name
			if name == "" {
				name = id
			}
			result.Failed = append(result.Failed, name+"："+err.Error())
			continue
		}
		result.Succeeded++
	}
	return result
}

// batchReason names a record that failed. The record is read for its name
// when it still exists; a gone record is named by identifier.
func batchReason(session *store.Session, id string, err error) string {
	name := id
	if resource, getErr := session.Get(id); getErr == nil && resource.Name != "" {
		name = resource.Name
	}
	return name + "：" + err.Error()
}
