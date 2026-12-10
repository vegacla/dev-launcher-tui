package explorer_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
)

func TestListScopedChildren(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"zed", "node_modules", ".hidden", "zed/deep"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"á space.go", "a.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	scope := explorer.Scope{Dir: dir}
	options := explorer.Options{Exclude: []string{"node_modules"}, DirectoriesFirst: true, Alphabetical: true}
	got, err := scope.List(context.Background(), ".", options)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range got {
		names = append(names, entry.Name)
	}
	if !slices.Equal(names, []string{"zed", "a.go", "á space.go"}) {
		t.Fatalf("unexpected immediate children: %v", names)
	}
	options.ShowHidden = true
	got, err = scope.List(context.Background(), ".", options)
	if err != nil || got[0].Name != ".hidden" {
		t.Fatalf("hidden directory should be visible: %v, %v", got, err)
	}
	for _, name := range []string{"missing", "..", "a.go"} {
		if _, err := scope.List(context.Background(), name, options); err == nil {
			t.Fatalf("listed invalid directory %q", name)
		}
	}
}
