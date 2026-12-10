package tui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/diagnostics"
	"github.com/vegacla/dev-launcher-tui/internal/logs"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

type row struct {
	key, name     string
	group         bool
	service       config.Service
	status        supervisor.Status
	active, count int
}

type model struct {
	theme                                     Theme
	themeReady, lightBackground               bool
	spinner                                   spinner.Model
	spinnerActive                             bool
	usage                                     map[string]usageHistory
	noticeKind                                noticeKind
	noticeUntil                               time.Time
	mouse                                     bool
	lastClick                                 clickHistory
	refreshTitle                              func()
	ctx                                       context.Context
	workspaceIO                               chan struct{}
	settings                                  config.Workspace
	mode                                      workMode
	returnMode                                *workMode
	code                                      codeState
	codeLogs                                  codeLogState
	promptKind                                string
	logEntries                                []logs.Entry
	logCursor                                 int
	detector                                  diagnostics.Detector
	issueSignature                            string
	issues                                    []issue
	issueCursor                               int
	referenceID                               uint64
	cancelReference                           context.CancelFunc
	choices                                   *sourceChoices
	s                                         *supervisor.Supervisor
	path                                      string
	snapshot                                  supervisor.Snapshot
	rows                                      []row
	closed                                    map[string]bool
	selected, listOffset                      int
	width, height                             int
	tab                                       int
	panelFocus, follow, searching, help, busy bool
	filter, notice, loadedContent             string
	logFirst, logLast                         uint64
	logKey                                    string
	logContentCache                           string
	confirmation                              string
	portRecovery                              *portOccupiedMsg
	confirmed                                 tea.Cmd
	input                                     textinput.Model
	panel                                     viewport.Model
}

const applicationTitle = "DevLauncher"

func Run(ctx context.Context, s *supervisor.Supervisor, path string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	refreshTitle, restoreTitle := holdNativeTitle(applicationTitle)
	defer restoreTitle()
	m := newModel(ctx, s, path)
	m.refreshTitle = refreshTitle
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return err
}

type refreshMsg struct{}
type resultMsg struct {
	text string
	err  error
}

func tick() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return refreshMsg{} })
}
func (m *model) Init() tea.Cmd {
	var background tea.Cmd
	if m.settings.UI.Theme == "auto" {
		background = tea.RequestBackgroundColor
	}
	return tea.Batch(tick(), m.switchMode(m.mode), background)
}

func (m *model) selectedRow() row {
	if len(m.rows) == 0 {
		return row{}
	}
	return m.rows[m.selected]
}

func (m *model) refresh() {
	if m.refreshTitle != nil {
		m.refreshTitle()
	}
	previous := m.selectedRow()
	m.snapshot = m.s.Snapshot()
	m.rows = nil
	for _, p := range m.snapshot.Projects {
		group := row{key: p.ID, name: p.Name, group: true, count: len(p.Services)}
		for _, spec := range p.Services {
			if m.snapshot.Statuses[spec.Key].Active() {
				group.active++
			}
		}
		m.rows = append(m.rows, group)
		if m.closed[p.ID] {
			continue
		}
		for _, spec := range p.Services {
			m.rows = append(m.rows, row{key: spec.Key, name: spec.Name, service: spec, status: m.snapshot.Statuses[spec.Key]})
		}
	}
	m.selected = min(m.selected, max(0, len(m.rows)-1))
	for i, r := range m.rows {
		if r.key == previous.key {
			m.selected = i
			break
		}
	}
	if m.mode == servicesMode {
		m.refreshPanel()
	}
}
