package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/vegacla/dev-launcher-tui/internal/explorer"
	"github.com/vegacla/dev-launcher-tui/internal/viewer"
)

type workMode uint8

const (
	servicesMode workMode = iota
	codeMode
	diagnosticsMode
)

type codePanel uint8

const (
	treePanel codePanel = iota
	sourcePanel
	logsPanel
)

type codeState struct {
	scope                   explorer.Scope
	logService, label       string
	serviceRoot, showHidden bool
	focus                   codePanel

	root, dirRequest, search uint64
	rootCtx                  context.Context
	cancelRoot, cancelFind   context.CancelFunc
	tree                     map[string]*directory
	rows                     []fileRow
	cursor, treeOffset       int
	selected, reveal         string
	revealKnown              bool
	searchResults            []explorer.Entry
	resultCursor             int
	findQuery                string
	finding                  bool

	cache                 *viewer.Cache
	doc                   *viewer.Document
	docID, findID         uint64
	cancelDoc, cancelText context.CancelFunc
	pendingPath, origin   string
	docErr                error
	line, column          int
	pane                  viewport.Model
	wrap, numbers         bool
	rendered              []string
	renderDark            bool
	firstRows             []int
	renderWidth           int
	needsLayout           bool
	layoutID              uint64
	cancelLayout          context.CancelFunc
	layoutCmd             tea.Cmd
	jumpPending           bool
	query                 string
	pendingQuery          string
	textPending           bool
	caseSensitive         bool
	matches               []viewer.Match
	match                 int
	logsVisible           bool
}

type documentMsg struct {
	id           uint64
	doc          *viewer.Document
	rendered     []string
	line, column int
	origin       string
	reveal       bool
	dark         bool
	err          error
}

type textSearchMsg struct {
	doc, id  uint64
	matches  []viewer.Match
	selected int
	rendered []string
	navigate bool
	query    string
	dark     bool
}

type codeLayoutMsg struct {
	id    uint64
	rows  []string
	first []int
}

func (c *codeState) dropDocument() {
	if c.cancelDoc != nil {
		c.cancelDoc()
		c.cancelDoc = nil
	}
	if c.cancelText != nil {
		c.cancelText()
		c.cancelText = nil
	}
	c.cancelFormatting()
	c.docID++
	c.findID++
	c.textPending = false
	c.jumpPending = false
	c.pendingPath, c.origin, c.query = "", "", ""
	c.doc, c.rendered, c.matches, c.firstRows, c.docErr = nil, nil, nil, nil, nil
	c.line, c.column, c.match = 0, 0, -1
	c.pane.SetContent("")
	c.pane.GotoTop()
	c.pane.SetXOffset(0)
}

func (m *model) openDocument(path string, line, column int, origin string, reveal bool) tea.Cmd {
	c := &m.code
	settings := m.snapshot.Workspace.Viewer
	if !settings.Enabled {
		m.setNotice(noticeWarning, "Source preview is disabled")
		return nil
	}
	if c.rootCtx == nil {
		return nil
	}
	c.dropDocument()
	c.pendingPath = path
	c.focus = sourcePanel
	ctx, cancel := context.WithCancel(c.rootCtx)
	c.cancelDoc = cancel
	id, scope, cache := c.docID, c.scope, c.cache
	dark := m.theme.dark
	slots := m.workspaceIO
	return func() tea.Msg {
		if !acquireWorkspaceIO(ctx, slots) {
			return nil
		}
		defer func() { <-slots }()
		doc, err := cache.Load(ctx, scope, path, settings.MaxFileBytes, settings.Theme == "plain")
		var rendered []string
		if err == nil && !doc.Binary {
			rendered = doc.RenderContext(ctx, nil, -1, !dark)
		}
		return documentMsg{id, doc, rendered, line, column, origin, reveal, dark, err}
	}
}

