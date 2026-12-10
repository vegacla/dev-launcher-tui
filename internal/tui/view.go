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

var serviceTabs = [...]string{"Logs", "Details", "Diagnostics"}

type dimensions struct {
	wide                                           bool
	listWidth, panelWidth, listHeight, panelHeight int
}

func (d dimensions) panelTop() int {
	if d.wide {
		return 1
	}
	return serviceContentTop + d.listHeight + 2
}

func (m *model) layout() dimensions {
	w, h := max(24, m.width), max(8, m.height-2)
	if w >= 84 {
		left := min(52, max(43, w*42/100))
		return dimensions{true, left - 2, w - left - 3, h - 3, h - 2}
	}
	left := min(10, max(4, h/3))
	return dimensions{false, w - 2, w - 2, left - 3, h - left - 3}
}

func (m *model) View() tea.View {
	var out string
	switch {
	case m.width < 24 || m.height < 10:
		out = fit("Resize terminal ? q quit", m.width)
	case m.portRecovery != nil:
		out = m.portRecoveryView()
	case m.choices != nil && m.confirmation == "":
		out = m.choiceView()
	case m.mode == codeMode:
		out = m.codeView()
	case m.mode == diagnosticsMode:
		out = m.diagnosticsView()
	default:
		out = m.servicesView()
	}
	if m.help && m.width >= 24 && m.height >= 10 {
		out = m.withHelp(out)
	}
	v := tea.NewView(out)
	v.AltScreen = true
	v.WindowTitle = applicationTitle
	if m.settings.UI.Theme != "auto" {
		v.BackgroundColor = m.theme.background
		v.ForegroundColor = m.theme.foreground
	}
	if m.mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

func (m *model) servicesView() string {
	d := m.layout()
	left := m.frame("Services", m.list(d), d.listWidth+2, d.listHeight+3, !m.panelFocus)
	label := "? " + serviceTabs[m.tab] + " ?"
	if m.settings.UI.ASCII {
		label = "< " + serviceTabs[m.tab] + " >"
	}
	if m.tab == 0 && d.panelWidth >= 35 {
		if m.follow {
			label += "  ?  Following"
		} else {
			label += "  ?  Paused"
		}
		if m.filter != "" {
			label += "  /" + safe(m.filter)
		}
	}
	right := m.frame(label, m.panel.View(), d.panelWidth+2, d.panelHeight+2, m.panelFocus)
	body := left + "\n\n" + right
	if d.wide {
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" \n", d.listHeight+2)+" ", right)
	}
	footer := m.footer(m.shortcuts(shortcut{"j/k", "Move"}, shortcut{"Enter", "Start/stop"}, shortcut{"Tab", "Focus"}, shortcut{"[/]", "Panel"}, shortcut{"?", "Help"}))
	if m.panelFocus && m.tab == 0 {
		footer = m.footer(m.shortcuts(shortcut{"j/k", "Select log"}, shortcut{"Enter", "Open reference"}, shortcut{"/", "Filter"}, shortcut{"[/]", "Panel"}))
	}
	if m.searching {
		footer = fit(m.input.View(), m.width)
	}
	return strings.Join([]string{m.modeHeader(), body, footer}, "\n")
}

type serviceColumns struct{ name, state, port, uptime, cpu int }

func columns(width int) serviceColumns {
	c := serviceColumns{state: 10, port: 6}
	if width >= 30 {
		c.uptime = 6
	}
	if width >= 39 {
		c.cpu = 5
	}
	c.name = width - 3 - c.state - c.port - c.uptime - c.cpu
	return c
}

func (m *model) list(d dimensions) string {
	c := columns(d.listWidth)
	field := func(text string, width int) string {
		if width == 0 {
			return ""
		}
		text = fit(text, width-1)
		return text + strings.Repeat(" ", width-lipgloss.Width(text))
	}
	header := field("Service", c.name) + field("State", c.state) + field("Port", c.port) + field("Up", c.uptime) + field("CPU", c.cpu)
	lines := []string{"   " + m.theme.muted.Render(header)}
	for i := m.listOffset; i < min(len(m.rows), m.listOffset+d.listHeight); i++ {
		r := m.rows[i]
		pointer := " "
		if i == m.selected {
			pointer = m.theme.title.Render(m.symbol("?", ">"))
		}
		if r.group {
			twisty := m.symbol("?", "v")
			if m.closed[r.key] {
				twisty = m.symbol("?", ">")
			}
			name := field(safe(r.name), c.name)
			if i == m.selected {
				name = m.theme.highlight.Render(name)
			}
			lines = append(lines, pointer+twisty+" "+name+m.theme.muted.Render(fmt.Sprintf("%d/%d active", r.active, r.count)))
			continue
		}
		name := field(safe(r.name), c.name)
		if i == m.selected {
			name = m.theme.highlight.Render(name)
		}
		icon, label, style := m.statusAppearance(r.status)
		state := field(style.Render(icon+" "+label), c.state)
		port := "?"
		if len(r.service.Ports) > 0 {
			port = strconv.Itoa(r.service.Ports[0])
		}
		graph := ""
		if c.cpu > 0 {
			graph = m.cpuSparkline(r.status, c.cpu-1)
		}
		line := pointer + "  " + name + state + m.theme.muted.Render(field(port, c.port)+field(uptime(r.status), c.uptime)) + field(graph, c.cpu)
		lines = append(lines, line)
	}
	return padPanel(lines, d.listWidth, d.listHeight+1)
}

