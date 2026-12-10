package diagnostics

import (
	"cmp"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

type SourceReference struct {
	Path           string
	Line, Column   int
	ServiceID, Raw string
	Start, End     int
}

type Detector struct{ allowed map[string]bool }

func NewDetector(languages []string) Detector {
	d := Detector{allowed: make(map[string]bool, len(languages))}
	for _, language := range languages {
		d.allowed[language] = true
	}
	return d
}

const extension = `\.[\pL\pN_+-]{1,16}`
const suffix = `:([0-9]+)(?::([0-9]+))?`

var (
	python             = regexp.MustCompile(`\bFile\s+"([^"\r\n]+)",\s+line\s+([0-9]+)`)
	php                = regexp.MustCompile(`(?i)\bin\s+([^<>"|\r\n]+?\.php)\s+on line\s+([0-9]+)`)
	phpStack           = regexp.MustCompile(`(?i)(?:^#\d+\s+)([^<>"|\r\n]+?\.php)\(([0-9]+)\)`)
	delimited          = regexp.MustCompile(`[("'[]([^"'\r\n()[\]]+?` + extension + `)` + suffix + `[)"'\]]`)
	absolute           = regexp.MustCompile(`(?:^|[\s(="'\[])((?:[A-Za-z]:[\\/]|\\\\|/)[^<>"|?*():,\r\n]*?` + extension + `)` + suffix)
	relative           = regexp.MustCompile(`(?:^|[\s(="'\[,])([\pL\pN_.$~@+-]+(?:[\\/][\pL\pN_.$~@ +\\/-]+?)?` + extension + `)` + suffix)
	relativeWithSpaces = regexp.MustCompile(`^[ \t]*([\pL\pN_.$~@+-][\pL\pN_.$~@ +\\/.-]*` + extension + `)` + suffix)
	fileURL            = regexp.MustCompile(`(?i)\b(file://(?:[^\s<>":')\]]*/)?(?:[A-Z]:/)?[^\s<>":')\]]+?)` + suffix)
	otherURLs          = regexp.MustCompile(`(?i)\b[A-Z][A-Z0-9+.-]*://[^\s<>"')\]]+|\bnode:[^\s<>"')\]]+`)
)

type located struct {
	ref        SourceReference
	start, end int
}

func (d Detector) Parse(service, raw string) []SourceReference {
	if len(d.allowed) == 0 {
		return nil
	}
	var found []located
	excluded := otherURLs.FindAllStringIndex(raw, -1)
	add := func(pattern *regexp.Regexp, kind string, isFileURL bool) {
		if kind != "" && !d.allowed[kind] {
			return
		}
		for _, indices := range pattern.FindAllStringSubmatchIndex(raw, -1) {
			start, end := indices[2], indices[1]
			path := strings.TrimSpace(raw[indices[2]:indices[3]])
			if isFileURL {
				path = localFileURL(path)
			}
			if !validPath(path) {
				continue
			}
			if kind == "" && !d.allowed["generic"] && !d.allowed[language(path)] {
				continue
			}
			if slices.ContainsFunc(excluded, func(r []int) bool {
				if isFileURL {
					return r[0] < start && start < r[1]
				}
				return start < r[1] && end > r[0]
			}) {
				continue
			}
			if slices.ContainsFunc(found, func(r located) bool { return start < r.end && end > r.start }) {
				continue
			}
			line, err := strconv.Atoi(raw[indices[4]:indices[5]])
			if err != nil || line < 1 {
				continue
			}
			column := 0
			if len(indices) > 6 && indices[6] >= 0 {
				column, err = strconv.Atoi(raw[indices[6]:indices[7]])
				if err != nil {
					column = 0
				}
			}
			refEnd := indices[5]
			if len(indices) > 6 && indices[6] >= 0 {
				refEnd = indices[7]
			}
			found = append(found, located{SourceReference{Path: path, Line: line, Column: column, ServiceID: service, Raw: raw, Start: start, End: refEnd}, start, end})
		}
	}
	add(fileURL, "", true)
	add(python, "python", false)
	add(php, "php", false)
	add(phpStack, "php", false)
	add(delimited, "", false)
	add(absolute, "", false)
	add(relativeWithSpaces, "", false)
	add(relative, "", false)
	slices.SortFunc(found, func(a, b located) int { return cmp.Compare(a.start, b.start) })
	var result []SourceReference
	for _, item := range found {
		result = append(result, item.ref)
	}
	return result
}

func localFileURL(text string) string {
	u, err := url.Parse(text)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.User != nil || !strings.HasPrefix(u.Path, "/") {
		return ""
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		if runtime.GOOS != "windows" || u.Port() != "" {
			return ""
		}
		return "//" + u.Host + u.Path
	}
	if len(u.Path) > 3 && u.Path[2] == ':' && u.Path[3] == '/' {
		return u.Path[1:]
	}
	return u.Path
}

func validPath(path string) bool {
	if path == "" || strings.HasPrefix(path, "<") || strings.Contains(path, "://") {
		return false
	}
	colon := strings.IndexByte(path, ':')
	return colon < 0 || (colon == 1 && len(path) > 2 && strings.ContainsRune("/\\", rune(path[2])))
}

func language(path string) string {
	i := strings.LastIndexByte(path, '.')
	if i < 0 {
		return ""
	}
	switch strings.ToLower(path[i:]) {
	case ".go":
		return "go"
	case ".js", ".cjs", ".mjs", ".jsx":
		return "javascript"
	case ".ts", ".cts", ".mts", ".tsx":
		return "typescript"
	case ".php":
		return "php"
	case ".py", ".pyw":
		return "python"
	default:
		return ""
	}
}