func (m *model) receiveDocument(msg documentMsg) tea.Cmd {
	c := &m.code
	if msg.id != c.docID {
		return nil
	}
	c.pendingPath = ""
	c.doc, c.origin, c.docErr = msg.doc, msg.origin, msg.err
	if msg.err != nil {
		return nil
	}
	c.rendered, c.renderDark = msg.rendered, msg.dark
	c.needsLayout = true
	c.line, c.column = 1, 0
	m.resizeCode()
	if msg.line > 0 {
		m.jumpTo(msg.line, msg.column)
	}
	if msg.reveal {
		c.cancelSearch()
		c.reveal = msg.doc.Relative
		c.revealKnown = true
		return m.revealDirectory()
	}
	return nil
}

func (m *model) jumpTo(line, column int) {
	c := &m.code
	if c.doc == nil {
		return
	}
	if err := c.doc.ValidateLine(line); err != nil {
		m.setNotice(noticeError, err.Error())
		if c.doc.Truncated && c.doc.LineCount() > 0 {
			c.line, c.column = c.doc.LineCount(), 0
			if c.cancelLayout != nil {
				c.jumpPending = true
			}
			c.pane.GotoBottom()
		}
		return
	}
	c.line, c.column = line, column
	if c.cancelLayout != nil {
		c.jumpPending = true
		return
	}
	if len(c.firstRows) >= line {
		c.pane.SetYOffset(max(0, c.firstRows[line-1]-min(2, c.pane.Height()/3)))
	}
	if column > 0 && !c.wrap {
		runes := []rune(c.doc.Line(line - 1))
		width := ansi.StringWidth(strings.ReplaceAll(string(runes[:min(len(runes), column-1)]), "\t", "    "))
		if width < c.pane.XOffset() || width >= c.pane.XOffset()+max(1, c.pane.Width()-c.gutterWidth()) {
			c.pane.SetXOffset(max(0, width-3))
		}
	}
}

func (m *model) searchText(query string, reset bool, move int) tea.Cmd {
	c := &m.code
	if c.doc == nil || c.doc.Binary {
		return nil
	}
	if !reset && c.textPending {
		return nil
	}
	if c.cancelText != nil {
		c.cancelText()
	}
	ctx, cancel := context.WithCancel(c.rootCtx)
	c.cancelText = cancel
	c.findID++
	id, docID, doc := c.findID, c.docID, c.doc
	sensitive := c.caseSensitive
	dark := m.theme.dark
	hits, current := c.matches, c.match
	c.pendingQuery, c.textPending = query, true
	return func() tea.Msg {
		if reset {
			hits = doc.FindContext(ctx, query, sensitive)
			current = -1
			if len(hits) > 0 {
				current = 0
			}
		} else if len(hits) > 0 {
			current = (current + move + len(hits)) % len(hits)
		}
		if ctx.Err() != nil {
			return nil
		}
		rendered := doc.RenderContext(ctx, hits, current, !dark)
		return textSearchMsg{docID, id, hits, current, rendered, query != "", query, dark}
	}
}

func (m *model) receiveTextSearch(msg textSearchMsg) {
	c := &m.code
	if msg.doc != c.docID || msg.id != c.findID {
		return
	}
	c.matches, c.match, c.rendered = msg.matches, msg.selected, msg.rendered
	c.renderDark = msg.dark
	c.query, c.textPending = msg.query, false
	c.needsLayout = true
	m.resizeCode()
	if msg.navigate && c.match >= 0 {
		line, byteColumn := c.doc.Position(c.matches[c.match].Start)
		column := len([]rune(c.doc.Line(line - 1)[:byteColumn])) + 1
		m.jumpTo(line, column)
	}
}

func (m *model) recolorCode() tea.Cmd {
	c := &m.code
	if c.doc == nil || c.doc.Binary || c.textPending || c.renderDark == m.theme.dark {
		return nil
	}
	if c.cancelText != nil {
		c.cancelText()
	}
	ctx, cancel := context.WithCancel(c.rootCtx)
	c.cancelText = cancel
	c.findID++
	id, docID, doc, dark := c.findID, c.docID, c.doc, m.theme.dark
	matches, selected, query := c.matches, c.match, c.query
	return func() tea.Msg {
		lines := doc.RenderContext(ctx, matches, selected, !dark)
		if ctx.Err() != nil {
			return nil
		}
		return textSearchMsg{docID, id, matches, selected, lines, false, query, dark}
	}
}