func (m *model) statusAppearance(status supervisor.Status) (string, string, lipgloss.Style) {
	switch {
	case status.State == supervisor.Failed || status.State == supervisor.Blocked:
		return m.symbol("?", "x"), string(status.State), m.theme.failure
	case status.Health == supervisor.Unhealthy:
		return "!", string(status.Health), m.theme.warning
	case status.State == supervisor.Starting || status.Health == supervisor.Pending:
		return m.spinner.View(), "checking", m.theme.warning
	case status.Ready():
		return m.symbol("?", "*"), string(status.State), m.theme.title
	case status.Active():
		return m.symbol("?", "~"), string(status.State), m.theme.warning
	default:
		return m.symbol("?", "o"), string(status.State), m.theme.muted
	}
}

func uptime(status supervisor.Status) string {
	if status.StartedAt.IsZero() || !status.Active() {
		return "?"
	}
	elapsed := time.Since(status.StartedAt)
	if elapsed >= 24*time.Hour {
		return fmt.Sprintf("%dd", int(elapsed/(24*time.Hour)))
	}
	if elapsed >= time.Hour {
		return fmt.Sprintf("%dh", int(elapsed/time.Hour))
	}
	if elapsed >= time.Minute {
		return fmt.Sprintf("%dm", int(elapsed/time.Minute))
	}
	return fmt.Sprintf("%ds", max(0, int(elapsed/time.Second)))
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
		content = m.details(r)
	case 2:
		content = m.diagnostics()
	}
	if content != m.loadedContent {
		m.panel.SetContent(content)
		m.loadedContent = content
	}
	if m.tab == 0 && m.follow {
		m.logCursor = max(0, len(m.logEntries)-1)
		m.panel.GotoBottom()
	}
	m.panel.StyleLineFunc = func(index int) lipgloss.Style {
		if m.tab == 0 && m.panelFocus && index == m.logCursor && index < len(m.logEntries) {
			return m.theme.currentLineStyle
		}
		return lipgloss.NewStyle()
	}
}

func (m *model) logContent(r row) string {
	if r.group || r.key == "" {
		m.logKey = ""
		m.logEntries = nil
		return m.theme.muted.Render("Select a service to inspect its logs.")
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
		m.logEntries = nil
		m.logContentCache = m.theme.muted.Render("No log lines yet.")
		return m.logContentCache
	}
	selected, lines := m.filteredLogs(r.key, entries, query)
	m.logCursor = retainLogCursor(m.logEntries, m.logCursor, selected)
	m.logEntries = selected
	if len(lines) == 0 {
		lines = append(lines, m.theme.muted.Render("No matching log lines."))
	}
	if query != "" {
		lines = append(lines, m.theme.muted.Render(fmt.Sprintf("%d retained lines", len(entries))))
	}
	m.logContentCache = strings.Join(lines, "\n")
	return m.logContentCache
}

func (m *model) details(r row) string {
	if r.group {
		return m.theme.title.Render(safe(r.name)) + "\n" + fmt.Sprintf("%d of %d services active", r.active, r.count)
	}
	if r.key == "" {
		return "No service selected."
	}

	s, status := r.service, r.status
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
	makeRow := func(label, value string) string {
		return lipgloss.JoinHorizontal(lipgloss.Top, m.theme.muted.Width(12).Render(label), value)
	}
	icon, label, style := m.statusAppearance(status)
	block := m.theme.neutralBlock
	switch style.GetForeground() {
	case m.theme.title.GetForeground():
		block = m.theme.accentBlock
	case m.theme.failure.GetForeground():
		block = m.theme.failureBlock
	case m.theme.warning.GetForeground():
		block = m.theme.warningBlock
	}
	lines := []string{m.theme.title.Render(safe(r.name)), m.theme.muted.Render(r.key), "",
		makeRow("State", block.Render(" "+icon+" "+label+" ")),
		makeRow("Health", fmt.Sprintf("%s (%s)", status.Health, s.Health.Type)),
		makeRow("Command", safe(command)), makeRow("Directory", safe(s.Dir)), makeRow("Ports", strings.Join(ports, ", ")),
	}
	if status.PID != 0 {
		lines = append(lines, makeRow("PID", strconv.Itoa(status.PID)), makeRow("Uptime", uptime(status)))
	}
	if status.ExitCode != nil {
		lines = append(lines, makeRow("Exit code", strconv.Itoa(*status.ExitCode)))
	}
	if len(s.DependsOn) > 0 {
		lines = append(lines, makeRow("Depends on", strings.Join(s.DependsOn, ", ")))
	}
	if s.OpenURL != "" {
		lines = append(lines, makeRow("URL", safe(s.OpenURL)))
	}
	if history := m.usage[status.Key]; history.runID == status.RunID && status.Active() && len(history.samples) > 0 {
		last := history.samples[len(history.samples)-1]
		lines = append(lines, makeRow("CPU", fmt.Sprintf("%.1f%%  %s", last.CPUPercent, m.cpuSparkline(status, 8))),
			makeRow("RAM", fmt.Sprintf("%.1f MiB  %s", float64(last.ResidentBytes)/(1<<20), m.memorySparkline(history))))
	}
	return strings.Join(lines, "\n")
}

