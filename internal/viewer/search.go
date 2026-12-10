package viewer

import (
	"context"
	"regexp"
)

type Match struct{ Start, End uint32 }

func (d *Document) Find(query string, caseSensitive bool) []Match {
	return d.FindContext(context.Background(), query, caseSensitive)
}

func (d *Document) FindContext(ctx context.Context, query string, caseSensitive bool) []Match {
	if query == "" || d.Binary {
		return nil
	}
	pattern := regexp.QuoteMeta(query)
	if !caseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	var hits []Match
	for offset := 0; offset < len(d.Source); {
		if ctx.Err() != nil {
			return nil
		}
		rangeAt := re.FindStringIndex(d.Source[offset:])
		if rangeAt == nil {
			break
		}
		hits = append(hits, Match{uint32(offset + rangeAt[0]), uint32(offset + rangeAt[1])})
		offset += rangeAt[1]
	}
	return hits
}

func (d *Document) Position(offset uint32) (line, column int) {
	line = 1
	for i, source := range d.lines {
		if uint32(len(source)) >= offset {
			return i + 1, int(offset)
		}
		offset -= uint32(len(source) + 1)
	}
	return len(d.lines), 0
}