func (c *codeState) gutterWidth() int {
	if c.doc == nil || c.doc.Binary {
		return 0
	}
	if !c.numbers {
		return 2
	}
	return len(strconv.Itoa(c.doc.LineCount())) + 3
}

func (c *codeState) logical(y int) int {
	return max(1, sort.Search(len(c.firstRows), func(i int) bool { return c.firstRows[i] > y }))
}

func (m *model) resizeCode() {
	c := &m.code
	d := m.codeLayout()
	c.treeOffset = visibleOffset(c.treeOffset, c.cursor, len(c.rows), max(1, d.mainHeight-1))
	if c.searchResults != nil {
		c.treeOffset = visibleOffset(c.treeOffset, c.resultCursor, len(c.searchResults), max(1, d.mainHeight-1))
	}
	x := c.pane.XOffset()
	c.pane.SetWidth(max(1, d.sourceWidth))
	c.pane.SetHeight(max(1, d.mainHeight-1))
	contentWidth := max(1, d.sourceWidth-c.gutterWidth())
	if c.doc == nil || c.doc.Binary {
		return
	}
	if !c.needsLayout && (!c.wrap || contentWidth == c.renderWidth) {
		c.pane.SetYOffset(c.pane.YOffset())
		c.pane.SetXOffset(x)
		return
	}
	c.needsLayout = false
	c.renderWidth = contentWidth
	c.cancelFormatting()
	id, rendered, wrap, gutter := c.layoutID, c.rendered, c.wrap, c.gutterWidth()
	if len(c.doc.Source) > 32<<10 {
		ctx, cancel := context.WithCancel(c.rootCtx)
		c.cancelLayout = cancel
		c.layoutCmd = func() tea.Msg {
			rows, first := formatCode(ctx, rendered, contentWidth, gutter, wrap)
			if ctx.Err() != nil {
				return nil
			}
			return codeLayoutMsg{id, rows, first}
		}
		return
	}
	rows, first := formatCode(c.rootCtx, rendered, contentWidth, gutter, wrap)
	m.receiveCodeLayout(codeLayoutMsg{id, rows, first})
}

func (c *codeState) cancelFormatting() {
	if c.cancelLayout != nil {
		c.cancelLayout()
		c.cancelLayout = nil
	}
	c.layoutID++
	c.layoutCmd = nil
}

func formatCode(ctx context.Context, rendered []string, contentWidth, gutter int, wrap bool) ([]string, []int) {
	first := make([]int, len(rendered))
	visual := make([]string, 0, len(rendered))
	longest, longestWidth := 0, 0
	for i, line := range rendered {
		if ctx.Err() != nil {
			return nil, nil
		}
		first[i] = len(visual)
		width := ansi.StringWidth(line)
		if wrap && width > contentWidth {
			visual = append(visual, wrapStyled(line, contentWidth)...)
		} else {
			if width > longestWidth {
				longest, longestWidth = i, width
			}
			visual = append(visual, line)
		}
	}
	if !wrap && len(visual) > 0 {
		// Bubbles computes the maximum X offset from the full viewport width.
		visual[longest] += strings.Repeat(" ", gutter)
	}
	return visual, first
}

func (m *model) receiveCodeLayout(msg codeLayoutMsg) {
	c := &m.code
	if msg.id != c.layoutID || c.doc == nil {
		return
	}
	if c.cancelLayout != nil {
		c.cancelLayout()
		c.cancelLayout = nil
	}
	top := c.logical(c.pane.YOffset())
	within := 0
	if len(c.firstRows) >= top {
		within = max(0, c.pane.YOffset()-c.firstRows[top-1])
	}
	x := c.pane.XOffset()
	c.firstRows = msg.first
	c.pane.LeftGutterFunc = func(info viewport.GutterContext) string {
		logical := c.logical(info.Index)
		first := logical <= len(c.firstRows) && c.firstRows[logical-1] == info.Index
		pointer := " "
		if first && logical == c.line {
			pointer = ">"
		}
		if !c.numbers {
			return pointer + " "
		}
		digits := max(1, c.gutterWidth()-3)
		n := ""
		if first {
			n = strconv.Itoa(logical)
		}
		return pointer + m.theme.lineStyle.Render(fmt.Sprintf("%*s", digits, n)) + "  "
	}
	c.pane.StyleLineFunc = func(index int) lipgloss.Style {
		if c.logical(index) == c.line {
			return m.theme.currentLineStyle
		}
		return lipgloss.NewStyle()
	}
	c.pane.SetContentLines(msg.rows)
	if len(c.firstRows) >= top {
		start := c.firstRows[top-1]
		end := len(msg.rows)
		if top < len(c.firstRows) {
			end = c.firstRows[top]
		}
		c.pane.SetYOffset(start + min(within, max(0, end-start-1)))
	}
	if c.wrap {
		x = 0
	}
	c.pane.SetXOffset(x)
	if c.jumpPending {
		c.jumpPending = false
		m.jumpTo(c.line, c.column)
	}
}

