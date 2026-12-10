package tui

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/diagnostics"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
	"github.com/vegacla/dev-launcher-tui/internal/viewer"
)

func newModel(ctx context.Context, s *supervisor.Supervisor, path string) *model {
	m := &model{
		ctx: ctx, workspaceIO: make(chan struct{}, 4), s: s, path: path, closed: make(map[string]bool), follow: true, mouse: true,
		input: textinput.New(), panel: viewport.New(), width: 80, height: 24,
		theme: newTheme(true), spinner: spinner.New(spinner.WithSpinner(spinner.Dot)), usage: make(map[string]usageHistory),
	}
	m.input.Prompt = "/ "
	m.input.Placeholder = "Filter logs"
	m.input.CharLimit = 160
	m.code.pane = viewport.New()
	m.codeLogs.view = viewport.New()
	m.codeLogs.follow = true
	m.refresh()
	m.configure(m.snapshot.Workspace)
	switch m.settings.UI.InitialMode {
	case "code":
		m.mode = codeMode
	case "diagnostics":
		m.mode = diagnosticsMode
	}
	return m
}

func acquireWorkspaceIO(ctx context.Context, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (m *model) configure(settings config.Workspace) bool {
	if reflect.DeepEqual(m.settings, settings) {
		return false
	}
	m.settings = settings
	m.applyTheme(settings.UI.Theme)
	m.spinner.Spinner = spinner.Dot
	if settings.UI.ASCII {
		m.spinner.Spinner = spinner.Line
	}
	m.code.showHidden = settings.Explorer.ShowHidden
	m.code.wrap = settings.Viewer.WordWrap
	m.code.numbers = settings.Viewer.LineNumbers
	m.code.logsVisible = settings.UI.Logs.VisibleInCodeMode
	m.code.cache = viewer.NewCache(settings.Viewer.Cache.MaxFiles, settings.Viewer.Cache.MaxBytes)
	m.code.needsLayout = true
	m.detector = diagnostics.NewDetector(settings.Diagnostics.SourceReferences.Languages)
	m.issueSignature = ""
	return true
}

func (m *model) switchMode(mode workMode) tea.Cmd {
	m.choices = nil
	m.cancelSourceResolution()
	if mode == codeMode && !m.settings.Explorer.Enabled && !m.settings.Viewer.Enabled {
		m.setNotice(noticeWarning, "Code mode is disabled")
		return nil
	}
	m.mode = mode
	switch mode {
	case codeMode:
		if !m.settings.Explorer.Enabled {
			m.code.focus = sourcePanel
		} else if !m.settings.Viewer.Enabled && m.code.focus == sourcePanel {
			m.code.focus = treePanel
		}
		cmd := m.ensureCodeRoot()
		m.resizeCode()
		m.refreshCodeLogs()
		return tea.Batch(cmd, m.recolorCode())
	case diagnosticsMode:
		m.refreshDiagnostics()
	default:
		m.refreshPanel()
	}
	return nil
}

func (m *model) prompt(kind, label, value string) tea.Cmd {
	m.promptKind = kind
	m.input.Prompt = label
	m.input.Placeholder = ""
	m.input.SetValue(value)
	m.input.SetWidth(max(1, m.width-lipgloss.Width(label)-1))
	return m.input.Focus()
}

func (m *model) finishPrompt(apply bool) tea.Cmd {
	kind, value := m.promptKind, m.input.Value()
	m.promptKind = ""
	m.input.Blur()
	if !apply {
		return nil
	}
	switch kind {
	case "files":
		if strings.TrimSpace(value) == "" {
			m.code.cancelSearch()
			return nil
		}
		return m.startFileSearch(value)
	case "source":
		return m.searchText(value, true, 0)
	case "line":
		line, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			m.setNotice(noticeWarning, "Enter a valid line number")
			return nil
		}
		m.jumpTo(line, 0)
	case "code-logs":
		m.codeLogs.filter = value
		m.refreshCodeLogs()
	}
	return nil
}

type codeDimensions struct {
	sourceWidth, treeWidth, mainHeight, logHeight int
	narrow                                        bool
}

func (m *model) codeLayout() codeDimensions {
	d := codeDimensions{sourceWidth: max(1, m.width), treeWidth: max(1, m.width), mainHeight: max(2, m.height-6)}
	d.narrow = m.width < 84 || !m.settings.Explorer.Enabled || !m.settings.Viewer.Enabled
	if !d.narrow {
		d.treeWidth = max(18, m.width*m.settings.UI.Explorer.WidthPercent/100)
		d.sourceWidth = max(1, m.width-d.treeWidth-1)
	}
	if m.code.logsVisible {
		if m.width >= 84 && m.height >= 26 {
			d.logHeight = max(3, d.mainHeight*m.settings.UI.Logs.HeightPercent/100)
			d.mainHeight -= d.logHeight + 1
		} else if m.code.focus == logsPanel {
			d.logHeight = d.mainHeight
			d.mainHeight = 0
		}
	}
	return d
}

const tabGap = 2

func (m *model) renderTabs(labels []string, active int) string {
	var out strings.Builder
	for i, label := range labels {
		if i > 0 {
			out.WriteString(strings.Repeat(" ", tabGap))
		}
		if i == active {
			out.WriteString(m.theme.title.Render(label))
		} else {
			out.WriteString(m.theme.muted.Render(label))
		}
	}
	return out.String()
}

func (m *model) codePanelTabs() ([]string, []codePanel) {
	var labels []string
	var panels []codePanel
	if m.settings.Explorer.Enabled {
		labels, panels = append(labels, "Explorer"), append(panels, treePanel)
	}
	if m.settings.Viewer.Enabled {
		labels, panels = append(labels, "Source"), append(panels, sourcePanel)
	}
	return append(labels, "Logs"), append(panels, logsPanel)
}

