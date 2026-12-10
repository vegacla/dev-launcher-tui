package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

var (
	title     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7EE3C4"))
	muted     = lipgloss.NewStyle().Foreground(lipgloss.Color("#A0ACBA"))
	highlight = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F7FC")).Background(lipgloss.Color("#253C53"))
	warning   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8C77D"))
	failure   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF969D"))
)

type dimensions struct {
	wide                                           bool
	listWidth, panelWidth, listHeight, panelHeight int
}

func (m *model) layout() dimensions {
	w, h := max(1, m.width), max(1, m.height-7)
	if w >= 84 {
		return dimensions{true, 30, w - 32, h, h}
	}
	list := min(7, max(1, h/3))
	return dimensions{false, w, w, list, max(1, h-list-1)}
}

func (m *model) View() tea.View {
	var out string
	switch {
	case m.width < 24 || m.height < 10:
		out = fit("Resize terminal · q quit", m.width)
	case m.help:
		out = m.helpView()
	default:
		d := m.layout()
		left := m.list(d)
		right := m.panel.View()
		var body string
		if d.wide {
			body = lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat("│\n", d.listHeight-1)+"│", right)
		} else {
			body = left + "\n" + muted.Render(strings.Repeat("─", d.listWidth)) + "\n" + right
		}
		active, errors := 0, 0
		for _, s := range m.snapshot.Statuses {
			if s.Active() {
				active++
			}
			if s.State == supervisor.Failed || s.State == supervisor.Blocked || s.Health == supervisor.Unhealthy {
				errors++
			}
		}
		header := title.Render("❯_ DEVLAUNCHER") + "   " + muted.Render(fmt.Sprintf("%d active  ·  %d issues", active, errors))
		tabs := []string{"1 Logs", "2 Details", "3 Diagnostics"}
		for i := range tabs {
			if i == m.tab {
				tabs[i] = title.Render(tabs[i])
			} else {
				tabs[i] = muted.Render(tabs[i])
			}
		}
		filter := ""
		if m.tab == 0 {
			follow := "Follow off"
			if m.follow {
				follow = "Follow on"
			}
			filter = "  ·  " + follow
			if m.filter != "" {
				filter += "  ·  /" + safe(m.filter)
			}
		}
		notice := safe(m.notice)
		if m.confirmation != "" {
			notice = warning.Render(safe(m.confirmation) + " [y/n]")
		}
		search := muted.Render("↑↓ Move  ·  Enter Toggle  ·  Tab Focus  ·  ? Help  ·  q Quit")
		if m.searching {
			search = m.input.View()
		}
		focus := "Services"
		if m.panelFocus {
			focus = "Panel"
		}
		lines := []string{fit(header, m.width), muted.Render(strings.Repeat("─", m.width)), fit(strings.Join(tabs, "  ")+muted.Render(filter), m.width),
			body, muted.Render(strings.Repeat("─", m.width)), fit(muted.Render("Focus "+focus)+"  "+notice, m.width), fit(search, m.width)}
		out = strings.Join(lines, "\n")
	}
	v := tea.NewView(out)
	v.AltScreen = true
	return v
}

func (m *model) list(d dimensions) string {
	var lines []string
	end := min(len(m.rows), m.listOffset+d.listHeight)
	for i := m.listOffset; i < end; i++ {
		r := m.rows[i]
		var label string
		if r.group {
			arrow := "▾"
			if m.closed[r.key] {
				arrow = "▸"
			}
			suffix := fmt.Sprintf(" %d/%d", r.active, r.count)
			nameWidth := max(1, d.listWidth-4-lipgloss.Width(suffix))
			label = arrow + " " + fit(safe(r.name), nameWidth) + muted.Render(suffix)
		} else {
			marker := muted.Render("○")
			switch {
			case r.status.Ready():
				marker = title.Render("●")
			case r.status.State == supervisor.Blocked || r.status.State == supervisor.Failed:
				marker = failure.Render("×")
			case r.status.Active():
				marker = warning.Render("◐")
			}
			label = "  " + marker + " " + safe(r.name)
		}
		if i == m.selected {
			label = highlight.Width(d.listWidth).MaxWidth(d.listWidth).Render("▏" + label)
		}
		lines = append(lines, fit(label, d.listWidth))
	}
	for len(lines) < d.listHeight {
		lines = append(lines, "")
	}
	return lipgloss.NewStyle().Width(d.listWidth).Render(strings.Join(lines, "\n"))
}

func (m *model) refreshPanel() {
	d := m.layout()
	if m.selected < m.listOffset {
		m.listOffset = m.selected
	}
	if m.selected >= m.listOffset+d.listHeight {
		m.listOffset = m.selected - d.listHeight + 1
	}
	m.listOffset = max(0, min(m.listOffset, max(0, len(m.rows)-d.listHeight)))
	m.panel.SetWidth(d.panelWidth)
	m.panel.SetHeight(d.panelHeight)
	m.input.SetWidth(max(1, m.width-3))
	r := m.selectedRow()
	content := ""
	switch m.tab {
	case 0:
		content = m.logContent(r)
	case 1:
		content = details(r)
	case 2:
		content = m.diagnostics()
	}
	if content != m.loadedContent {
		m.panel.SetContent(content)
		m.loadedContent = content
	}
	if m.tab == 0 && m.follow {
		m.panel.GotoBottom()
	}
}