func wrapStyled(line string, width int) []string {
	rows := strings.Split(ansi.Wrap(line, width, ""), "\n")
	var active string
	for i, row := range rows {
		before := active
		for at := 0; at < len(row); {
			start := strings.Index(row[at:], "\x1b[")
			if start < 0 {
				break
			}
			start += at
			end := strings.IndexByte(row[start:], 'm')
			if end < 0 {
				break
			}
			at = start + end + 1
			escape := row[start:at]
			if escape == "\x1b[0m" {
				active = ""
			} else {
				active += escape
			}
		}
		rows[i] = before + row
		if active != "" {
			rows[i] += "\x1b[0m"
		}
	}
	return rows
}

func (m *model) codeKey(k string, key tea.KeyPressMsg) tea.Cmd {
	c := &m.code
	switch k {
	case "tab", "shift+tab":
		panels := m.codePanels()
		for i, p := range panels {
			if p == c.focus {
				n := 1
				if k == "shift+tab" {
					n = len(panels) - 1
				}
				c.focus = panels[(i+n)%len(panels)]
				m.resizeCode()
				return nil
			}
		}
		c.focus = panels[0]
		m.resizeCode()
		return nil
	case "b":
		c.logsVisible = !c.logsVisible
		if c.logsVisible {
			c.focus = logsPanel
		} else if c.focus == logsPanel {
			c.focus = sourcePanel
		}
		m.resizeCode()
		return nil
	case "p":
		_, service := m.projectFor(m.selectedRow().key)
		if service.Key == "" {
			m.setNotice(noticeWarning, "Select a service in Services to browse its root")
			return nil
		}
		c.serviceRoot = !c.serviceRoot
		return m.ensureCodeRoot()
	case "f5":
		tree := m.reloadTree()
		if c.doc == nil {
			if c.pendingPath != "" {
				return tea.Batch(tree, m.openDocument(c.pendingPath, 0, 0, "", true))
			}
			return tree
		}
		path, line, column, origin := c.doc.Relative, c.line, c.column, c.origin
		c.cache.Invalidate(c.scope, path)
		return tea.Batch(tree, m.openDocument(path, line, column, origin, true))
	case "esc":
		if c.textPending {
			c.cancelText()
			c.findID++
			c.textPending = false
			return nil
		}
		if c.searchResults != nil {
			c.cancelSearch()
			return nil
		}
		if m.returnMode != nil {
			mode := *m.returnMode
			m.returnMode = nil
			return m.switchMode(mode)
		}
		return m.switchMode(servicesMode)
	}
	if c.focus == treePanel {
		return m.treeKey(k)
	}
	if c.focus == logsPanel {
		return m.codeLogKey(k, key)
	}
	if k == "d" {
		c.dropDocument()
		if m.settings.Explorer.Enabled {
			c.focus = treePanel
		}
		return nil
	}
	if k == "e" && c.doc != nil {
		return m.openEditor(c.doc.Relative, c.line, c.column)
	}
	if c.doc == nil || c.doc.Binary {
		return nil
	}
	switch k {
	case "w":
		c.wrap = !c.wrap
		c.needsLayout = true
		m.resizeCode()
	case "#":
		c.numbers = !c.numbers
		c.needsLayout = true
		m.resizeCode()
	case ":":
		return m.prompt("line", "Go to line: ", strconv.Itoa(c.line))
	case "/":
		return m.prompt("source", "Find in file: ", c.query)
	case "s":
		c.caseSensitive = !c.caseSensitive
		if c.textPending {
			return m.searchText(c.pendingQuery, true, 0)
		}
		return m.searchText(c.query, true, 0)
	case "n":
		return m.searchText(c.query, false, 1)
	case "N":
		return m.searchText(c.query, false, -1)
	case "left", "h":
		c.pane.SetXOffset(c.pane.XOffset() - 4)
	case "right", "l":
		c.pane.SetXOffset(c.pane.XOffset() + 4)
	case "g", "home":
		c.pane.GotoTop()
		c.line, c.column = 1, 0
		c.jumpPending = c.cancelLayout != nil
	case "G", "end":
		c.pane.GotoBottom()
		c.line, c.column = c.doc.LineCount(), 0
		c.jumpPending = c.cancelLayout != nil
	default:
		if delta := movement(k, c.pane.Height()); delta != 0 {
			c.pane.SetYOffset(c.pane.YOffset() + delta)
			c.line, c.column = c.logical(c.pane.YOffset()), 0
		}
	}
	return nil
}

