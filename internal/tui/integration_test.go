package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestServiceOutputCanOpenSourceAndReturnToSameLog(t *testing.T) {
	m := codeFixture(t)
	dir := filepath.Dir(m.path)
	command := os.Args[0]
	configFile := "version: 1\nprojects:\n - id: demo\n   services:\n    - id: app\n      cmd: " + strconv.Quote(command) +
		"\n      args: ['-test.run=^TestLogFixtureProcess$']\n      env: {DEVLAUNCHER_LOG_FIXTURE: '1'}\n"
	if err := os.WriteFile(m.path, []byte(configFile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Reload(m.path); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Apply("start", "demo/app"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		found := false
		for _, log := range m.s.Logs.Entries("demo/app", 0, 0) {
			if log.Stream == "stderr" && strings.Contains(log.Message, "two.go") {
				found = true
				break
			}
		}
		if found {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("service log did not arrive")
		case <-time.After(10 * time.Millisecond):
		}
	}
	send(m, refreshMsg{})
	send(m, press("j"))
	send(m, press("tab"))
	m.filter, m.follow = "two.go", false
	m.refreshPanel()
	if len(m.logEntries) != 1 {
		t.Fatalf("unexpected logs: %v", m.logEntries)
	}
	seq := m.logEntries[m.logCursor].Sequence
	applyCommand(m, send(m, press("enter")))
	if m.mode != codeMode || m.code.doc == nil || m.code.doc.Path != filepath.Join(dir, "two.go") || m.code.line != 2 || m.code.column != 3 {
		t.Fatalf("expected file and position from the process: %v line=%d column=%d", m.code.doc, m.code.line, m.code.column)
	}
	if m.code.selected != "two.go" || m.code.origin != "From app / stderr" {
		t.Fatalf("expected explorer selection and source origin, got %q %q", m.code.selected, m.code.origin)
	}
	applyCommand(m, send(m, press("esc")))
	if m.mode != servicesMode || m.filter != "two.go" || m.follow || m.logEntries[m.logCursor].Sequence != seq {
		t.Fatalf("return lost service log state")
	}
}

func TestLogFixtureProcess(t *testing.T) {
	switch os.Getenv("DEVLAUNCHER_LOG_FIXTURE") {
	case "1":
		fmt.Fprintln(os.Stderr, "at run (two.go:2:3)")
		os.Exit(0)
	case "continuous":
		ticker := time.NewTicker(3 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			fmt.Fprintln(os.Stderr, "at run (two.go:2:3)")
		}
	}
}

func TestSearchAndQuitWithLiveService(t *testing.T) {
	m := codeFixture(t)
	configFile := "version: 1\nprojects:\n - id: demo\n   services:\n    - id: app\n      cmd: " + strconv.Quote(os.Args[0]) +
		"\n      args: ['-test.run=^TestLogFixtureProcess$']\n      env: {DEVLAUNCHER_LOG_FIXTURE: continuous}\n"
	if err := os.WriteFile(m.path, []byte(configFile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Reload(m.path); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Apply("start", "demo/app"); err != nil {
		t.Fatal(err)
	}
	applyCommand(m, send(m, press("2")))
	applyCommand(m, m.startFileSearch("two.go"))
	if len(m.code.searchResults) != 1 {
		t.Fatal("name search failed with live service")
	}
	applyCommand(m, send(m, press("enter")))
	if m.code.doc == nil || !m.s.Snapshot().Statuses["demo/app"].Active() {
		t.Fatal("opening source interrupted the supervised service")
	}
	send(m, press("q"))
	quit := send(m, press("y"))
	if quit == nil {
		t.Fatal("confirmed quit was not scheduled")
	}
	if _, ok := quit().(tea.QuitMsg); !ok {
		t.Fatal("confirmation did not quit the TUI")
	}
	if err := m.s.Close(); err != nil {
		t.Fatal(err)
	}
	if m.s.Snapshot().Statuses["demo/app"].Active() {
		t.Fatal("service left alive after shutdown")
	}
}

func TestConfiguredEditorReceivesSeparateArguments(t *testing.T) {
	m := codeFixture(t)
	applyCommand(m, send(m, press("2")))
	dir := m.code.scope.Dir
	filename := "file with spaces.go"
	if err := os.WriteFile(filepath.Join(dir, filename), []byte("package sample\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m.snapshot.Workspace.Viewer.Editor.Cmd = os.Args[0]
	report := filepath.Join(dir, "editor-args.json")
	m.snapshot.Workspace.Viewer.Editor.Args = []string{"-test.run=^TestEditorFixtureProcess$", "--", report, "{file}", "{line}", "{column}", "literal & argument"}
	cmd := m.openEditor(filename, 7, 3)
	if cmd == nil {
		t.Fatal("editor command was not scheduled")
	}
	ready, ok := cmd().(editorRequest)
	if !ok {
		t.Fatal("editor did not prepare a native invocation")
	}
	if msg := launchEditor(ready)().(editorResult); msg.err != nil {
		t.Fatal(msg.err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		var got []string
		if data, err := os.ReadFile(report); err == nil && json.Unmarshal(data, &got) == nil {
			want := []string{filepath.Join(dir, filename), "7", "3", "literal & argument"}
			if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
				t.Fatalf("unexpected arguments: %q", got)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("editor did not report its arguments")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestEditorFixtureProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" || len(os.Args[i+1:]) != 5 {
			continue
		}
		payload, err := json.Marshal(os.Args[i+2:])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(os.Args[i+1], payload, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
}

func TestCodeLayoutResizeSearchAndInputFocus(t *testing.T) {
	m := codeFixture(t)
	applyCommand(m, send(m, press("2")))
	applyCommand(m, m.openDocument("two.go", 0, 0, "", false))
	applyCommand(m, send(m, press("/")))
	for _, k := range []string{"T", "W", "O", "a", "x", "q"} {
		send(m, press(k))
	}
	if m.busy || m.promptKind != "source" {
		t.Fatal("text input leaked into global or service commands")
	}
	send(m, press("esc"))
	m.prompt("source", "Find: ", "TWO")
	applyCommand(m, send(m, press("enter")))
	if len(m.code.matches) != 2 || m.code.line != 1 {
		t.Fatalf("expected case-insensitive source matches: %+v", m.code.matches)
	}
	applyCommand(m, send(m, press("n")))
	if m.code.line != 2 {
		t.Fatal("next match did not select its source line")
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 50}, {30, 12}} {
		send(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.code.doc == nil || m.code.line != 2 {
			t.Fatal("resize changed the source selection")
		}
		if n := strings.Count(m.View().Content, "\n") + 1; n > size[1] {
			t.Fatalf("view is %d lines at %dx%d (%s)", n, size[0], size[1], runtime.GOOS)
		}
	}
}

func TestPendingQueryIgnoresNextAndReloadDropsObsoleteRoot(t *testing.T) {
	m := codeFixture(t)
	applyCommand(m, send(m, press("2")))
	applyCommand(m, m.openDocument("two.go", 0, 0, "", false))
	applyCommand(m, m.searchText("two", true, 0))
	pending := m.searchText("unique", true, 0)
	if next := send(m, press("n")); next != nil {
		t.Fatal("next-match replaced pending search")
	}
	applyCommand(m, pending)
	if m.code.query != "unique" || len(m.code.matches) != 1 || m.code.line != 2 {
		t.Fatal("pending search was not preserved")
	}

	dir := t.TempDir()
	configFile := "version: 1\nprojects:\n - id: demo\n   dir: " + strconv.Quote(dir) + "\n   services:\n    - {id: app, cmd: unused}\n"
	if err := os.WriteFile(m.path, []byte(configFile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Reload(m.path); err != nil {
		t.Fatal(err)
	}
	applyCommand(m, send(m, resultMsg{text: "Configuration reloaded"}))
	if m.code.scope.Dir != dir || m.code.doc != nil {
		t.Fatalf("obsolete scope still open: %v", m.code.scope)
	}
}

func TestLastLineWhileFormattingLargeFile(t *testing.T) {
	m := codeFixture(t)
	applyCommand(m, send(m, press("2")))
	name := "large.txt"
	if err := os.WriteFile(filepath.Join(m.code.scope.Dir, name), []byte(strings.Repeat("a readable line of plain text\n", 1500)), 0600); err != nil {
		t.Fatal(err)
	}
	open := m.openDocument(name, 0, 0, "", false)
	format := send(m, open())
	if format == nil || m.code.cancelLayout == nil {
		t.Fatal("large file was not formatted asynchronously")
	}
	send(m, press("G"))
	applyCommand(m, format)
	if m.code.line != 1500 || !m.code.pane.AtBottom() {
		t.Fatalf("did not jump to EOF: line=%d offset=%d", m.code.line, m.code.pane.YOffset())
	}
}

func press(k string) tea.KeyPressMsg {
	if len(k) == 1 {
		return tea.KeyPressMsg{Text: k, Code: rune(k[0])}
	}
	code := map[string]rune{"tab": tea.KeyTab, "enter": tea.KeyEnter, "esc": tea.KeyEscape}[k]
	return tea.KeyPressMsg{Code: code}
}

func applyCommand(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, item := range msg {
			applyCommand(m, item)
		}
	case directoryMsg, documentMsg, textSearchMsg, referenceMsg, codeLayoutMsg, searchBatch:
		applyCommand(m, send(m, msg))
	}
}
