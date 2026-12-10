package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/vegacla/dev-launcher-tui/internal/diagnostics"
	"github.com/vegacla/dev-launcher-tui/internal/logs"
)

type logReference struct {
	ref    diagnostics.SourceReference
	stream string
}

type sourceChoices struct {
	options    []logReference
	candidates []diagnostics.Candidate
	item       logReference
	cursor     int
}

type referenceMsg struct {
	id         uint64
	item       logReference
	candidates []diagnostics.Candidate
	err        error
}

type issue struct {
	text string
	item *logReference
}

type codeLogState struct {
	view                   viewport.Model
	key, filter, signature string
	cursor                 int
	follow                 bool
	entries                []logs.Entry
}

func (m *model) refs(key string, entry logs.Entry) []logReference {
	if !m.settings.Diagnostics.SourceReferences.Enabled {
		return nil
	}
	var result []logReference
	for _, ref := range m.detector.Parse(key, entry.Message) {
		result = append(result, logReference{ref, entry.Stream})
	}
	return result
}

func (m *model) selectLogReference(key string, entry logs.Entry) tea.Cmd {
	choices := m.refs(key, entry)
	switch len(choices) {
	case 0:
		m.setNotice(noticeWarning, "No source reference on this log line")
		return nil
	case 1:
		return m.resolveReference(choices[0])
	default:
		m.choices = &sourceChoices{options: choices}
		return nil
	}
}

func (m *model) resolveReference(item logReference) tea.Cmd {
	project, service := m.projectFor(item.ref.ServiceID)
	if service.Key == "" {
		m.setNotice(noticeWarning, "The service is no longer configured")
		return nil
	}
	if !m.settings.Viewer.Enabled {
		m.setNotice(noticeWarning, "Source preview is disabled")
		return nil
	}
	m.cancelSourceResolution()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelReference = cancel
	id, follow := m.referenceID, m.settings.Explorer.FollowSymlinks
	m.setNotice(noticeInfo, "Locating source file...")
	slots := m.workspaceIO
	return func() tea.Msg {
		if !acquireWorkspaceIO(ctx, slots) {
			return nil
		}
		defer func() { <-slots }()
		candidates, err := diagnostics.Resolve(ctx, item.ref.Path, service.Dir, project.Dir, follow)
		return referenceMsg{id, item, candidates, err}
	}
}

func (m *model) receiveReference(msg referenceMsg) tea.Cmd {
	if msg.id != m.referenceID {
		return nil
	}
	m.cancelSourceResolution()
	if msg.err != nil {
		m.setNotice(noticeError, msg.err.Error())
		return nil
	}
	if len(msg.candidates) > 1 {
		m.setNotice(noticeInfo, "")
		m.choices = &sourceChoices{item: msg.item, candidates: msg.candidates}
		return nil
	}
	return m.openReference(msg.item, msg.candidates[0])
}

func (m *model) openReference(item logReference, candidate diagnostics.Candidate) tea.Cmd {
	current := m.s.Snapshot()
	project, service := projectFor(current.Projects, item.ref.ServiceID)
	if service.Key == "" || (candidate.Scope.Dir != project.Dir && candidate.Scope.Dir != service.Dir) ||
		!current.Workspace.Viewer.Enabled || !current.Workspace.Diagnostics.SourceReferences.Enabled ||
		(candidate.Scope.FollowSymlinks && !current.Workspace.Explorer.FollowSymlinks) {
		m.setNotice(noticeWarning, "Source location is no longer available in the current configuration")
		return nil
	}
	if m.mode != codeMode {
		returnMode := m.mode
		m.returnMode = &returnMode
	}
	m.mode = codeMode
	m.setNotice(noticeInfo, "")
	m.code.logService = service.Key
	label := project.Name + " / project"
	m.code.serviceRoot = candidate.Scope.Dir != project.Dir
	if m.code.serviceRoot {
		label = service.Name + " / service"
	}
	tree := m.setCodeRoot(candidate.Scope.Dir, label, false)
	m.resizeCode()
	m.refreshCodeLogs()
	return tea.Batch(tree, m.openDocument(candidate.Relative, item.ref.Line, item.ref.Column,
		"From "+service.Name+" / "+item.stream, true))
}

func (m *model) choiceKey(k string) tea.Cmd {
	choice := m.choices
	size := len(choice.options) + len(choice.candidates)
	switch k {
	case "esc":
		m.choices = nil
	case "enter":
		m.choices = nil
		if len(choice.candidates) > 0 {
			return m.openReference(choice.item, choice.candidates[choice.cursor])
		}
		return m.resolveReference(choice.options[choice.cursor])
	default:
		choice.cursor = max(0, min(size-1, choice.cursor+movement(k, m.height-4)))
	}
	return nil
}

func referenceLabel(ref diagnostics.SourceReference) string {
	label := ref.Path + ":" + strconv.Itoa(ref.Line)
	if ref.Column > 0 {
		label += ":" + strconv.Itoa(ref.Column)
	}
	return safe(label)
}

