package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.refreshPanel()
	case refreshMsg:
		m.refresh()
		return m, tick()
	case resultMsg:
		m.busy = false
		m.notice = msg.text
		if msg.err != nil {
			m.notice = msg.err.Error()
		}
		m.refresh()
	case tea.KeyPressMsg:
		return m, m.key(msg)
	default:
		if m.searching {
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
	if m.help {
		if k == "?" || k == "esc" || k == "q" {
			m.help = false
		}
		return nil
	}
	r := m.selectedRow()
	switch k {
	case "q":
		for _, status := range m.snapshot.Statuses {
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
	case "tab", "shift+tab":
		m.panelFocus = !m.panelFocus
	case "1", "2", "3":
		m.tab = int(k[0] - '1')
		m.panelFocus = true
		m.panel.GotoTop()
		m.refreshPanel()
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
		m.input.SetValue(m.filter)
		m.refreshPanel()
		return m.input.Focus()
	case "f":
		m.follow = !m.follow
		m.refreshPanel()
	case "g", "home":
		m.follow = false
		m.panel.GotoTop()
	case "G", "end":
		m.follow = m.tab == 0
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
		m.notice = "No URL configured for this selection"
	case "m":
		if r.group || r.status.PID == 0 {
			m.notice = "Select a running service to inspect its resource usage"
			return nil
		}
		return m.operation("Usage", func() (string, error) {
			sample, err := m.s.Usage(r.status)
			return fmt.Sprintf("%s · CPU %.1f%% · RAM %.1f MiB (PID %d)", r.key, sample.CPUPercent, float64(sample.ResidentBytes)/(1<<20), r.status.PID), err
		})
	case "f5":
		return m.operation("Configuration reloaded", func() (string, error) { return "", m.s.Reload(m.path) })
	case "a":
		return m.action(supervisor.Start, "", "")
	case "x":
		return m.action(supervisor.Stop, "", "Stop all services?")
	case "enter":
		if r.key != "" {
			confirm := ""
			if r.group && r.active > 0 {
				confirm = fmt.Sprintf("Stop %s and its dependents?", r.name)
			}
			return m.action(supervisor.Toggle, r.key, confirm)
		}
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
	m.selected = max(0, min(len(m.rows)-1, m.selected+step))
	m.panel.GotoTop()
	m.refreshPanel()
}

func (m *model) action(action supervisor.Action, key, confirm string) tea.Cmd {
	cmd := m.operation("Operation complete", func() (string, error) { return "", m.s.Apply(action, key) })
	if cmd != nil && confirm != "" {
		m.confirmation, m.confirmed = confirm, cmd
		return nil
	}
	return cmd
}

func (m *model) operation(success string, fn func() (string, error)) tea.Cmd {
	if m.busy {
		m.notice = "An operation is already in progress"
		return nil
	}
	m.busy = true
	m.notice = "Working…"
	return func() tea.Msg {
		detail, err := fn()
		return resultMsg{strings.TrimSpace(success + " " + detail), err}
	}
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
