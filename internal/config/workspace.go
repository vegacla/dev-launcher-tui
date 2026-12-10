package config

import (
	"fmt"
	"regexp"
	"strings"
)

type Workspace struct {
	Explorer    ExplorerSettings    `yaml:"explorer"`
	Viewer      ViewerSettings      `yaml:"viewer"`
	Diagnostics DiagnosticsSettings `yaml:"diagnostics"`
	UI          UISettings          `yaml:"ui"`
}

type ExplorerSettings struct {
	Enabled        bool     `yaml:"enabled"`
	ShowHidden     bool     `yaml:"show_hidden"`
	FollowSymlinks bool     `yaml:"follow_symlinks"`
	Exclude        []string `yaml:"exclude"`
	Sort           struct {
		DirectoriesFirst bool `yaml:"directories_first"`
		Alphabetical     bool `yaml:"alphabetical"`
	} `yaml:"sort"`
	Search struct {
		MaxResults int `yaml:"max_results"`
	} `yaml:"search"`
}

type ViewerSettings struct {
	Enabled      bool   `yaml:"enabled"`
	Theme        string `yaml:"theme"`
	LineNumbers  bool   `yaml:"line_numbers"`
	WordWrap     bool   `yaml:"word_wrap"`
	MaxFileBytes int    `yaml:"max_file_bytes"`
	Cache        struct {
		MaxFiles int `yaml:"max_files"`
		MaxBytes int `yaml:"max_bytes"`
	} `yaml:"cache"`
	Editor EditorSettings `yaml:"editor"`
}

type EditorSettings struct {
	Cmd         string   `yaml:"cmd"`
	Args        []string `yaml:"args"`
	Interactive bool     `yaml:"interactive"`
}

type DiagnosticsSettings struct {
	SourceReferences struct {
		Enabled   bool     `yaml:"enabled"`
		Languages []string `yaml:"languages"`
	} `yaml:"source_references"`
}

type UISettings struct {
	InitialMode string `yaml:"initial_mode"`
	Theme       string `yaml:"theme"`
	ASCII       bool   `yaml:"ascii"`
	Explorer    struct {
		WidthPercent int `yaml:"width_percent"`
	} `yaml:"explorer"`
	Logs struct {
		VisibleInCodeMode bool `yaml:"visible_in_code_mode"`
		HeightPercent     int  `yaml:"height_percent"`
	} `yaml:"logs"`
}

func defaultWorkspace() Workspace {
	var w Workspace
	w.Explorer.Enabled = true
	w.Explorer.Exclude = []string{".git", ".hg", ".svn", "node_modules", ".venv", "venv", "__pycache__", "dist", "build", "target", "vendor", ".next", ".nuxt", ".turbo", ".cache", "coverage"}
	w.Explorer.Sort.DirectoriesFirst = true
	w.Explorer.Sort.Alphabetical = true
	w.Explorer.Search.MaxResults = 200
	w.Viewer.Enabled = true
	w.Viewer.Theme = "devlauncher-dark"
	w.Viewer.LineNumbers = true
	w.Viewer.MaxFileBytes = 262144
	w.Viewer.Cache.MaxFiles = 3
	w.Viewer.Cache.MaxBytes = 2097152
	w.Diagnostics.SourceReferences.Enabled = true
	w.Diagnostics.SourceReferences.Languages = []string{"python", "go", "javascript", "typescript", "php", "generic"}
	w.UI.InitialMode = "services"
	w.UI.Theme = "auto"
	w.UI.Explorer.WidthPercent = 30
	w.UI.Logs.HeightPercent = 25
	return w
}

var editorPlaceholder = regexp.MustCompile("{[^{}]*}")

func (w Workspace) validate() error {
	switch w.UI.InitialMode {
	case "services", "code", "diagnostics":
	default:
		return fmt.Errorf("ui.initial_mode: expected services, code or diagnostics")
	}
	switch w.UI.Theme {
	case "auto", "dark", "light":
	default:
		return fmt.Errorf("ui.theme: expected auto, dark or light")
	}
	if w.UI.InitialMode == "code" && !w.Explorer.Enabled && !w.Viewer.Enabled {
		return fmt.Errorf("ui.initial_mode: code requires an enabled explorer or viewer")
	}
	switch w.Viewer.Theme {
	case "devlauncher-dark", "plain":
	default:
		return fmt.Errorf("viewer.theme: expected devlauncher-dark or plain")
	}
	for _, r := range []struct {
		name            string
		value, min, max int
	}{
		{"explorer.search.max_results", w.Explorer.Search.MaxResults, 1, 5000},
		{"viewer.max_file_bytes", w.Viewer.MaxFileBytes, 1, 2 << 20},
		{"viewer.cache.max_files", w.Viewer.Cache.MaxFiles, 0, 32},
		{"viewer.cache.max_bytes", w.Viewer.Cache.MaxBytes, 0, 64 << 20},
		{"ui.explorer.width_percent", w.UI.Explorer.WidthPercent, 15, 60},
		{"ui.logs.height_percent", w.UI.Logs.HeightPercent, 10, 50},
	} {
		if r.value < r.min || r.value > r.max {
			return fmt.Errorf("%s: expected %d–%d, got %d", r.name, r.min, r.max, r.value)
		}
	}
	for _, name := range w.Explorer.Exclude {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
			return fmt.Errorf("explorer.exclude: expected a directory name, got %q", name)
		}
	}
	for _, name := range w.Diagnostics.SourceReferences.Languages {
		switch name {
		case "python", "go", "javascript", "typescript", "php", "generic":
		default:
			return fmt.Errorf("diagnostics.source_references.languages: unsupported language %q", name)
		}
	}
	editor := w.Viewer.Editor
	if strings.ContainsRune(editor.Cmd, 0) || (strings.TrimSpace(editor.Cmd) == "" && (editor.Cmd != "" || len(editor.Args) > 0 || editor.Interactive)) {
		return fmt.Errorf("viewer.editor.cmd: expected an executable")
	}
	for _, arg := range editor.Args {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("viewer.editor.args: argument contains NUL")
		}
		for _, p := range editorPlaceholder.FindAllString(arg, -1) {
			switch p {
			case "{file}", "{line}", "{column}":
			default:
				return fmt.Errorf("viewer.editor.args: unknown placeholder %q", p)
			}
		}
	}
	return nil
}
