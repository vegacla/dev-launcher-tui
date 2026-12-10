package tui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/config"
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
	confirmed                                 tea.Cmd
	input                                     textinput.Model
	panel                                     viewport.Model
}

func Run(ctx context.Context, s *supervisor.Supervisor, path string) error {
	m := &model{
		s: s, path: path, closed: make(map[string]bool), follow: true,
		input: textinput.New(), panel: viewport.New(), width: 80, height: 24,
	}
	m.input.Prompt = "/ "
	m.input.Placeholder = "Filter logs"
	m.input.CharLimit = 160
	m.refresh()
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
func (m *model) Init() tea.Cmd { return tick() }

func (m *model) selectedRow() row {
	if len(m.rows) == 0 {
		return row{}
	}
	return m.rows[m.selected]
}

func (m *model) refresh() {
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
	m.refreshPanel()
}
