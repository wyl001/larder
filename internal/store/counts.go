package store

import (
	"errors"
	"fmt"
	"time"

	"github.com/wyl001/larder/internal/domain"
)

// NavigationCounts is the read-only snapshot the sidebar uses to show how
// many resources each scope holds. Counts are global: they do not depend on
// the keyword or filters the list currently applies. Records in the recycle
// bin are counted only by Trash; every other count describes active records.
type NavigationCounts struct {
	Total        int
	Trash        int
	Missing      int
	RecentOpened int
	RecentAdded  int
	ByType       map[string]int
	ByCollection map[string]int
	ByTag        map[string]int
}

// NavigationCounts reads the totals in one place. Each map holds only the
// identifiers that have members; a caller treats a missing key as zero.
func (s *Session) NavigationCounts(now time.Time) (NavigationCounts, error) {
	counts := NavigationCounts{
		ByType:       map[string]int{},
		ByCollection: map[string]int{},
		ByTag:        map[string]int{},
	}
	for _, part := range []struct {
		query string
		args  []any
		set   func(int)
	}{
		{`SELECT count(*) FROM resources WHERE deleted_at IS NULL`, nil, func(v int) { counts.Total = v }},
		{`SELECT count(*) FROM resources WHERE deleted_at IS NOT NULL`, nil, func(v int) { counts.Trash = v }},
		{`SELECT count(*) FROM resources WHERE deleted_at IS NULL AND status = 'MISSING'`, nil, func(v int) { counts.Missing = v }},
		{`SELECT count(*) FROM resources WHERE deleted_at IS NULL AND last_opened_at IS NOT NULL`, nil, func(v int) { counts.RecentOpened = v }},
		{`SELECT count(*) FROM resources WHERE deleted_at IS NULL AND created_at >= ?1`,
			[]any{now.UTC().Add(-domain.RecentWindow).UnixMilli()}, func(v int) { counts.RecentAdded = v }},
	} {
		if err := s.countInto(part.query, part.args, part.set); err != nil {
			return NavigationCounts{}, err
		}
	}
	if err := s.countByKey(`SELECT type, count(*) FROM resources WHERE deleted_at IS NULL GROUP BY type`, counts.ByType); err != nil {
		return NavigationCounts{}, err
	}
	if err := s.countByKey(`SELECT rc.collection_id, count(*) FROM resource_collections rc
		JOIN resources r ON r.id = rc.resource_id
		WHERE r.deleted_at IS NULL GROUP BY rc.collection_id`, counts.ByCollection); err != nil {
		return NavigationCounts{}, err
	}
	if err := s.countByKey(`SELECT rt.tag_id, count(*) FROM resource_tags rt
		JOIN resources r ON r.id = rt.resource_id
		WHERE r.deleted_at IS NULL GROUP BY rt.tag_id`, counts.ByTag); err != nil {
		return NavigationCounts{}, err
	}
	return counts, nil
}

// countInto runs a one-row, one-column count query and passes the value to
// set. It is separate from countByKey because the total has no key.
func (s *Session) countInto(query string, args []any, set func(int)) error {
	rows, err := s.Query(query, args...)
	if err != nil {
		return err
	}
	if len(rows.Values) != 1 || len(rows.Values[0]) != 1 {
		return errors.New("计数查询没有返回一行一列")
	}
	count, ok := rows.Values[0][0].(int64)
	if !ok {
		return fmt.Errorf("计数不是整数：%T", rows.Values[0][0])
	}
	set(int(count))
	return nil
}

// countByKey runs a two-column grouped query and fills out with the key and
// count of each row.
func (s *Session) countByKey(query string, out map[string]int) error {
	rows, err := s.Query(query)
	if err != nil {
		return err
	}
	for _, values := range rows.Values {
		if len(values) != 2 {
			return fmt.Errorf("分组计数返回 %d 列，预期 2 列", len(values))
		}
		key, ok := values[0].(string)
		if !ok {
			return fmt.Errorf("分组计数的键不是字符串：%T", values[0])
		}
		count, ok := values[1].(int64)
		if !ok {
			return fmt.Errorf("分组计数不是整数：%T", values[1])
		}
		out[key] = int(count)
	}
	return nil
}
