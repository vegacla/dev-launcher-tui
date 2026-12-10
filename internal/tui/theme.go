package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

type Theme struct {
	dark                                                                   bool
	background, foreground                                                 color.Color
	title, muted, highlight, warning, failure, text                        lipgloss.Style
	directoryStyle, fileStyle, lineStyle, separatorStyle, currentLineStyle lipgloss.Style
	accentBlock, warningBlock, failureBlock, neutralBlock, dialog, stderr  lipgloss.Style
}

func newTheme(dark bool) Theme {
	pick := lipgloss.LightDark(dark)
	accent := pick(lipgloss.Color("#146449"), lipgloss.Color("#83D7A0"))
	faint := pick(lipgloss.Color("#526171"), lipgloss.Color("#8995A4"))
	text := pick(lipgloss.Color("#192831"), lipgloss.Color("#E2E8EF"))
	border := pick(lipgloss.Color("#ABB7C1"), lipgloss.Color("#303740"))
	raised := pick(lipgloss.Color("#DDE8F0"), lipgloss.Color("#23323F"))
	inverse := pick(lipgloss.Color("#FFFFFF"), lipgloss.Color("#102419"))
	amber := pick(lipgloss.Color("#805000"), lipgloss.Color("#E6C17A"))
	red := pick(lipgloss.Color("#A62529"), lipgloss.Color("#F28B82"))
	surface := pick(lipgloss.Color("#F0F5F9"), lipgloss.Color("#151D25"))
	return Theme{
		dark:             dark,
		background:       pick(lipgloss.Color("#F7FAFC"), lipgloss.Color("#11181F")),
		foreground:       text,
		title:            lipgloss.NewStyle().Bold(true).Foreground(accent),
		muted:            lipgloss.NewStyle().Foreground(faint),
		text:             lipgloss.NewStyle().Foreground(text),
		highlight:        lipgloss.NewStyle().Bold(true).Foreground(text).Background(raised),
		warning:          lipgloss.NewStyle().Foreground(amber),
		failure:          lipgloss.NewStyle().Foreground(red),
		directoryStyle:   lipgloss.NewStyle().Foreground(pick(lipgloss.Color("#2E5C83"), lipgloss.Color("#91B6D5"))),
		fileStyle:        lipgloss.NewStyle().Foreground(pick(lipgloss.Color("#266575"), lipgloss.Color("#79BCCE"))),
		lineStyle:        lipgloss.NewStyle().Foreground(pick(lipgloss.Color("#657586"), lipgloss.Color("#697989"))),
		separatorStyle:   lipgloss.NewStyle().Foreground(border),
		currentLineStyle: lipgloss.NewStyle().Background(raised),
		accentBlock:      lipgloss.NewStyle().Bold(true).Foreground(inverse).Background(accent),
		warningBlock:     lipgloss.NewStyle().Bold(true).Foreground(inverse).Background(amber),
		failureBlock:     lipgloss.NewStyle().Bold(true).Foreground(inverse).Background(red),
		neutralBlock:     lipgloss.NewStyle().Foreground(text).Background(raised),
		dialog:           lipgloss.NewStyle().Foreground(text).Background(surface),
		stderr:           lipgloss.NewStyle().Foreground(pick(lipgloss.Color("#854D48"), lipgloss.Color("#D7ABA7"))),
	}
}

func (m *model) applyTheme(preset string) {
	dark := preset == "dark" || (preset != "light" && !m.lightBackground)
	if m.themeReady && m.theme.dark == dark {
		return
	}
	m.theme, m.themeReady = newTheme(dark), true
	m.logKey = ""
	m.codeLogs.signature = ""
}

type noticeKind uint8

const (
	noticeInfo noticeKind = iota
	noticeSuccess
	noticeWarning
	noticeError
)

func (m *model) setNotice(kind noticeKind, text string) {
	m.notice, m.noticeKind = text, kind
	m.noticeUntil = time.Now().Add(5 * time.Second)
}

