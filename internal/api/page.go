package api

import "errors"

// pageSize is the largest page the API gives.
const pageSize = 100

// errPaging is a paging loop or other nonsense from the server.
var errPaging = errors.New("unexpected paging")

// collect gathers the items of a paged list. fetch returns one page, the
// cursor of the next and an error. A limit of 0 means all. It stops at the
// limit, or when the cursor is null or empty. Any error fails the whole list.
func collect[T any](limit int, fetch func(cursor *string, size int32) ([]T, *string, error)) ([]T, error) {
	all := []T{}
	var cursor *string
	seen := map[string]bool{}
	for {
		size := int32(pageSize)
		if limit > 0 && limit-len(all) < pageSize {
			size = int32(limit - len(all))
		}
		items, next, err := fetch(cursor, size)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if limit > 0 && len(all) >= limit {
			return all[:limit], nil
		}
		if next == nil || *next == "" {
			return all, nil
		}
		// A cursor seen before would loop for ever.
		if seen[*next] {
			return nil, errPaging
		}
		seen[*next] = true
		cursor = next
	}
}
