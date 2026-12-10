package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/explorer"
)

type fileRow struct {
	explorer.Entry
	depth int
}

type directory struct {
	children []explorer.Entry
	err      error
	request  uint64
	open     bool
	cancel   context.CancelFunc
}

type directoryMsg struct {
	root, request uint64
	path          string
	children      []explorer.Entry
	err           error
}

type searchBatch struct {
	search        uint64
	entries       []explorer.Entry
	done, limited bool
	err           error
	channel       <-chan searchBatch
}

func (m *model) projectFor(service string) (config.Project, config.Service) {
	return projectFor(m.snapshot.Projects, service)
}

func projectFor(projects []config.Project, service string) (config.Project, config.Service) {
	id, _, _ := strings.Cut(service, "/")
	for _, project := range projects {
		if project.ID != id {
			continue
		}
		for _, spec := range project.Services {
			if spec.Key == service {
				return project, spec
			}
		}
		return project, config.Service{}
	}
	return config.Project{}, config.Service{}
}

func (m *model) ensureCodeRoot() tea.Cmd {
	project, spec := m.projectFor(m.selectedRow().key)
	if project.ID == "" {
		return nil
	}
	dir, label := project.Dir, project.Name+" / project"
	if m.code.serviceRoot && spec.Key != "" {
		dir, label = spec.Dir, spec.Name+" / service"
	}
	m.code.logService = spec.Key
	if m.code.logService == "" && len(project.Services) > 0 {
		m.code.logService = project.Services[0].Key
	}
	return m.setCodeRoot(dir, label, false)
}

func (m *model) setCodeRoot(dir, label string, force bool) tea.Cmd {
	c := &m.code
	settings := m.snapshot.Workspace
	scope := explorer.Scope{Dir: dir, FollowSymlinks: settings.Explorer.FollowSymlinks}
	if !force && c.scope == scope && c.label == label {
		return nil
	}
	if c.cancelRoot != nil {
		c.cancelRoot()
	}
	c.cancelSearch()
	c.root++
	c.scope, c.label = scope, label
	c.rootCtx, c.cancelRoot = context.WithCancel(m.ctx)
	c.tree = make(map[string]*directory)
	c.selected, c.cursor, c.treeOffset = ".", 0, 0
	c.reveal = ""
	c.revealKnown = false
	c.dropDocument()
	c.rebuildTree()
	return m.loadDirectory(".")
}

func (m *model) explorerOptions() explorer.Options {
	configured := m.snapshot.Workspace.Explorer
	return explorer.Options{
		ShowHidden: m.code.showHidden, Exclude: configured.Exclude,
		DirectoriesFirst: configured.Sort.DirectoriesFirst, Alphabetical: configured.Sort.Alphabetical,
	}
}

func (m *model) loadDirectory(path string) tea.Cmd {
	c := &m.code
	if !m.snapshot.Workspace.Explorer.Enabled || c.rootCtx == nil {
		return nil
	}
	c.dirRequest++
	request, root := c.dirRequest, c.root
	ctx, cancel := context.WithCancel(c.rootCtx)
	c.tree[path] = &directory{request: request, open: true, cancel: cancel}
	c.rebuildTree()
	scope, opts := c.scope, m.explorerOptions()
	slots := m.workspaceIO
	return func() tea.Msg {
		if !acquireWorkspaceIO(ctx, slots) {
			return nil
		}
		defer func() { <-slots }()
		children, err := scope.List(ctx, path, opts)
		return directoryMsg{root, request, path, children, err}
	}
}

func (m *model) receiveDirectory(msg directoryMsg) tea.Cmd {
	c := &m.code
	d := c.tree[msg.path]
	if msg.root != c.root || d == nil || d.request != msg.request || !d.open {
		return nil
	}
	d.children, d.err, d.request = msg.children, msg.err, 0
	d.cancel()
	d.cancel = nil
	if msg.err != nil {
		m.setNotice(noticeError, msg.err.Error())
	}
	c.rebuildTree()
	if c.reveal != "" {
		return m.revealDirectory()
	}
	return nil
}

func (c *codeState) rebuildTree() {
	clear(c.rows)
	c.rows = c.rows[:0]
	if c.scope.Dir == "" {
		return
	}
	var visit func(explorer.Entry, int)
	visit = func(e explorer.Entry, depth int) {
		c.rows = append(c.rows, fileRow{e, depth})
		d := c.tree[e.Relative]
		if d == nil || !d.open {
			return
		}
		for _, child := range d.children {
			visit(child, depth+1)
		}
	}
	visit(explorer.Entry{Name: filepath.Base(c.scope.Dir), Relative: ".", Directory: true}, 0)
	if cap(c.rows) > max(1024, 4*len(c.rows)) {
		c.rows = append([]fileRow(nil), c.rows...)
	}
	c.cursor = 0
	for i, r := range c.rows {
		if r.Relative == c.selected {
			c.cursor = i
			break
		}
	}
}

