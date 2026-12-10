package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

func TestWorkspaceDefaultsAndInvalidOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.yaml")
	base := "version: 1\nprojects:\n - id: demo\n   services:\n    - {id: app, cmd: demo}\n"
	load := func(extra string) (*config.Config, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(base+extra), 0600); err != nil {
			t.Fatal(err)
		}
		return config.Load(path)
	}
	c, err := load("")
	if err != nil || !c.Viewer.Enabled || c.Viewer.MaxFileBytes != 262144 || !c.Explorer.Enabled || c.UI.InitialMode != "services" {
		t.Fatalf("backward-compatible workspace defaults: %+v, %v", c, err)
	}
	c, err = load("explorer:\n  exclude: []\nviewer:\n  line_numbers: false\n")
	if err != nil || len(c.Explorer.Exclude) != 0 || c.Viewer.LineNumbers {
		t.Fatalf("override failed: %+v %v", c, err)
	}
	for _, setting := range []string{"viewer:\n  max_file_bytes: -1\n", "ui:\n  logs:\n    height_percent: 0\n", "diagnostics:\n  source_references:\n    languages: [invalid]\n", "viewer:\n  editor:\n    cmd: code\n    args: ['{bad}']\n"} {
		if _, err := load(setting); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("accepted invalid setting %s: %v", setting, err)
		}
	}
}