func (m *model) noticeLabel() string {
	if m.notice == "" || time.Now().After(m.noticeUntil) {
		return ""
	}
	style := m.theme.neutralBlock
	switch m.noticeKind {
	case noticeSuccess:
		style = m.theme.accentBlock
	case noticeWarning:
		style = m.theme.warningBlock
	case noticeError:
		style = m.theme.failureBlock
	}
	return style.Render(" " + safe(m.notice) + " ")
}

type shortcut struct{ key, label string }

func (m *model) shortcuts(keys ...shortcut) string {
	items := make([]string, 0, len(keys))
	for _, key := range keys {
		items = append(items, m.theme.title.Render("["+key.key+"]")+" "+m.theme.muted.Render(key.label))
	}
	return strings.Join(items, "  ")
}

func (m *model) footer(hints string) string {
	if m.confirmation != "" {
		return fit(m.theme.warningBlock.Render(" "+safe(m.confirmation)+" [y/n] "), m.width)
	}
	if notice := m.noticeLabel(); notice != "" {
		return splitLine(hints, notice, m.width)
	}
	return fit(hints, m.width)
}

func splitLine(left, right string, width int) string {
	if width < 1 {
		return ""
	}
	right = fit(right, width)
	rightWidth := lipgloss.Width(right)
	if rightWidth == 0 {
		return fit(left, width)
	}
	left = fit(left, max(0, width-rightWidth-2))
	if rightWidth >= width-2 {
		return right
	}
	return left + strings.Repeat(" ", max(0, width-rightWidth-lipgloss.Width(left))) + right
}

const headerGap = 1

var fullModes = []string{"1 Services", "2 Code", "3 Diagnostics"}
var compactModes = []string{"1", "2", "3"}

func (m *model) headerParts() (string, []string) {
	if m.width < 49 {
		return " DL ", compactModes
	}
	return " DevLauncher ", fullModes
}

func (m *model) modeHeader() string {
	name, modes := m.headerParts()
	parts := []string{m.theme.accentBlock.Render(name)}
	for i, mode := range modes {
		style := m.theme.neutralBlock
		if workMode(i) == m.mode {
			style = m.theme.accentBlock
		}
		parts = append(parts, style.Render(" "+mode+" "))
	}
	left := strings.Join(parts, strings.Repeat(" ", headerGap))
	active, issues := 0, 0
	if m.snapshot.ConfigError != "" {
		issues++
	}
	for _, status := range m.snapshot.Statuses {
		if status.Active() {
			active++
		}
		if status.State == "failed" || status.State == "blocked" || status.Health == "unhealthy" {
			issues++
		}
	}
	counter := m.theme.title.Render(fmt.Sprintf("%d active", active))
	if issues > 0 {
		counter += "  " + m.theme.failure.Render(fmt.Sprintf("%d issues", issues))
	}
	if lipgloss.Width(left)+lipgloss.Width(counter)+2 > m.width {
		return fit(left, m.width)
	}
	return splitLine(left, counter, m.width)
}

func (m *model) headerModeAt(x int) int {
	name, modes := m.headerParts()
	x -= len(name) + headerGap
	for i, mode := range modes {
		width := len(mode) + 2
		if x >= 0 && x < width {
			return i
		}
		x -= width + headerGap
	}
	return -1
}

func (m *model) frame(label, body string, width, height int, focused bool) string {
	border := lipgloss.RoundedBorder()
	if m.settings.UI.ASCII {
		border = lipgloss.Border{Top: "-", Bottom: "-", Left: "|", Right: "|", TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+"}
	}
	outline := m.theme.separatorStyle
	if focused {
		outline = m.theme.title
	}
	label = fit(" "+label+" ", max(0, width-4))
	top := outline.Render(border.TopLeft+border.Top) + label +
		outline.Render(strings.Repeat(border.Top, max(0, width-3-lipgloss.Width(label)))+border.TopRight)
	content := padPanel(strings.Split(body, "\n"), width-2, height-2)
	rows := strings.Split(content, "\n")
	for i, row := range rows {
		rows[i] = outline.Render(border.Left) + row + outline.Render(border.Right)
	}
	bottom := outline.Render(border.BottomLeft + strings.Repeat(border.Bottom, width-2) + border.BottomRight)
	return top + "\n" + strings.Join(rows, "\n") + "\n" + bottom
}
