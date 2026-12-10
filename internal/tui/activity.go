package tui

import (
	"fmt"
	"math"

	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/process"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

type usageHistory struct {
	runID   uint64
	samples []process.Metrics
}

type usageMsg struct {
	status  supervisor.Status
	metrics process.Metrics
	err     error
}

func (m *model) sampleUsage(status supervisor.Status) tea.Cmd {
	if status.PID == 0 {
		m.setNotice(noticeWarning, "Select a running service to sample CPU and RAM")
		return nil
	}
	return m.runOperation(func() tea.Msg {
		metrics, err := m.s.Usage(status)
		return usageMsg{status, metrics, err}
	})
}

func (m *model) receiveUsage(msg usageMsg) {
	m.busy = false
	if msg.err != nil {
		m.setNotice(noticeError, msg.err.Error())
		return
	}
	history := m.usage[msg.status.Key]
	if history.runID != msg.status.RunID {
		history = usageHistory{runID: msg.status.RunID}
	}
	if len(history.samples) == 8 {
		history.samples = history.samples[1:]
	}
	history.samples = append(history.samples, msg.metrics)
	m.usage[msg.status.Key] = history
	m.setNotice(noticeSuccess, fmt.Sprintf("CPU %.1f%% · RAM %.1f MiB", msg.metrics.CPUPercent, float64(msg.metrics.ResidentBytes)/(1<<20)))
	if m.mode == servicesMode {
		m.refreshPanel()
	}
}

func (m *model) cpuSparkline(status supervisor.Status, limit int) string {
	history := m.usage[status.Key]
	if status.RunID != history.runID || !status.Active() {
		return ""
	}
	values := make([]float64, 0, limit)
	for _, sample := range history.samples[max(0, len(history.samples)-limit):] {
		values = append(values, sample.CPUPercent/100)
	}
	return m.sparkline(values)
}

func (m *model) memorySparkline(history usageHistory) string {
	var peak uint64
	for _, sample := range history.samples {
		peak = max(peak, sample.ResidentBytes)
	}
	if peak == 0 {
		return ""
	}
	values := make([]float64, 0, len(history.samples))
	for _, sample := range history.samples {
		values = append(values, float64(sample.ResidentBytes)/float64(peak))
	}
	return m.sparkline(values)
}

func (m *model) sparkline(values []float64) string {
	scale := []rune(m.symbol("▁▂▃▄▅▆▇█", "._:-=+*#"))
	lines := make([]rune, 0, len(values))
	for _, value := range values {
		level := 0
		if !math.IsNaN(value) {
			level = int(math.Round(max(0, min(1, value)) * float64(len(scale)-1)))
		}
		lines = append(lines, scale[level])
	}
	return m.theme.title.Render(string(lines))
}

func (m *model) hasVisibleStartup() bool {
	if m.mode != servicesMode {
		return false
	}
	d := m.layout()
	from := min(m.listOffset, len(m.rows))
	for _, row := range m.rows[from:min(len(m.rows), from+d.listHeight)] {
		if !row.group && (row.status.State == supervisor.Starting || row.status.Health == supervisor.Pending) {
			return true
		}
	}
	return false
}
