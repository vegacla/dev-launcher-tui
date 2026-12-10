package diagnostics_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vegacla/dev-launcher-tui/internal/diagnostics"
)

func TestStackReferences(t *testing.T) {
	detect := diagnostics.NewDetector([]string{"python", "go", "javascript", "typescript", "php", "generic"})
	for _, tc := range []struct {
		log          string
		paths        []string
		line, column int
	}{
		{"  File \"app/services/my file.py\", line 142, in reserve", []string{"app/services/my file.py"}, 142, 0},
		{"/home/user/my project/internal/service.go:84 +0x123", []string{"/home/user/my project/internal/service.go"}, 84, 0},
		{"at createOrder (C:\\My Projects\\app\\main.ts:42:17)", []string{"C:\\My Projects\\app\\main.ts"}, 42, 17},
		{"C:\\Projects\\backend\\src\\main.ts:23:15", []string{"C:\\Projects\\backend\\src\\main.ts"}, 23, 15},
		{"my file.go:12:3", []string{"my file.go"}, 12, 3},
		{"at run (file:///home/user/my%20project/main.mjs:14:9)", []string{"/home/user/my project/main.mjs"}, 14, 9},
		{"at run (file:///C:/Projects/my%20app/main.mjs:14:9)", []string{"C:/Projects/my app/main.mjs"}, 14, 9},
		{"Fatal error: Exception in /project/app/Order.php on line 37", []string{"/project/app/Order.php"}, 37, 0},
		{"error: src/order.ts:42:17, app/main.go:7", []string{"src/order.ts", "app/main.go"}, 42, 17},
		{"08:55:12 GET https://localhost:8000/src/order.ts:42:17", nil, 0, 0},
		{"GET https://example.test/?src=file:///tmp/a.ts:8:9", nil, 0, 0},
	} {
		t.Run(tc.log, func(t *testing.T) {
			got := detect.Parse("project/service", tc.log)
			var paths []string
			for _, ref := range got {
				paths = append(paths, ref.Path)
			}
			if !slices.Equal(paths, tc.paths) {
				t.Fatalf("paths=%q want %q", paths, tc.paths)
			}
			if len(got) > 0 && (got[0].Line != tc.line || got[0].Column != tc.column || got[0].ServiceID != "project/service") {
				t.Fatalf("unexpected source position: %+v", got[0])
			}
		})
	}
}

func TestResolveReportsDistinctCandidatesAndChecksScope(t *testing.T) {
	project := t.TempDir()
	service := filepath.Join(project, "app")
	if err := os.Mkdir(service, 0700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{project, service} {
		if err := os.WriteFile(filepath.Join(dir, "main.go"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(path string) ([]diagnostics.Candidate, error) {
		return diagnostics.Resolve(context.Background(), path, service, project, false)
	}
	got, err := resolve("main.go")
	if err != nil || len(got) != 2 || got[0].Path != filepath.Join(service, "main.go") {
		t.Fatalf("unexpected resolution: %v, %v", got, err)
	}
	for _, path := range []string{"missing.go", filepath.Join("..", "..", "escape.go"), filepath.Join(t.TempDir(), "outside.go")} {
		if _, err := resolve(path); err == nil {
			t.Fatalf("resolved invalid path %q", path)
		}
	}
}