func (m *model) logContent(r row) string {
	if r.group || r.key == "" {
		m.logKey = ""
		return muted.Render("Select a service to inspect its logs.")
	}
	query := m.filter
	if m.searching {
		query = m.input.Value()
	}
	key := r.key + "\x00" + query
	entries := m.s.Logs.Entries(r.key, 0, 0)
	var first, last uint64
	if len(entries) > 0 {
		first, last = entries[0].Sequence, entries[len(entries)-1].Sequence
	}
	if m.logKey == key && first == m.logFirst && last == m.logLast && m.logContentCache != "" {
		return m.logContentCache
	}
	m.logKey, m.logFirst, m.logLast = key, first, last
	if len(entries) == 0 {
		m.logContentCache = muted.Render("No log lines yet.")
		return m.logContentCache
	}
	query = strings.ToLower(query)
	var lines []string
	for _, entry := range entries {
		if query != "" && !strings.Contains(strings.ToLower(entry.Message), query) {
			continue
		}
		style := muted
		if entry.Stream == "stderr" {
			style = failure
		}
		if entry.Stream == "supervisor" {
			style = title
		}
		lines = append(lines, muted.Render(entry.Timestamp.Format("15:04:05"))+" "+style.Render(entry.Stream)+"  "+entry.Message)
	}
	if len(lines) == 0 {
		lines = append(lines, muted.Render("No matching log lines."))
	}
	if query != "" {
		lines = append(lines, muted.Render(fmt.Sprintf("%d retained lines", len(entries))))
	}
	m.logContentCache = strings.Join(lines, "\n")
	return m.logContentCache
}

func details(r row) string {
	if r.group {
		return title.Render(safe(r.name)) + "\n" + fmt.Sprintf("%d of %d services active", r.active, r.count)
	}
	if r.key == "" {
		return "No service selected."
	}
	s := r.service
	status := r.status
	command := s.Cmd
	for _, arg := range s.Args {
		command += " " + strconv.Quote(arg)
	}
	ports := []string{}
	for _, port := range s.Ports {
		ports = append(ports, strconv.Itoa(port))
	}
	if len(ports) == 0 {
		ports = append(ports, "background")
	}
	lines := []string{title.Render(safe(r.name)), muted.Render(r.key), "",
		"State      " + string(status.State), "Health     " + string(status.Health) + " (" + s.Health.Type + ")",
		"Command    " + safe(command), "Directory  " + safe(s.Dir), "Ports      " + strings.Join(ports, ", "),
	}
	if status.PID != 0 {
		lines = append(lines, fmt.Sprintf("PID        %d", status.PID), "Uptime     "+time.Since(status.StartedAt).Truncate(time.Second).String())
	}
	if status.ExitCode != nil {
		lines = append(lines, fmt.Sprintf("Exit code  %d", *status.ExitCode))
	}
	if len(s.DependsOn) > 0 {
		lines = append(lines, "Depends on "+strings.Join(s.DependsOn, ", "))
	}
	if s.OpenURL != "" {
		lines = append(lines, "URL        "+safe(s.OpenURL))
	}
	return strings.Join(lines, "\n")
}

func (m *model) diagnostics() string {
	var issues []string
	if m.snapshot.ConfigError != "" {
		issues = append(issues, failure.Render("Configuration")+"  "+safe(m.snapshot.ConfigError))
	}
	for _, p := range m.snapshot.Projects {
		for _, spec := range p.Services {
			status := m.snapshot.Statuses[spec.Key]
			if status.Diagnostic != "" {
				issues = append(issues, warning.Render(spec.Key)+"  "+safe(status.Diagnostic))
			}
		}
	}
	if len(issues) == 0 {
		return muted.Render("No diagnostics.")
	}
	return strings.Join(issues, "\n")
}

func (m *model) helpView() string {
	lines := []string{
		title.Render("DEVLAUNCHER  /  KEYBOARD"),
		"↑ ↓ / k j  Move or scroll     Enter  Start / stop",
		"Space      Expand group       r      Restart",
		"a / x      Start / stop all   q      Quit",
		"o          Open URL           F5     Reload configuration",
		"Tab        Change focus       1–3    Switch panel",
		"/          Filter logs        f      Toggle follow",
		"g / G      First / last line  c / e  Clear / export logs",
		"m          Sample CPU and RAM for the selected service",
		"Ctrl+C     Stop and quit      ?      Close help",
	}
	for i := range lines {
		lines[i] = fit(lines[i], m.width)
	}
	return strings.Join(lines[:min(len(lines), m.height)], "\n")
}

func fit(text string, width int) string {
	return lipgloss.NewStyle().MaxWidth(max(1, width)).Render(text)
}

func safe(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}
