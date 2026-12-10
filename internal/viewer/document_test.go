package viewer_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
	"github.com/vegacla/dev-launcher-tui/internal/viewer"
)

func TestPreviewDecodesAndSanitizesSource(t *testing.T) {
	scope := explorer.Scope{Dir: t.TempDir()}
	data := "\ufeffpackage sample\r\n// \x1b]0;untrusted\x07 世界\r\n"
	if err := os.WriteFile(filepath.Join(scope.Dir, "main.go"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := viewer.NewCache(2, 1<<20).Load(context.Background(), scope, "main.go", 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	view := strings.Join(d.Render(nil, -1), "\n")
	if d.Language != "Go" || d.Encoding != "UTF-8 BOM" || d.LineCount() != 2 || !strings.Contains(view, "\x1b[") {
		t.Fatalf("unexpected preview: %+v, render=%q", d, view)
	}
	if strings.ContainsAny(d.Source, "\r\x1b\x07") || strings.Contains(view, "\x1b]") || !strings.Contains(d.Source, "世界") {
		t.Fatalf("unsafe or damaged UTF-8: %q", d.Source)
	}
}

func TestPreviewBoundsAndInvalidatesCache(t *testing.T) {
	scope := explorer.Scope{Dir: t.TempDir()}
	path := filepath.Join(scope.Dir, "data.unrecognized")
	cache := viewer.NewCache(1, 4096)
	load := func() *viewer.Document {
		t.Helper()
		d, err := cache.Load(context.Background(), scope, path, 7, false)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if err := os.WriteFile(path, []byte("hello世界\n"), 0600); err != nil {
		t.Fatal(err)
	}
	first := load()
	if !first.Truncated || first.Source != "hello" || first.Language != "Plain text" || first.LineCount() != 1 {
		t.Fatalf("unexpected partial preview: %+v", first)
	}
	if load() != first {
		t.Fatal("unchanged document was decoded again")
	}
	if err := os.WriteFile(path, []byte("b\x00inary with different size"), 0600); err != nil {
		t.Fatal(err)
	}
	if second := load(); !second.Binary || second.Source != "" || second == first {
		t.Fatalf("expected invalidated binary preview, got %+v", second)
	}
	if err := os.WriteFile(path, []byte("valid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if third := load(); third.Binary || third.Truncated {
		t.Fatalf("unexpected text metadata: %+v", third)
	}
}
