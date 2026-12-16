package service

import (
	"context"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

// Counts is the global navigation snapshot shown beside the sidebar scopes.
// A missing map key means zero, so an empty library needs no special shape.
type Counts struct {
	Total        int
	Trash        int
	Missing      int
	RecentOpened int
	RecentAdded  int
	ByType       map[domain.Type]int
	ByCollection map[string]int
	ByTag        map[string]int
}

// Navigation is the collection tree, the tag list and the counts together.
// Reading them in one Access callback keeps the three sides of the sidebar
// describing the same library moment.
type Navigation struct {
	Collections []*CollectionNode
	Tags        []domain.Tag
	Counts      Counts
}

// Navigation returns the navigation snapshot. It does not read resource
// contents, check paths or depend on the current query.
func (l *Library) Navigation(ctx context.Context) (Navigation, error) {
	var navigation Navigation
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		navigation, err = navigationOf(session, l.now())
		return err
	})
	return navigation, err
}

// navigationOf reads the snapshot through session. It is separate so a search
// that also needs the sidebar can read both in one Access callback, and the
// two halves describe the same library moment.
func navigationOf(session *store.Session, now time.Time) (Navigation, error) {
	var navigation Navigation
	flat, err := session.ListCollections()
	if err != nil {
		return Navigation{}, err
	}
	tags, err := session.ListTags()
	if err != nil {
		return Navigation{}, err
	}
	counts, err := session.NavigationCounts(now)
	if err != nil {
		return Navigation{}, err
	}
	navigation.Collections = buildTree(flat)
	navigation.Tags = tags
	navigation.Counts = Counts{
		Total:        counts.Total,
		Trash:        counts.Trash,
		Missing:      counts.Missing,
		RecentOpened: counts.RecentOpened,
		RecentAdded:  counts.RecentAdded,
		ByType:       make(map[domain.Type]int, len(counts.ByType)),
		ByCollection: counts.ByCollection,
		ByTag:        counts.ByTag,
	}
	for kind, count := range counts.ByType {
		navigation.Counts.ByType[domain.Type(kind)] = count
	}
	return navigation, nil
}