func (m *model) codePanels() []codePanel {
	var panels []codePanel
	if m.snapshot.Workspace.Explorer.Enabled {
		panels = append(panels, treePanel)
	}
	if m.snapshot.Workspace.Viewer.Enabled {
		panels = append(panels, sourcePanel)
	}
	if m.code.logsVisible {
		panels = append(panels, logsPanel)
	}
	if len(panels) == 0 {
		panels = append(panels, sourcePanel)
	}
	return panels
}

func (m *model) openEditor(relative string, line, column int) tea.Cmd {
	editor := m.snapshot.Workspace.Viewer.Editor
	if editor.Cmd == "" {
		m.setNotice(noticeWarning, "Configure viewer.editor.cmd to open an editor")
		return nil
	}
	scope := m.code.scope
	ctx := m.code.rootCtx
	slots := m.workspaceIO
	return func() tea.Msg {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if !acquireWorkspaceIO(ctx, slots) {
			return nil
		}
		defer func() { <-slots }()
		file, err := scope.OpenFile(relative)
		if err != nil {
			return editorResult{err}
		}
		_ = file.Close()
		command, err := editorExecutable(editor.Cmd)
		if err != nil {
			return editorResult{err}
		}
		return editorRequest{relative: relative, root: scope.Dir, cmd: command, args: editor.Args, interactive: editor.Interactive, line: max(1, line), column: max(1, column), generation: ctx}
	}
}

func editorExecutable(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		extension := strings.ToLower(filepath.Ext(path))
		if extension == ".cmd" || extension == ".bat" {
			if strings.EqualFold(filepath.Base(path), "code.cmd") {
				executable := filepath.Join(filepath.Dir(path), "..", "Code.exe")
				if info, err := os.Stat(executable); err == nil && info.Mode().IsRegular() {
					return executable, nil
				}
			}
			return "", fmt.Errorf("configure the native .exe for editor %q", name)
		}
	}
	return path, nil
}

type editorRequest struct {
	relative, root, cmd string
	args                []string
	interactive         bool
	line, column        int
	generation          context.Context
}

func launchEditor(msg editorRequest) tea.Cmd {
	if msg.generation.Err() != nil {
		return nil
	}
	file := filepath.Join(msg.root, msg.relative)
	replace := strings.NewReplacer("{file}", file, "{line}", strconv.Itoa(msg.line), "{column}", strconv.Itoa(msg.column))
	args := make([]string, len(msg.args))
	for i, arg := range msg.args {
		args[i] = replace.Replace(arg)
	}
	if len(args) == 0 {
		args = append(args, file)
	}
	cmd := exec.Command(msg.cmd, args...)
	cmd.Dir = msg.root
	if msg.interactive {
		return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorResult{err} })
	}
	return func() tea.Msg {
		err := cmd.Start()
		if err == nil {
			go func() { _ = cmd.Wait() }()
		}
		return editorResult{err}
	}
}

type editorResult struct{ err error }