func (c *codeState) fileSelection() (explorer.Entry, bool) {
	if c.searchResults != nil {
		if len(c.searchResults) == 0 {
			return explorer.Entry{}, false
		}
		return c.searchResults[c.resultCursor], true
	}
	if len(c.rows) == 0 {
		return explorer.Entry{}, false
	}
	return c.rows[c.cursor].Entry, true
}

func (m *model) revealDirectory() tea.Cmd {
	c := &m.code
	if !m.snapshot.Workspace.Explorer.Enabled || c.reveal == "" {
		return nil
	}
	parts := strings.Split(c.reveal, string(filepath.Separator))
	dir := "."
	for i, name := range parts {
		d := c.tree[dir]
		if d == nil || !d.open {
			return m.loadDirectory(dir)
		}
		if d.request != 0 {
			return nil
		}
		if d.err != nil {
			c.reveal = ""
			return nil
		}
		relative := filepath.Join(dir, name)
		found := false
		for _, child := range d.children {
			if child.Relative == relative {
				found = true
				break
			}
		}
		if !found && runtime.GOOS == "windows" {
			for _, child := range d.children {
				if strings.EqualFold(child.Relative, relative) {
					relative, found = child.Relative, true
					break
				}
			}
		}
		if !found {
			if !c.revealKnown {
				c.selected, c.reveal = dir, ""
				c.rebuildTree()
				return nil
			}
			// An explicit jump can reveal a hidden or excluded ancestor.
			d.children = append(d.children, explorer.Entry{Name: name, Relative: relative, Directory: i < len(parts)-1})
		}
		dir = relative
	}
	c.selected, c.reveal = dir, ""
	c.revealKnown = false
	c.rebuildTree()
	return nil
}

func (m *model) collapseDirectory(path string) {
	c := &m.code
	// A collapsed subtree can be loaded again on demand.
	for dir := range c.tree {
		rel, err := filepath.Rel(path, dir)
		if err == nil && filepath.IsLocal(rel) {
			if cancel := c.tree[dir].cancel; cancel != nil {
				cancel()
			}
			delete(c.tree, dir)
		}
	}
	c.reveal = ""
	c.revealKnown = false
	c.selected = path
	c.rebuildTree()
}

func (m *model) startFileSearch(query string) tea.Cmd {
	m.setNotice(noticeInfo, "")
	c := &m.code
	c.cancelSearch()
	ctx, cancel := context.WithCancel(c.rootCtx)
	c.cancelFind = cancel
	c.searchResults = make([]explorer.Entry, 0)
	c.resultCursor, c.treeOffset = 0, 0
	c.findQuery, c.finding = query, true
	id := c.search
	scope, opts, limit := c.scope, m.explorerOptions(), m.snapshot.Workspace.Explorer.Search.MaxResults
	slots := m.workspaceIO
	channel := make(chan searchBatch, 1)
	go func() {
		defer close(channel)
		if !acquireWorkspaceIO(ctx, slots) {
			return
		}
		defer func() { <-slots }()
		send := func(msg searchBatch) {
			select {
			case <-ctx.Done():
			case channel <- msg:
			}
		}
		limited, err := scope.Search(ctx, opts, query, limit, func(batch []explorer.Entry) {
			send(searchBatch{search: id, entries: batch})
		})
		send(searchBatch{search: id, done: true, limited: limited, err: err})
	}()
	return waitForSearch(channel)
}

func waitForSearch(channel <-chan searchBatch) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-channel
		if !ok {
			return nil
		}
		msg.channel = channel
		return msg
	}
}

func (c *codeState) cancelSearch() {
	if c.cancelFind != nil {
		c.cancelFind()
		c.cancelFind = nil
	}
	c.search++
	c.searchResults = nil
	c.finding = false
}

func (m *model) receiveSearch(msg searchBatch) tea.Cmd {
	c := &m.code
	if c.search != msg.search {
		return nil
	}
	c.searchResults = append(c.searchResults, msg.entries...)
	if msg.done {
		c.finding = false
		m.setNotice(noticeSuccess, fmt.Sprintf("%d files found", len(c.searchResults)))
		if msg.limited {
			m.setNotice(noticeWarning, m.notice+" (limit reached)")
		}
		if msg.err != nil {
			m.setNotice(noticeWarning, m.notice+" · "+msg.err.Error())
		}
		return nil
	}
	return waitForSearch(msg.channel)
}

