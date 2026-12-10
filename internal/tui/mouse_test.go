package tui

import (
	"os"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

func click(x, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
}

func TestServiceDoubleClickTogglesAndGroupStopRequiresConfirmation(t *testing.T) {
	m := codeFixture(t)
	configFile := "version: 1\nprojects:\n - id: demo\n   services:\n    - id: app\n      cmd: " + strconv.Quote(os.Args[0]) +
		"\n      args: ['-test.run=^TestLogFixtureProcess$']\n      env: {DEVLAUNCHER_LOG_FIXTURE: continuous}\n"
	if err := os.WriteFile(m.path, []byte(configFile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Reload(m.path); err != nil {
		t.Fatal(err)
	}
	m.refresh()

	service := click(8, serviceContentTop+1)
	if cmd := send(m, service); cmd != nil {
		t.Fatal("first click scheduled a start")
	}
	start := send(m, service)
	if start == nil {
		t.Fatal("double-click did not schedule a start")
	}
	send(m, start())
	if !m.s.Snapshot().Statuses["demo/app"].Active() {
		t.Fatal("the service did not start")
	}

	group := click(8, serviceContentTop)
	send(m, group)
	if cmd := send(m, group); cmd != nil || m.confirmation == "" {
		t.Fatal("stopping an active project should require confirmation")
	}
	send(m, press("n"))

	if cmd := send(m, service); cmd != nil {
		t.Fatal("first click scheduled a stop")
	}
	stop := send(m, service)
	if stop == nil {
		t.Fatal("double-click did not schedule a stop")
	}
	send(m, stop())
	if m.s.Snapshot().Statuses["demo/app"].Active() {
		t.Fatal("the service did not stop")
	}
}

func TestMouseSelectsServicesAndNavigatesCode(t *testing.T) {
	m := codeFixture(t)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("mouse reporting is off")
	}
	if cmd := send(m, click(8, serviceContentTop+1)); cmd != nil || m.selectedRow().key != "demo/app" || m.busy {
		t.Fatal("a service click must select it without starting it")
	}
	if m.s.Snapshot().Statuses["demo/app"].State != supervisor.Stopped {
		t.Fatal("mouse started a service")
	}
	d := m.layout()
	send(m, click(d.listWidth+12, d.panelTop()))
	if m.tab != 1 || !m.panelFocus {
		t.Fatal("details tab did not receive focus")
	}

	brand, modes := m.headerParts()
	applyCommand(m, send(m, click(len(brand)+len(modes[0])+2+2*headerGap, 0)))
	if m.mode != codeMode {
		t.Fatal("Code tab not selected")
	}
	x := 3
	for i, row := range m.code.rows {
		if row.Relative == "two.go" {
			applyCommand(m, send(m, click(x, codeContentTop+1+i)))
			break
		}
	}
	if m.code.doc == nil || m.code.doc.Relative != "two.go" {
		t.Fatal("click in the left-hand explorer did not open the file")
	}
	send(m, click(m.codeLayout().treeWidth+5, codeContentTop+2))
	if m.code.line != 2 || m.code.focus != sourcePanel {
		t.Fatal("source click did not select the visible line")
	}

	send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	send(m, click(2, 1))
	if m.code.focus != treePanel {
		t.Fatal("narrow layout did not switch to the explorer")
	}
	send(m, tea.KeyPressMsg{Code: tea.KeyF2})
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("F2 did not release mouse reporting")
	}
	send(m, click(1, 0))
	if m.mode != codeMode {
		t.Fatal("disabled mouse still handled clicks")
	}
}

func TestMouseScrollAndDoubleClickOpenTheSelectedLog(t *testing.T) {
	m := codeFixture(t)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 24})
	send(m, click(8, serviceContentTop+1))
	for i := 0; i < 40; i++ {
		m.s.Logs.Add("demo/app", "stderr", "at run (two.go:2:3)")
	}
	m.refreshPanel()
	x := m.layout().listWidth + 5
	y := m.layout().panelTop() + 2
	offset := m.panel.YOffset()
	send(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
	if m.follow || m.panel.YOffset() >= offset {
		t.Fatal("wheel did not scroll and pause following")
	}
	if cmd := send(m, click(x, y)); cmd != nil || m.mode != servicesMode {
		t.Fatal("first click should only select the log")
	}
	applyCommand(m, send(m, click(x, y)))
	if m.mode != codeMode || m.code.doc == nil || m.code.doc.Relative != "two.go" || m.code.line != 2 {
		t.Fatal("double-click did not open the log reference")
	}
}
