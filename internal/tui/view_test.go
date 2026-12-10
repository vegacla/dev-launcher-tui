package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/vegacla/dev-launcher-tui/internal/logs"
)

func TestServiceFramesAndHelpOverlay(t *testing.T) {
	m := codeFixture(t)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m.setNotice(noticeSuccess, "Saved")
	content := ansi.Strip(m.View().Content)
	rows := strings.Split(content, "\n")
	if len(rows) != m.height || !strings.Contains(rows[0], "DevLauncher") || strings.Contains(rows[0], "0 issues") {
		t.Fatalf("unexpected Services header: %q (%d lines)", rows[0], len(rows))
	}
	if !strings.Contains(rows[1], "╭─ Services") || !strings.Contains(rows[1], "Logs") || !strings.Contains(rows[len(rows)-1], "[Tab]") {
		t.Fatalf("expected titled frames and shortcut keys: %q", content)
	}
	m.noticeUntil = time.Now().Add(-time.Second)
	if strings.Contains(ansi.Strip(m.View().Content), "Saved") {
		t.Fatal("expired notice remained visible")
	}
	m.help = true
	help := ansi.Strip(m.View().Content)
	if !strings.Contains(help, "Keyboard and mouse") || !strings.Contains(help, "╭─ Services") {
		t.Fatal("help did not preserve the view behind it")
	}
}

func TestLogLevelAndSourceReferenceStyling(t *testing.T) {
	m := codeFixture(t)
	line := m.renderLog("demo/app", logs.Entry{Stream: "stderr", Message: "ERROR: at run (two.go:2:3)"})
	if !strings.Contains(line, m.theme.failure.Underline(true).Render("two.go:2:3")) {
		t.Fatalf("expected an underlined reference with the error color: %q", line)
	}
	if !strings.Contains(line, m.theme.stderr.Width(10).Render("stderr")) {
		t.Fatal("stderr lost its tint")
	}
	settings := m.settings
	settings.UI.Theme = "light"
	m.configure(settings)
	if m.theme.dark || m.View().BackgroundColor != m.theme.background {
		t.Fatal("explicit light theme was not applied")
	}
}