func (m *model) mainCodePanel() codePanel {
	if m.settings.Explorer.Enabled && (m.code.focus == treePanel || !m.settings.Viewer.Enabled) {
		return treePanel
	}
	return sourcePanel
}

func (m *model) focusCodePanel(panel codePanel) {
	if m.code.focus != panel {
		m.code.focus = panel
		m.resizeCode()
	}
	if panel == logsPanel {
		m.refreshCodeLogs()
	}
}

func (m *model) codeView() string {
	d := m.codeLayout()
	labels, panels := m.codePanelTabs()
	active := -1
	for i, panel := range panels {
		if panel == m.code.focus {
			active = i
			break
		}
	}
	parts := []string{m.modeHeader(), fit(m.renderTabs(labels, active), m.width)}
	if d.mainHeight > 0 {
		var main string
		switch {
		case !d.narrow:
			main = lipgloss.JoinHorizontal(lipgloss.Top, m.explorerView(d.treeWidth, d.mainHeight),
				strings.TrimSuffix(strings.Repeat(m.theme.separatorStyle.Render("|")+"\n", d.mainHeight), "\n"),
				m.sourceView(d.sourceWidth, d.mainHeight))
		case m.mainCodePanel() == treePanel:
			main = m.explorerView(d.treeWidth, d.mainHeight)
		default:
			main = m.sourceView(d.sourceWidth, d.mainHeight)
		}
		parts = append(parts, main)
	}
	if d.logHeight > 0 {
		if d.mainHeight > 0 {
			parts = append(parts, m.separator())
		}
		parts = append(parts, m.codeLogView(d.logHeight))
	}
	parts = append(parts, m.separator(), m.codeStatus(), splitLine(m.theme.muted.Render(safe(m.code.origin)), m.noticeLabel(), m.width), m.workspaceFooter())
	return strings.Join(parts, "\n")
}

func (m *model) sourceView(width, height int) string {
	c := &m.code
	label := "SOURCE"
	if c.doc != nil {
		label = safe(c.doc.Relative)
		if c.doc.Truncated {
			label += "  [TRUNCATED]"
		}
	}
	if c.pendingPath != "" {
		label = safe(c.pendingPath)
	}
	lines := []string{m.theme.title.Render(label)}
	switch {
	case !m.settings.Viewer.Enabled:
		lines = append(lines, "Source preview disabled")
	case c.docErr != nil:
		lines = append(lines, m.theme.failure.Render(safe(c.docErr.Error())))
	case c.pendingPath != "":
		lines = append(lines, m.theme.muted.Render("Loading..."))
	case c.doc == nil:
		lines = append(lines, m.theme.muted.Render("Select a file and press Enter."))
	case c.doc.Binary:
		lines = append(lines, m.theme.warning.Render("Binary file or unsupported encoding"), m.theme.muted.Render(fmt.Sprintf("Preview unavailable · %d bytes", c.doc.Size)))
	default:
		lines = append(lines, strings.Split(c.pane.View(), "\n")...)
	}
	return padPanel(lines, width, height)
}

func (m *model) codeStatus() string {
	c := &m.code
	var labels []string
	if c.doc != nil && !c.doc.Binary {
		labels = append(labels, c.doc.Language, c.doc.Encoding, fmt.Sprintf("%d B", c.doc.Size), fmt.Sprintf("Ln %d/%d", max(1, c.line), c.doc.LineCount()), "READ ONLY")
		if c.column > 0 {
			labels = append(labels, fmt.Sprintf("Col %d", c.column))
		}
		if c.doc.Truncated {
			labels = append(labels, "TRUNCATED")
		}
		if c.textPending {
			labels = append(labels, "Searching...")
		} else if c.query != "" {
			if len(c.matches) == 0 {
				labels = append(labels, "0 matches")
			} else {
				labels = append(labels, fmt.Sprintf("Match %d/%d", c.match+1, len(c.matches)))
			}
			if c.caseSensitive {
				labels = append(labels, "case sensitive")
			}
		}
	} else if c.doc != nil {
		labels = append(labels, fmt.Sprintf("%d B", c.doc.Size), "READ ONLY")
	}
	return fit(m.theme.muted.Render(strings.Join(labels, " | ")), m.width)
}

func (m *model) workspaceFooter() string {
	if m.promptKind != "" || m.searching {
		return fit(m.input.View(), m.width)
	}
	var text string
	switch m.mode {
	case diagnosticsMode:
		text = m.shortcuts(shortcut{"j/k", "Move"}, shortcut{"Enter", "Open reference"}, shortcut{"Esc", "Services"}, shortcut{"?", "Help"})
	case codeMode:
		switch m.code.focus {
		case treePanel:
			text = m.shortcuts(shortcut{"j/k", "Navigate"}, shortcut{"Enter", "Open"}, shortcut{"/", "Find files"}, shortcut{"Tab", "Focus"}, shortcut{"?", "Help"})
		case sourcePanel:
			text = m.shortcuts(shortcut{"j/k", "Scroll"}, shortcut{"/", "Search"}, shortcut{":", "Go to line"}, shortcut{"Tab", "Focus"}, shortcut{"?", "Help"})
		case logsPanel:
			text = m.shortcuts(shortcut{"j/k", "Select"}, shortcut{"Enter", "Open reference"}, shortcut{"/", "Filter"}, shortcut{"b", "Hide"}, shortcut{"?", "Help"})
		}
	}
	if m.confirmation != "" {
		return m.footer(text)
	}
	return fit(text, m.width)
}

func (m *model) separator() string {
	return m.theme.separatorStyle.Render(strings.Repeat(m.symbol("─", "-"), max(1, m.width)))
}
