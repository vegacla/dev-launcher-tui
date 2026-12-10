package tui

import (
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/logs"
)

const (
	serviceContentTop = 3
	codeContentTop    = 2
	issueContentTop   = 3
	mouseScrollLines  = 3
	doubleClickWindow = 400 * time.Millisecond
)

type clickHistory struct {
	at       time.Time
	key      string
	sequence uint64
	mode     workMode
}

func (m *model) isDoubleClick(previous clickHistory, key string, sequence uint64) bool {
	now := time.Now()
	if !previous.at.IsZero() && previous.mode == m.mode && previous.key == key &&
		previous.sequence == sequence && now.Sub(previous.at) <= doubleClickWindow {
		return true
	}
	m.lastClick = clickHistory{at: now, key: key, sequence: sequence, mode: m.mode}
	return false
}

func tabAt(x int, labels []string) int {
	for i, label := range labels {
		if x >= 0 && x < len(label) {
			return i
		}
		x -= len(label) + tabGap
	}
	return -1
}

func (m *model) canUseMouse(mouse tea.Mouse) bool {
	return m.mouse && !m.help && m.confirmation == "" && m.portRecovery == nil && !m.searching && m.promptKind == "" &&
		m.width >= 24 && m.height >= 10 && mouse.X >= 0 && mouse.X < m.width && mouse.Y >= 0 && mouse.Y < m.height
}

func (m *model) mouseClick(event tea.MouseClickMsg) tea.Cmd {
	mouse := event.Mouse()
	if !m.canUseMouse(mouse) || mouse.Button != tea.MouseLeft {
		return nil
	}
	previous := m.lastClick
	m.lastClick = clickHistory{}
	x, y := mouse.X, mouse.Y
	if m.choices != nil {
		size := len(m.choices.options) + len(m.choices.candidates)
		limit := max(1, m.height-5)
		index := visibleOffset(0, m.choices.cursor, size, limit) + y - issueContentTop
		if y >= issueContentTop && y < issueContentTop+limit && index < size {
			m.choices.cursor = index
			return m.choiceKey("enter")
		}
		return nil
	}
	if y == 0 {
		if index := m.headerModeAt(x); index >= 0 && workMode(index) != m.mode {
			m.returnMode = nil
			return m.switchMode(workMode(index))
		}
		return nil
	}
	switch m.mode {
	case codeMode:
		if y == 1 {
			labels, panels := m.codePanelTabs()
			if index := tabAt(x, labels); index >= 0 {
				panel := panels[index]
				if panel == logsPanel && m.code.logsVisible && m.code.focus == logsPanel {
					return m.codeKey("b", tea.KeyPressMsg{})
				}
				if panel == logsPanel {
					m.code.logsVisible = true
				}
				m.focusCodePanel(panel)
			}
			return nil
		}
		panel, line, ok := m.codeHit(x, y)
		if !ok {
			return nil
		}
		m.focusCodePanel(panel)
		switch panel {
		case treePanel:
			if line < 0 {
				return nil
			}
			cursor, size := m.code.explorerSelection()
			offset := visibleOffset(m.code.treeOffset, cursor, size, max(1, m.codeLayout().mainHeight-1))
			if offset+line < size {
				m.selectExplorerRow(offset + line)
				return m.treeKey("enter")
			}
		case sourcePanel:
			c := &m.code
			if line >= 0 && c.doc != nil && len(c.firstRows) > 0 {
				visual := c.pane.YOffset() + line
				if visual < c.pane.TotalLineCount() {
					c.line, c.column = c.logical(visual), 0
					c.jumpPending = false
				}
			}
		case logsPanel:
			l := &m.codeLogs
			return m.clickLog(previous, l.key, l.entries, &l.view, &l.cursor, &l.follow, line)
		}
	case diagnosticsMode:
		limit := max(1, m.height-6)
		index := visibleOffset(0, m.issueCursor, len(m.issues), limit) + y - issueContentTop
		if y >= issueContentTop && y < issueContentTop+limit && index < len(m.issues) {
			m.issueCursor = index
			return m.diagnosticsKey("enter")
		}
	case servicesMode:
		d := m.layout()
		if y == d.panelTop() {
			local := x
			if d.wide {
				local -= d.listWidth + 3
			}
			if local >= 2 && local <= len(serviceTabs[m.tab])+6 {
				step := 1
				if local <= 3 {
					step = len(serviceTabs) - 1
				}
				m.selectServiceTab((m.tab + step) % len(serviceTabs))
			}
			return nil
		}
		list, line, ok := m.serviceHit(x, y)
		if !ok {
			return nil
		}
		m.panelFocus = !list
		if list {
			if index := m.listOffset + line; index < len(m.rows) {
				m.selectService(index)
				r := m.selectedRow()
				if r.group && x < 4 {
					m.closed[r.key] = !m.closed[r.key]
					m.refresh()
				} else if m.isDoubleClick(previous, r.key, 0) {
					return m.toggleService(r)
				}
			}
		} else if m.tab == 0 {
			return m.clickLog(previous, m.selectedRow().key, m.logEntries, &m.panel, &m.logCursor, &m.follow, line)
		}
	}
	return nil
}