func (m *model) diagnostics() string {
	var issues []string
	if m.snapshot.ConfigError != "" {
		issues = append(issues, m.theme.failure.Render("Configuration")+"  "+safe(m.snapshot.ConfigError))
	}
	for _, p := range m.snapshot.Projects {
		for _, spec := range p.Services {
			status := m.snapshot.Statuses[spec.Key]
			if status.Diagnostic != "" {
				issues = append(issues, m.theme.warning.Render(spec.Key)+"  "+safe(status.Diagnostic))
			}
		}
	}
	if len(issues) == 0 {
		return m.theme.muted.Render("No diagnostics.")
	}
	return strings.Join(issues, "\n")
}

func (m *model) withHelp(background string) string {
	hints := []string{
		m.theme.title.Render("General"),
		m.shortcuts(shortcut{"1/2/3", "Modes"}, shortcut{"Tab", "Focus"}, shortcut{"F2", "Mouse"}),
		m.shortcuts(shortcut{"q", "Quit"}, shortcut{"Ctrl+C", "Safe stop"}, shortcut{"? / Esc", "Close"}),
		"",
	}
	switch m.mode {
	case codeMode:
		hints = append(hints, m.theme.title.Render("Explorer"),
			m.shortcuts(shortcut{"j/k", "Move"}, shortcut{"h/l", "Expand/collapse"}, shortcut{"Enter", "Open"}),
			m.shortcuts(shortcut{"/", "Find files"}, shortcut{".", "Hidden"}, shortcut{"p", "Root"}, shortcut{"y/Y", "Copy path"}),
			"", m.theme.title.Render("Source and logs"),
			m.shortcuts(shortcut{"j/k", "Scroll"}, shortcut{"h/l", "Horizontal"}, shortcut{"g/G", "First/last"}),
			m.shortcuts(shortcut{":", "Line"}, shortcut{"/", "Find text"}, shortcut{"n/N", "Matches"}, shortcut{"s", "Case"}),
			m.shortcuts(shortcut{"w", "Wrap"}, shortcut{"#", "Numbers"}, shortcut{"e", "Editor"}, shortcut{"d", "Close"}),
			m.shortcuts(shortcut{"b", "Logs"}, shortcut{"f", "Follow"}, shortcut{"c", "Clear"}, shortcut{"F5", "Reload"}))
	case diagnosticsMode:
		hints = append(hints, m.theme.title.Render("Diagnostics"),
			m.shortcuts(shortcut{"j/k", "Move"}, shortcut{"Enter", "Open reference"}, shortcut{"F5", "Refresh"}),
			m.shortcuts(shortcut{"Esc", "Services"}))
	default:
		hints = append(hints, m.theme.title.Render("Services"),
			m.shortcuts(shortcut{"j/k", "Move"}, shortcut{"Enter", "Start/stop"}, shortcut{"Space", "Expand"}),
			m.shortcuts(shortcut{"r", "Restart"}, shortcut{"a/x", "Start/stop all"}, shortcut{"o", "Open URL"}),
			m.shortcuts(shortcut{"m", "Sample CPU/RAM"}, shortcut{"F5", "Reload YAML"}),
			"", m.theme.title.Render("Service panel"),
			m.shortcuts(shortcut{"[/]", "Change panel"}, shortcut{"/", "Filter logs"}, shortcut{"f", "Follow"}),
			m.shortcuts(shortcut{"g/G", "First/last"}, shortcut{"c/e", "Clear/export"}, shortcut{"Enter", "Open reference"}))
	}
	width := min(m.width-2, max(46, min(76, m.width-4)))
	height := min(m.height-2, len(hints)+2)
	for i, line := range hints {
		hints[i] = m.theme.dialog.Width(width - 2).MaxWidth(width - 2).Inline(true).Render(line)
	}
	dialog := m.frame("Keyboard and mouse", strings.Join(hints, "\n"), width, height, true)
	return lipgloss.NewCompositor(lipgloss.NewLayer(background), lipgloss.NewLayer(dialog).X((m.width-width)/2).Y((m.height-height)/2).Z(1)).Render()
}

func fit(text string, width int) string {
	if width <= 0 {
		return ""
	}
	return lipgloss.NewStyle().MaxWidth(max(1, width)).Render(text)
}

func safe(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, text)
}

func (m *model) symbol(standard, ascii string) string {
	if m.settings.UI.ASCII {
		return ascii
	}
	return standard
}
