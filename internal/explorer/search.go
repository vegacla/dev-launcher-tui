package explorer

import (
	"context"
	"fmt"
	"strings"
)

// Search emits groups of matches and stops after finding one more than limit.
func (s Scope) Search(ctx context.Context, options Options, query string, limit int, emit func([]Entry)) (bool, error) {
	if limit < 1 {
		return false, fmt.Errorf("search limit must be positive")
	}
	query = strings.ToLower(query)
	batch := make([]Entry, 0, min(16, limit))
	count := 0
	var readErr error
	var walk func(string) (bool, error)
	walk = func(dir string) (bool, error) {
		children, err := s.List(ctx, dir, options)
		if err != nil {
			if dir == "." || ctx.Err() != nil {
				return false, err
			}
			if readErr == nil {
				readErr = err
			}
			return false, nil
		}
		for _, entry := range children {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if entry.Directory {
				if stop, err := walk(entry.Relative); stop || err != nil {
					return stop, err
				}
			} else if (!entry.Link || s.FollowSymlinks) && strings.Contains(strings.ToLower(entry.Name), query) {
				if entry.Link {
					f, err := s.OpenFile(entry.Relative)
					if err != nil {
						continue
					}
					f.Close()
				}
				if count == limit {
					return true, nil
				}
				count++
				batch = append(batch, entry)
				if len(batch) == cap(batch) {
					emit(batch)
					batch = make([]Entry, 0, min(16, limit))
				}
			}
		}
		return false, nil
	}
	limited, err := walk(".")
	if err == nil && len(batch) > 0 && ctx.Err() == nil {
		emit(batch)
	}
	if err == nil {
		err = readErr
	}
	return limited, err
}