func (m *model) choiceView() string {
	choice := m.choices
	lines := []string{m.modeHeader(), m.separator(), m.theme.title.Render("Select source reference")}
	size := len(choice.options) + len(choice.candidates)
	first := visibleOffset(0, choice.cursor, size, max(1, m.height-5))
	for i := first; i < min(size, first+m.height-5); i++ {
		var line string
		if len(choice.candidates) > 0 {
			line = safe(choice.candidates[i].Path)
		} else {
			line = referenceLabel(choice.options[i].ref)
		}
		if i == choice.cursor {
			line = m.theme.highlight.Render("> " + line)
		} else {
			line = "  " + line
		}
		lines = append(lines, line)
	}
	lines = append(lines, m.theme.muted.Render("j/k Move  Enter Open  Esc Back"))
	return padPanel(lines, m.width, m.height)
}

func (m *model) refreshDiagnostics() {
	var items []issue
	var signature strings.Builder
	signature.WriteString(m.selectedRow().key)
	if problem := m.snapshot.ConfigError; problem != "" {
		items = append(items, issue{text: "Configuration · " + problem})
		signature.WriteString(problem)
	}
	for _, project := range m.snapshot.Projects {
		for _, service := range project.Services {
			status := m.snapshot.Statuses[service.Key]
			if status.Diagnostic != "" {
				items = append(items, issue{text: service.Key + " · " + status.Diagnostic})
				signature.WriteString(service.Key + status.Diagnostic)
			}
		}
	}
	project, _ := m.projectFor(m.selectedRow().key)
	if m.settings.Diagnostics.SourceReferences.Enabled {
		for _, service := range project.Services {
			last := m.s.Logs.Entries(service.Key, 0, 1)
			if len(last) > 0 {
				fmt.Fprintf(&signature, " %s:%d", service.Key, last[0].Sequence)
			}
		}
	}
	value := signature.String()
	if value == m.issueSignature {
		return
	}
	m.issueSignature = value
	if m.settings.Diagnostics.SourceReferences.Enabled {
		count := 0
		for _, service := range project.Services {
			entries := m.s.Logs.Entries(service.Key, 0, 100)
			for i := len(entries) - 1; i >= 0 && count < 100; i-- {
				for _, item := range m.refs(service.Key, entries[i]) {
					items = append(items, issue{text: service.Key + " / " + item.stream + " · " + referenceLabel(item.ref), item: &item})
					count++
					if count == 100 {
						break
					}
				}
			}
		}
	}
	m.issues = items
	m.issueCursor = max(0, min(m.issueCursor, len(items)-1))
}

func (m *model) diagnosticsKey(k string) tea.Cmd {
	switch k {
	case "esc":
		return m.switchMode(servicesMode)
	case "f5":
		m.issueSignature = ""
		m.refreshDiagnostics()
	case "enter":
		if len(m.issues) > 0 && m.issues[m.issueCursor].item != nil {
			return m.resolveReference(*m.issues[m.issueCursor].item)
		}
	default:
		m.issueCursor = max(0, min(len(m.issues)-1, m.issueCursor+movement(k, m.height-6)))
	}
	return nil
}

func (m *model) diagnosticsView() string {
	project, _ := m.projectFor(m.selectedRow().key)
	lines := []string{m.modeHeader(), m.separator(), m.theme.title.Render("DIAGNOSTICS  " + safe(project.Name))}
	height := max(1, m.height-6)
	first := visibleOffset(0, m.issueCursor, len(m.issues), height)
	for i := first; i < min(len(m.issues), first+height); i++ {
		item := m.issues[i]
		label := "! " + safe(item.text)
		if item.item != nil {
			label = "@ " + safe(item.text)
		}
		if i == m.issueCursor {
			label = m.theme.highlight.Render("> " + label)
		} else {
			label = "  " + label
		}
		lines = append(lines, label)
	}
	if len(m.issues) == 0 {
		lines = append(lines, m.theme.muted.Render("No diagnostics."))
	}
	for len(lines) < m.height-3 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator(), m.noticeLabel(), m.workspaceFooter())
	return padPanel(lines, m.width, m.height)
}

func selectLog(view *viewport.Model, cursor *int, count, delta int) {
	if count == 0 {
		return
	}
	*cursor = max(0, min(count-1, *cursor+delta))
	if *cursor < view.YOffset() {
		view.SetYOffset(*cursor)
	}
	if *cursor >= view.YOffset()+view.Height() {
		view.SetYOffset(*cursor - view.Height() + 1)
	}
}

