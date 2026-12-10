package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

func (m *model) Update(message tea.Msg) (next tea.Model, cmd tea.Cmd) {
	defer func() {
		if layout := m.code.layoutCmd; layout != nil {
			m.code.layoutCmd = nil
			cmd = tea.Batch(cmd, layout)
		}
		if !m.spinnerActive && m.hasVisibleStartup() {
			m.spinnerActive = true
			cmd = tea.Batch(cmd, m.spinner.Tick)
		}
	}()
	switch msg := message.(type) {
	case tea.BackgroundColorMsg:
		m.lightBackground = !msg.IsDark()
		m.applyTheme(m.settings.UI.Theme)
		if m.mode == servicesMode {
			m.refreshPanel()
		}
		if m.mode == codeMode {
			m.refreshCodeLogs()
			return m, m.recolorCode()
		}
	case spinner.TickMsg:
		if !m.hasVisibleStartup() {
			m.spinnerActive = false
			return m, nil
		}
		m.spinner, cmd = m.spinner.Update(msg)
		if m.tab == 1 {
			m.refreshPanel()
		}
		return m, cmd
	case usageMsg:
		m.receiveUsage(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.refreshPanel()
		m.resizeCode()
		m.refreshCodeLogs()
	case refreshMsg:
		m.refresh()
		if m.mode == codeMode {
			m.refreshCodeLogs()
		}
		if m.mode == diagnosticsMode {
			m.refreshDiagnostics()
		}
		return m, tick()
	case portOccupiedMsg:
		m.portRecovery = &msg
		m.setNotice(noticeError, msg.conflict.Error())
		m.refresh()
	case resultMsg:
		m.busy = false
		m.setNotice(noticeSuccess, msg.text)
		if msg.err != nil {
			m.setNotice(noticeError, msg.err.Error())
		}
		m.refresh()
		changed := m.configure(m.snapshot.Workspace)
		if m.mode == codeMode {
			if !m.settings.Explorer.Enabled && !m.settings.Viewer.Enabled {
				return m, m.switchMode(servicesMode)
			}
			project, service := m.projectFor(m.code.logService)
			active, _ := m.projectFor(m.selectedRow().key)
			expected := project.Dir
			if m.code.serviceRoot && service.Key != "" {
				expected = service.Dir
			}
			if active.ID != project.ID || m.code.scope.Dir != expected {
				m.cancelSourceResolution()
				return m, m.ensureCodeRoot()
			}
			if changed {
				m.cancelSourceResolution()
				return m, m.setCodeRoot(m.code.scope.Dir, m.code.label, true)
			}
		}
	case directoryMsg:
		return m, m.receiveDirectory(msg)
	case documentMsg:
		return m, tea.Batch(m.receiveDocument(msg), m.recolorCode())
	case searchBatch:
		return m, m.receiveSearch(msg)
	case textSearchMsg:
		m.receiveTextSearch(msg)
		return m, m.recolorCode()
	case codeLayoutMsg:
		m.receiveCodeLayout(msg)
	case referenceMsg:
		return m, m.receiveReference(msg)
	case editorRequest:
		return m, launchEditor(msg)
	case editorResult:
		if msg.err != nil {
			m.setNotice(noticeError, msg.err.Error())
		} else {
			m.setNotice(noticeSuccess, "Editor opened")
		}
	case tea.KeyPressMsg:
		m.lastClick = clickHistory{}
		return m, m.key(msg)
	case tea.MouseClickMsg:
		return m, m.mouseClick(msg)
	case tea.MouseWheelMsg:
		m.mouseWheel(msg)
	default:
		if m.searching || m.promptKind != "" {
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(message)
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) key(key tea.KeyPressMsg) tea.Cmd {
	k := key.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.portRecovery != nil {
		return m.portRecoveryKey(k)
	}
	if k == "f2" {
		m.mouse = !m.mouse
		m.setNotice(noticeInfo, "Mouse disabled")
		if m.mouse {
			m.setNotice(noticeSuccess, "Mouse enabled")
		}
		return nil
	}
	if m.confirmation != "" {
		confirmed := m.confirmed
		switch k {
		case "y", "Y", "enter":
			m.confirmation, m.confirmed = "", nil
			return confirmed
		case "n", "N", "esc":
			m.confirmation, m.confirmed = "", nil
			m.busy = false
		}
		return nil
	}
	if m.searching {
		switch k {
		case "esc":
			m.input.SetValue(m.filter)
			m.finishSearch()
		case "enter":
			m.filter = m.input.Value()
			m.finishSearch()
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(key)
			m.refreshPanel()
			return cmd
		}
		return nil
	}
	if m.promptKind != "" {
		switch k {
		case "esc":
			return m.finishPrompt(false)
		case "enter":
			return m.finishPrompt(true)
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(key)
			return cmd
		}
	}
	if m.help {
		if k == "?" || k == "esc" || k == "q" {
			m.help = false
		}
		return nil
	}
	if m.choices != nil && k != "q" && k != "?" {
		return m.choiceKey(k)
	}
	switch k {
	case "q":
		for _, status := range m.s.Snapshot().Statuses {
			if status.Active() {
				m.confirmation, m.confirmed = "Stop all services and quit?", tea.Quit
				return nil
			}
		}
		if m.busy {
			m.confirmation, m.confirmed = "Cancel current operation and quit?", tea.Quit
			return nil
		}
		return tea.Quit
	case "?":
		m.help = true
		return nil
	case "1", "2", "3":
		m.returnMode = nil
		return m.switchMode(workMode(k[0] - '1'))
	}
	switch m.mode {
	case codeMode:
		return m.codeKey(k, key)
	case diagnosticsMode:
		return m.diagnosticsKey(k)
	}
	r := m.selectedRow()
	switch k {
	case "tab", "shift+tab":
		m.panelFocus = !m.panelFocus
	case "[", "]":
		delta := 1
		if k == "[" {
			delta = 2
		}
		m.selectServiceTab((m.tab + delta) % len(serviceTabs))
	case "up", "k", "down", "j", "pgup", "pgdown", "left", "right":
		m.navigate(k, key)
	case "space", " ":
		if r.group {
			m.closed[r.key] = !m.closed[r.key]
			m.refresh()
		}
	case "/":
		m.tab = 0
		m.panelFocus = true
		m.searching = true
		m.input.Prompt = "/ "
		m.input.Placeholder = "Filter logs"
		m.input.SetValue(m.filter)
		m.refreshPanel()
		return m.input.Focus()
	case "f":
		m.follow = !m.follow
		m.refreshPanel()
	case "g", "home":
		m.follow = false
		m.logCursor = 0
		m.panel.GotoTop()
	case "G", "end":
		m.follow = m.tab == 0
		m.logCursor = max(0, len(m.logEntries)-1)
		m.panel.GotoBottom()
	case "c":
		if !r.group && r.key != "" {
			m.s.Logs.Clear(r.key)
			m.refreshPanel()
		}
	case "e":
		if !r.group && r.key != "" {
			return m.operation("Logs exported", func() (string, error) { return m.export(r.key) })
		}
	case "o":
		if r.service.OpenURL != "" {
			return m.operation("Opened URL", func() (string, error) { return "", openURL(r.service.OpenURL) })
		}
		m.setNotice(noticeWarning, "No URL configured for this selection")
	case "m":
		return m.sampleUsage(r.status)
	case "f5":
		return m.operation("Configuration reloaded", func() (string, error) { return "", m.s.Reload(m.path) })
	case "a":
		return m.action(supervisor.Start, "", "")
	case "x":
		return m.action(supervisor.Stop, "", "Stop all services?")
	case "enter":
		if m.panelFocus && m.tab == 0 {
			if m.logCursor < len(m.logEntries) {
				return m.selectLogReference(r.key, m.logEntries[m.logCursor])
			}
			return nil
		}
		if m.panelFocus {
			return nil
		}
		return m.toggleService(r)
	case "r":
		if r.key != "" {
			confirm := ""
			if r.group && r.active > 0 {
				confirm = fmt.Sprintf("Restart %s and its active dependents?", r.name)
			}
			return m.action(supervisor.Restart, r.key, confirm)
		}
	}
	return nil
}

func (m *model) finishSearch() {
	m.searching = false
	m.input.Blur()
	m.refreshPanel()
}

func (m *model) navigate(k string, key tea.KeyPressMsg) {
	if m.panelFocus {
		m.follow = false
		if m.tab == 0 {
			if delta := movement(k, m.panel.Height()); delta != 0 {
				selectLog(&m.panel, &m.logCursor, len(m.logEntries), delta)
				return
			}
		}
		switch k {
		case "up", "k":
			m.panel.ScrollUp(1)
		case "down", "j":
			m.panel.ScrollDown(1)
		default:
			m.panel, _ = m.panel.Update(key)
		}
		return
	}
	step := 1
	if k == "up" || k == "k" || k == "pgup" {
		step = -1
	}
	if k == "pgup" || k == "pgdown" {
		step *= max(1, m.layout().listHeight-1)
	}
	if k == "left" || k == "right" {
		return
	}
	m.selectService(max(0, min(len(m.rows)-1, m.selected+step)))
}

func (m *model) selectService(index int) {
	if index < 0 || index >= len(m.rows) || index == m.selected {
		return
	}
	m.selected = index
	m.logCursor = 0
	m.panel.GotoTop()
	m.refreshPanel()
}

func (m *model) selectServiceTab(index int) {
	m.panelFocus = true
	if index == m.tab {
		return
	}
	m.tab = index
	m.panel.GotoTop()
	m.refreshPanel()
}

func (m *model) action(action supervisor.Action, key, confirm string) tea.Cmd {
	cmd := m.runOperation(func() tea.Msg { return applyServiceAction(m.ctx, m.s, action, key) })
	if cmd != nil && confirm != "" {
		m.confirmation, m.confirmed = confirm, cmd
		return nil
	}
	return cmd
}

func (m *model) toggleService(r row) tea.Cmd {
	if r.key == "" {
		return nil
	}
	confirm := ""
	if r.group {
		for key, status := range m.s.Snapshot().Statuses {
			if strings.HasPrefix(key, r.key+"/") && status.Active() {
				confirm = fmt.Sprintf("Stop %s and its dependents?", r.name)
				break
			}
		}
	}
	return m.action(supervisor.Toggle, r.key, confirm)
}

func (m *model) operation(success string, fn func() (string, error)) tea.Cmd {
	return m.runOperation(func() tea.Msg {
		detail, err := fn()
		return resultMsg{strings.TrimSpace(success + " " + detail), err}
	})
}

func (m *model) runOperation(cmd tea.Cmd) tea.Cmd {
	if m.busy {
		m.setNotice(noticeWarning, "An operation is already in progress")
		return nil
	}
	m.busy = true
	m.setNotice(noticeWarning, "Working…")
	return cmd
}

func (m *model) export(key string) (string, error) {
	file, err := os.CreateTemp(".", "devlauncher-logs-*.json")
	if err != nil {
		return "", err
	}
	err = json.NewEncoder(file).Encode(m.s.Logs.Entries(key, 0, 0))
	err = errors.Join(err, file.Close())
	if err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func openURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
