package store

import (
	"errors"
	"fmt"
)

// NavigationCounts is the read-only snapshot the sidebar uses to show how
// many resources each scope holds. Counts are global: they do not depend on
// the keyword or filters the list currently applies.
type NavigationCounts struct {
	Total        int
	ByType       map[string]int
	ByCollection map[string]int
	ByTag        map[string]int
}

// NavigationCounts reads the totals in one place. Each map holds only the
// identifiers that have members; a caller treats a missing key as zero.
func (s *Session) NavigationCounts() (NavigationCounts, error) {
	counts := NavigationCounts{
		ByType:       map[string]int{},
		ByCollection: map[string]int{},
		ByTag:        map[string]int{},
	}
	if err := s.countInto(`SELECT count(*) FROM resources`, nil, func(v int) {
		counts.Total = v
	}); err != nil {
		return NavigationCounts{}, err
	}
	if err := s.countByKey(`SELECT type, count(*) FROM resources GROUP BY type`, counts.ByType); err != nil {
		return NavigationCounts{}, err
	}
	if err := s.countByKey(`SELECT collection_id, count(*) FROM resource_collections GROUP BY collection_id`, counts.ByCollection); err != nil {
		return NavigationCounts{}, err
	}
	if err := s.countByKey(`SELECT tag_id, count(*) FROM resource_tags GROUP BY tag_id`, counts.ByTag); err != nil {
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