func (m *model) renderLog(key string, entry logs.Entry) string {
	style := m.theme.text
	if entry.Stream == "stderr" {
		style = m.theme.stderr
	}
	if entry.Stream == "supervisor" {
		style = m.theme.title
	}
	upper := strings.ToUpper(entry.Message)
	switch {
	case strings.Contains(upper, "ERROR"), strings.Contains(upper, "TRACEBACK"):
		style = m.theme.failure
	case strings.Contains(upper, "WARN"):
		style = m.theme.warning
	}
	var body strings.Builder
	offset := 0
	if m.settings.Diagnostics.SourceReferences.Enabled {
		for _, ref := range m.detector.Parse(key, entry.Message) {
			if ref.Start < offset || ref.End <= ref.Start || ref.End > len(entry.Message) {
				continue
			}
			body.WriteString(style.Render(entry.Message[offset:ref.Start]))
			body.WriteString(style.Underline(true).Render(entry.Message[ref.Start:ref.End]))
			offset = ref.End
		}
	}
	body.WriteString(style.Render(entry.Message[offset:]))
	stream := m.theme.muted
	if entry.Stream == "stderr" {
		stream = m.theme.stderr
	}
	return m.theme.muted.Render(entry.Timestamp.Format("15:04:05")) + "  " + stream.Width(10).Render(entry.Stream) + "  " + body.String()
}

func (m *model) filteredLogs(key string, entries []logs.Entry, query string) ([]logs.Entry, []string) {
	query = strings.ToLower(query)
	var selected []logs.Entry
	var lines []string
	for _, entry := range entries {
		if query != "" && !strings.Contains(strings.ToLower(entry.Message), query) {
			continue
		}
		selected = append(selected, entry)
		lines = append(lines, m.renderLog(key, entry))
	}
	return selected, lines
}

func retainLogCursor(previous []logs.Entry, old int, entries []logs.Entry) int {
	if old >= 0 && old < len(previous) {
		for i, e := range entries {
			if e.Sequence == previous[old].Sequence {
				return i
			}
		}
	}
	return max(0, min(old, len(entries)-1))
}

func (m *model) refreshCodeLogs() {
	l := &m.codeLogs
	if !m.code.logsVisible || m.mode != codeMode {
		return
	}
	d := m.codeLayout()
	l.view.SetWidth(max(1, m.width))
	l.view.SetHeight(max(1, d.logHeight-1))
	_, service := m.projectFor(m.code.logService)
	if l.key != service.Key {
		l.key, l.signature, l.cursor = service.Key, "", 0
	}
	entries := m.s.Logs.Entries(l.key, 0, 0)
	var first, last uint64
	if len(entries) > 0 {
		first, last = entries[0].Sequence, entries[len(entries)-1].Sequence
	}
	signature := fmt.Sprintf("%s:%d:%d", l.filter, first, last)
	if l.signature != signature {
		selected, lines := m.filteredLogs(l.key, entries, l.filter)
		l.cursor = retainLogCursor(l.entries, l.cursor, selected)
		l.entries, l.signature = selected, signature
		l.view.SetContentLines(lines)
	}
	l.view.StyleLineFunc = func(index int) lipgloss.Style {
		if index == l.cursor && m.code.focus == logsPanel {
			return m.theme.currentLineStyle
		}
		return lipgloss.NewStyle()
	}
	if l.follow {
		l.cursor = max(0, len(l.entries)-1)
		l.view.GotoBottom()
	}
}

func (m *model) cancelSourceResolution() {
	m.referenceID++
	if m.cancelReference != nil {
		m.cancelReference()
		m.cancelReference = nil
	}
}

func (m *model) codeLogKey(k string, key tea.KeyPressMsg) tea.Cmd {
	l := &m.codeLogs
	if delta := movement(k, l.view.Height()); delta != 0 {
		l.follow = false
		selectLog(&l.view, &l.cursor, len(l.entries), delta)
		return nil
	}
	switch k {
	case "g":
		l.follow = false
		l.cursor = 0
		l.view.GotoTop()
	case "G":
		l.follow = true
		m.refreshCodeLogs()
	case "f":
		l.follow = !l.follow
		m.refreshCodeLogs()
	case "c":
		m.s.Logs.Clear(l.key)
		m.refreshCodeLogs()
	case "/":
		return m.prompt("code-logs", "Filter logs: ", l.filter)
	case "enter":
		if l.cursor < len(l.entries) {
			return m.selectLogReference(l.key, l.entries[l.cursor])
		}
	case "left", "right":
		l.view, _ = l.view.Update(key)
	}
	return nil
}

func (m *model) codeLogView(height int) string {
	l := &m.codeLogs
	label := "LOGS"
	if l.key != "" {
		label += "  " + l.key
	}
	if l.filter != "" {
		label += "  /" + safe(l.filter)
	}
	if !l.follow {
		label += "  | paused"
	}
	lines := []string{m.theme.title.Render(label)}
	if len(l.entries) == 0 {
		lines = append(lines, m.theme.muted.Render("No matching log lines."))
	} else {
		lines = append(lines, strings.Split(l.view.View(), "\n")...)
	}
	return padPanel(lines, m.width, height)
}
