package viewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Document struct {
	Path, Relative, Language, Encoding string
	Size                               int64
	ModifiedAt                         time.Time
	Source                             string
	Truncated, Binary                  bool

	lines []string
	spans []span
}

func (d *Document) LineCount() int { return len(d.lines) }
func (d *Document) Line(index int) string {
	if index < 0 || index >= len(d.lines) {
		return ""
	}
	return d.lines[index]
}

func load(ctx context.Context, f *os.File, info os.FileInfo, path, relative string, limit int, plain bool) (*Document, error) {
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return nil, fmt.Errorf("file changed while loading %q", relative)
	}
	d := &Document{Path: path, Relative: relative, Size: info.Size(), ModifiedAt: info.ModTime(), Language: "Plain text", Encoding: "UTF-8"}
	if len(data) > limit {
		d.Truncated = true
		data = data[:limit]
	}
	if bom := []byte{0xef, 0xbb, 0xbf}; bytes.HasPrefix(data, bom) {
		d.Encoding = "UTF-8 BOM"
		data = data[len(bom):]
	}
	if d.Truncated && !utf8.Valid(data) {
		start := len(data) - 1
		for start >= 0 && !utf8.RuneStart(data[start]) && len(data)-start < utf8.UTFMax {
			start--
		}
		if start >= 0 && !utf8.FullRune(data[start:]) {
			data = data[:start]
		}
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		d.Binary, d.Encoding = true, ""
		return d, nil
	}
	d.Source = strings.TrimSuffix(sanitize(string(data)), "\n")
	d.lines = strings.Split(d.Source, "\n")
	d.Language, d.spans = highlight(ctx, filepath.Base(relative), d.Source, plain)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return d, nil
}

func sanitize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)):
			return '�'
		default:
			return r
		}
	}, s)
}

func (d *Document) ValidateLine(line int) error {
	switch {
	case line >= 1 && line <= d.LineCount():
		return nil
	case d.Truncated && line > d.LineCount():
		return fmt.Errorf("line %d is beyond the truncated preview (%d lines)", line, d.LineCount())
	case d.Binary:
		return errors.New("source positions are unavailable for this file")
	default:
		return fmt.Errorf("line %d is outside the preview (1–%d)", line, d.LineCount())
	}
}
