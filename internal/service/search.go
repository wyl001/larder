package service

import (
	"context"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

// Search returns one page of the library that matches a query. The keyword is
// folded here, once, in the same way the stored search text was folded when
// the record was written; the store then compares the two literally. A
// keyword made only of spaces is no keyword at all, so an empty search shows
// the same list the navigation would.
//
// The query is not a check of the resources: it reads only what the library
// stored. It never opens a file, looks at a path or goes online, so a result
// list is as available offline as the library itself.
func (l *Library) Search(ctx context.Context, query domain.Query) (domain.Page, error) {
	page, _, err := l.search(ctx, query, false)
	return page, err
}

// SearchWithNavigation reads one page and, when withNavigation is true, the
// navigation snapshot in the same Access callback. The list and the sidebar
// then describe one library moment instead of two reads that a write could
// separate, and a reload pays for one gate acquisition instead of two.
func (l *Library) SearchWithNavigation(ctx context.Context, query domain.Query, withNavigation bool) (domain.Page, Navigation, error) {
	return l.search(ctx, query, withNavigation)
}

func (l *Library) search(ctx context.Context, query domain.Query, withNavigation bool) (domain.Page, Navigation, error) {
	query.Keyword = foldKeyword(query.Keyword)
	if query.Scope == domain.ScopeRecentAdded && query.Since == 0 {
		query.Since = l.now().Add(-domain.RecentWindow).UTC().UnixMilli()
	}
	var page domain.Page
	var navigation Navigation
	err := l.database.Access(ctx, func(session *store.Session) error {
		list, more, err := session.SearchResources(query)
		if err != nil {
			return err
		}
		page.Resources, page.More = list, more
		if more && len(list) > 0 {
			last := domain.CursorFor(list[len(list)-1], query.Sort)
			page.Next = &last
		}
		if withNavigation {
			navigation, err = navigationOf(session, l.now())
		}
		return err
	})
	if err != nil {
		return domain.Page{}, Navigation{}, err
	}
	for i := range page.Resources {
		page.Resources[i].Path = readablePath(page.Resources[i].URI)
	}
	return page, navigation, nil
}

// foldKeyword normalizes a keyword the way searchText folds the stored text:
// trimming the ends and lowercasing. Everything else, including punctuation
// and Chinese characters, is kept as typed, to be matched literally.
func foldKeyword(keyword string) string {
	return strings.ToLower(strings.TrimSpace(keyword))
}

// BackfillSearchText rebuilds the search text of rows written before every
// write path maintained it (stage 03 stored a different shape, and a restore of
// that library keeps those rows). It reports how many rows it rewrote.
//
// The fold is the service's own: doing it in SQL would duplicate the one rule
// that decides what a search matches. Rows that already have text are left
// alone, so a normal launch writes nothing.
func (l *Library) BackfillSearchText(ctx context.Context) (int, error) {
	rewritten := 0
	err := l.database.Access(ctx, func(session *store.Session) error {
		stale, err := session.SearchTextless()
		if err != nil {
			return err
		}
		if len(stale) == 0 {
			return nil
		}
		updates := make(map[string]string, len(stale))
		for _, resource := range stale {
			updates[resource.ID] = searchText(resource.Name, referenceOf(resource), resource.Note)
		}
		if err := session.RebuildSearchTexts(updates); err != nil {
			return err
		}
		rewritten = len(updates)
		return nil
	})
	return rewritten, err
}