func (m *model) treeKey(k string) tea.Cmd {
	c := &m.code
	current, ok := c.fileSelection()
	if !ok && k != "/" && k != "." {
		return nil
	}
	if delta := movement(k, m.codeLayout().mainHeight-1); delta != 0 {
		cursor, size := c.explorerSelection()
		m.selectExplorerRow(max(0, min(size-1, cursor+delta)))
		return nil
	}
	switch k {
	case "/":
		if c.rootCtx != nil {
			return m.prompt("files", "Find files: ", c.findQuery)
		}
	case ".":
		c.showHidden = !c.showHidden
		search, query := c.searchResults != nil, c.findQuery
		cmd := m.reloadTree()
		if search {
			return tea.Batch(cmd, m.startFileSearch(query))
		}
		return cmd
	case "y":
		return m.copyPath(current.Relative)
	case "Y":
		return m.copyPath(filepath.Join(c.scope.Dir, current.Relative))
	case "e":
		if !current.Directory {
			return m.openEditor(current.Relative, 1, 1)
		}
	case "enter", "space", " ", "right", "l", "left", "h":
		if c.searchResults != nil {
			if k == "enter" && !current.Directory {
				return m.openDocument(current.Relative, 0, 0, "", true)
			}
			return nil
		}
		if current.Directory {
			d := c.tree[current.Relative]
			if d != nil && d.open {
				if k == "enter" || k == "space" || k == " " || k == "left" || k == "h" {
					m.collapseDirectory(current.Relative)
				}
			} else if k != "left" && k != "h" {
				return m.loadDirectory(current.Relative)
			}
		} else if k == "enter" {
			return m.openDocument(current.Relative, 0, 0, "", false)
		} else if k == "left" || k == "h" {
			parent := filepath.Dir(current.Relative)
			c.selected = parent
			c.rebuildTree()
		}
	}
	return nil
}

func (m *model) reloadTree() tea.Cmd {
	c := &m.code
	c.cancelSearch()
	c.root++
	selection := c.selected
	for _, d := range c.tree {
		if d.cancel != nil {
			d.cancel()
		}
	}
	c.tree = make(map[string]*directory)
	c.reveal = ""
	c.revealKnown = false
	if selection != "." {
		c.reveal = selection
	}
	return m.loadDirectory(".")
}

func (m *model) explorerView(width, height int) string {
	c := &m.code
	name := "EXPLORER  " + safe(c.label)
	if c.searchResults != nil {
		name = "FILES  " + safe(c.findQuery)
	}
	lines := []string{fit(m.theme.title.Render(name), width)}
	if !m.snapshot.Workspace.Explorer.Enabled {
		lines = append(lines, m.theme.muted.Render("Explorer disabled"))
		return padPanel(lines, width, height)
	}
	cursor, size := c.explorerSelection()
	offset := visibleOffset(c.treeOffset, cursor, size, max(1, height-1))
	for i := offset; i < min(size, offset+height-1); i++ {
		var label string
		if c.searchResults != nil {
			label = safe(c.searchResults[i].Relative)
		} else {
			r := c.rows[i]
			icon := "-"
			style := m.theme.fileStyle
			d := c.tree[r.Relative]
			suffix := ""
			if r.Directory {
				icon, style = "+", m.theme.directoryStyle
				if d != nil && d.open {
					icon = "v"
					if d.request != 0 {
						suffix = " ..."
					}
					if d.err != nil {
						suffix = "  ! " + safe(d.err.Error())
					}
				}
			}
			if r.Link {
				suffix += " @"
			}
			label = strings.Repeat(" ", min(2*r.depth, max(0, width-5))) + style.Render(icon+" "+safe(r.Name)) + suffix
		}
		if i == cursor {
			label = m.theme.highlight.Width(width).MaxWidth(width).Render("> " + label)
		} else {
			label = "  " + label
		}
		lines = append(lines, label)
	}
	if len(lines) == 1 && c.finding {
		lines = append(lines, m.theme.muted.Render("Searching..."))
	}
	if len(lines) == 1 && c.searchResults != nil && !c.finding {
		lines = append(lines, m.theme.muted.Render("No matches"))
	}
	return padPanel(lines, width, height)
}

func (c *codeState) explorerSelection() (cursor, size int) {
	if c.searchResults != nil {
		return c.resultCursor, len(c.searchResults)
	}
	return c.cursor, len(c.rows)
}

func (m *model) selectExplorerRow(index int) {
	c := &m.code
	_, size := c.explorerSelection()
	if index < 0 || index >= size {
		return
	}
	if c.searchResults != nil {
		c.resultCursor = index
	} else {
		c.cursor = index
		c.selected = c.rows[index].Relative
	}
	m.resizeCode()
}

func visibleOffset(current, selected, size, height int) int {
	return max(0, min(max(0, size-height), max(selected-height+1, min(current, selected))))
}

func padPanel(lines []string, width, height int) string {
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	style := lipgloss.NewStyle().Width(width).MaxWidth(width).Inline(true)
	for i, line := range lines {
		lines[i] = style.Render(line)
	}
	return strings.Join(lines, "\n")
}

func movement(k string, page int) int {
	switch k {
	case "down", "j":
		return 1
	case "up", "k":
		return -1
	case "pgdown":
		return max(1, page)
	case "pgup":
		return -max(1, page)
	}
	return 0
}

func (m *model) copyPath(path string) tea.Cmd {
	m.setNotice(noticeSuccess, "Path sent to terminal clipboard")
	return tea.SetClipboard(path)
}
