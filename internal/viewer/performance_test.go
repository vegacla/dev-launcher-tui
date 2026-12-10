package viewer_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
	"github.com/vegacla/dev-launcher-tui/internal/viewer"
)

func TestPreviewLiteralSearchAndCacheBudget(t *testing.T) {
	scope := explorer.Scope{Dir: t.TempDir()}
	cache := viewer.NewCache(3, 1500)
	for i := 0; i < 2; i++ {
		content := "package sample\n// " + strings.Repeat("Test.[é] ", 40) + "\n"
		if err := os.WriteFile(filepath.Join(scope.Dir, fmt.Sprintf("fixture%d.go", i)), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	load := func(name string) *viewer.Document {
		t.Helper()
		doc, err := cache.Load(ctx, scope, name, 4096, false)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	first := load("fixture0.go")
	if hits := first.Find("test.[É]", false); len(hits) != 40 || len(first.Render(hits, 2)) != 2 {
		t.Fatalf("incorrect literal Unicode search: %v", hits)
	}
	if len(first.Find("test.[É]", true)) != 0 {
		t.Fatal("case-sensitive search ignored case")
	}
	if err := first.ValidateLine(3); err == nil {
		t.Fatal("accepted an out-of-range source line")
	}
	load("fixture1.go")
	if load("fixture0.go") == first {
		t.Fatal("expected byte-budget eviction")
	}
}

func BenchmarkPreview(b *testing.B) {
	scope := explorer.Scope{Dir: b.TempDir()}
	for _, size := range []int{512, 250000} {
		content := strings.Repeat("var name = \"hello world\" // representative source\n", size/50)
		path := fmt.Sprintf("sample%d.go", size)
		if err := os.WriteFile(filepath.Join(scope.Dir, path), []byte(content), 0600); err != nil {
			b.Fatal(err)
		}
		for _, cached := range []bool{false, true} {
			b.Run(fmt.Sprintf("%d/cached=%t", size, cached), func(b *testing.B) {
				ctx := context.Background()
				files := 0
				if cached {
					files = 3
				}
				cache := viewer.NewCache(files, 2<<20)
				if cached {
					if _, err := cache.Load(ctx, scope, path, 262144, false); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportAllocs()
				b.SetBytes(int64(len(content)))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					doc, err := cache.Load(ctx, scope, path, 262144, false)
					if err != nil {
						b.Fatal(err)
					}
					if !cached {
						doc.Render(nil, -1)
					}
				}
			})
		}
	}
}
