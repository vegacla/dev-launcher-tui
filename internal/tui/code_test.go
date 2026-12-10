package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

func codeFixture(t *testing.T) *model {
	t.Helper()
	root := t.TempDir()
	t.Setenv("NO_COLOR", "1")
	path := filepath.Join(root, "projects.yaml")
	files := map[string]string{
		path:                          "version: 1\nprojects:\n - id: demo\n   name: Sample\n   services:\n    - {id: app, cmd: unused}\n",
		filepath.Join(root, "one.go"): "package one\n// unique-one\n",
		filepath.Join(root, "two.go"): "package two\n// unique-two\n",
	}
	for name, data := range files {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s := supervisor.New(cfg)
	t.Cleanup(func() { _ = s.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return newModel(ctx, s, path)
}

func send(m *model, msg tea.Msg) tea.Cmd { _, cmd := m.Update(msg); return cmd }

func TestCodeModeShowsOneDocumentAndExplorerOnLeft(t *testing.T) {
	m := codeFixture(t)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	cmd := send(m, tea.KeyPressMsg{Text: "2", Code: '2'})
	if cmd == nil {
		t.Fatal("opening Code did not request the root")
	}
	send(m, cmd())
	first := m.openDocument("one.go", 0, 0, "", false)
	second := m.openDocument("two.go", 0, 0, "", false)
	send(m, second())
	send(m, first())
	wide := m.View().Content
	if !strings.Contains(wide, "unique-two") || strings.Contains(wide, "unique-one") {
		t.Fatalf("unexpected active document:\n%s", wide)
	}
	for _, line := range strings.Split(wide, "\n") {
		if source, tree := strings.Index(line, "two.go"), strings.Index(line, "EXPLORER"); tree >= 0 && source > tree {
			send(m, tea.WindowSizeMsg{Width: 70, Height: 22})
			if m.code.doc == nil || m.code.doc.Relative != "two.go" {
				t.Fatal("resize discarded the document")
			}
			return
		}
	}
	t.Fatalf("explorer header is not to the left of source:\n%s", wide)
}
