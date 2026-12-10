package explorer_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
)

func TestSearchLimitsCancellationAndLinks(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"src", "vendor"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"main.go", "other.go"} {
			if err := os.WriteFile(filepath.Join(root, dir, name), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err == nil {
		for _, follow := range []bool{false, true} {
			if _, err := (explorer.Scope{Dir: root, FollowSymlinks: follow}).List(context.Background(), "link", explorer.Options{}); err == nil {
				t.Fatalf("opened outside root (follow=%t)", follow)
			}
		}
	} else {
		t.Log("symlink creation unavailable:", err)
	}
	scope := explorer.Scope{Dir: root}
	options := explorer.Options{Exclude: []string{"vendor"}}
	var found []explorer.Entry
	limited, err := scope.Search(context.Background(), options, ".GO", 1, func(entries []explorer.Entry) { found = append(found, entries...) })
	if err != nil || !limited || len(found) != 1 || filepath.Dir(found[0].Relative) != "src" {
		t.Fatalf("results=%v limited=%t error=%v", found, limited, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scope.Search(ctx, options, "", 20, func([]explorer.Entry) { t.Fatal("cancelled search emitted results") }); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