func (m *model) clickLog(previous clickHistory, key string, entries []logs.Entry, pane *viewport.Model, cursor *int, follow *bool, line int) tea.Cmd {
	index := pane.YOffset() + line
	if line < 0 || index >= len(entries) {
		return nil
	}
	*cursor, *follow = index, false
	entry := entries[index]
	if m.isDoubleClick(previous, key, entry.Sequence) {
		return m.selectLogReference(key, entry)
	}
	return nil
}

func (m *model) mouseWheel(event tea.MouseWheelMsg) {
	mouse := event.Mouse()
	if !m.canUseMouse(mouse) {
		return
	}
	m.lastClick = clickHistory{}
	delta := 0
	if !mouse.Mod.Contains(tea.ModShift) {
		switch mouse.Button {
		case tea.MouseWheelUp:
			delta = -mouseScrollLines
		case tea.MouseWheelDown:
			delta = mouseScrollLines
		}
	}
	x, y := mouse.X, mouse.Y
	if m.choices != nil {
		if y >= issueContentTop && y < m.height-2 {
			size := len(m.choices.options) + len(m.choices.candidates)
			m.choices.cursor = max(0, min(size-1, m.choices.cursor+delta))
		}
		return
	}
	switch m.mode {
	case codeMode:
		panel, _, ok := m.codeHit(x, y)
		if !ok {
			return
		}
		switch panel {
		case treePanel:
			if delta == 0 {
				return
			}
			cursor, size := m.code.explorerSelection()
			height := max(1, m.codeLayout().mainHeight-1)
			offset := visibleOffset(m.code.treeOffset, cursor, size, height)
			m.code.treeOffset = scrollList(offset, height, size, delta)
			m.selectExplorerRow(visibleSelection(cursor, m.code.treeOffset, height, size))
		case sourcePanel:
			c := &m.code
			before := c.pane.YOffset()
			c.pane, _ = c.pane.Update(event)
			if c.pane.YOffset() != before {
				c.line, c.column = c.logical(c.pane.YOffset()), 0
				c.jumpPending = false
			}
		case logsPanel:
			l := &m.codeLogs
			scrollLogs(event, &l.view, &l.cursor, &l.follow, len(l.entries), delta)
		}
	case diagnosticsMode:
		if y >= issueContentTop && y < m.height-3 {
			m.issueCursor = max(0, min(len(m.issues)-1, m.issueCursor+delta))
		}
	case servicesMode:
		list, _, ok := m.serviceHit(x, y)
		if !ok {
			return
		}
		if list {
			if delta == 0 {
				return
			}
			height := m.layout().listHeight
			m.listOffset = scrollList(m.listOffset, height, len(m.rows), delta)
			m.selectService(visibleSelection(m.selected, m.listOffset, height, len(m.rows)))
		} else if m.tab == 0 {
			scrollLogs(event, &m.panel, &m.logCursor, &m.follow, len(m.logEntries), delta)
		} else {
			m.panel, _ = m.panel.Update(event)
		}
	}
}

func scrollLogs(event tea.MouseWheelMsg, pane *viewport.Model, cursor *int, follow *bool, count, delta int) {
	if delta != 0 && count > 0 {
		*follow = false
	}
	*pane, _ = pane.Update(event)
	if delta != 0 && count > 0 {
		*cursor = visibleSelection(*cursor, pane.YOffset(), pane.Height(), count)
	}
}

func scrollList(offset, height, size, delta int) int {
	return max(0, min(max(0, size-height), offset+delta))
}

func visibleSelection(cursor, offset, height, size int) int {
	return min(size-1, max(offset, min(cursor, offset+height-1)))
}

func (m *model) serviceHit(x, y int) (list bool, line int, ok bool) {
	d := m.layout()
	if d.wide {
		if x >= 1 && x <= d.listWidth {
			return true, y - serviceContentTop, y >= serviceContentTop && y < serviceContentTop+d.listHeight
		}
		start := d.listWidth + 4
		top := d.panelTop() + 1
		return false, y - top, x >= start && x < start+d.panelWidth && y >= top && y < top+d.panelHeight
	}
	if x < 1 || x > d.listWidth {
		return false, 0, false
	}
	if y >= serviceContentTop && y < serviceContentTop+d.listHeight {
		return true, y - serviceContentTop, true
	}
	top := d.panelTop() + 1
	return false, y - top, y >= top && y < top+d.panelHeight
}

func (m *model) codeHit(x, y int) (codePanel, int, bool) {
	d := m.codeLayout()
	if y < codeContentTop {
		return 0, 0, false
	}
	if y < codeContentTop+d.mainHeight {
		line := y - codeContentTop - 1
		if d.narrow {
			return m.mainCodePanel(), line, true
		}
		if x < d.treeWidth {
			return treePanel, line, true
		}
		if x > d.treeWidth {
			return sourcePanel, line, true
		}
		return 0, 0, false
	}
	logTop := codeContentTop + d.mainHeight
	if d.mainHeight > 0 {
		logTop++
	}
	return logsPanel, y - logTop - 1, y >= logTop && y < logTop+d.logHeight
}
