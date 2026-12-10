package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/vegacla/dev-launcher-tui/internal/health"
	"github.com/vegacla/dev-launcher-tui/internal/process"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

type portOccupiedMsg struct {
	conflict *supervisor.PortConflict
	owner    process.PortOwner
	target   string
}

func applyServiceAction(ctx context.Context, s *supervisor.Supervisor, action supervisor.Action, target string) tea.Msg {
	if err := ctx.Err(); err != nil {
		return resultMsg{err: err}
	}
	err := s.Apply(action, target)
	var conflict *supervisor.PortConflict
	if !errors.As(err, &conflict) {
		return resultMsg{text: "Operation complete", err: err}
	}
	lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	owner, lookupErr := process.ListeningOwner(lookup, conflict.Port)
	if lookupErr != nil {
		return resultMsg{err: fmt.Errorf("TCP port %d: %w", conflict.Port, lookupErr)}
	}
	return portOccupiedMsg{conflict: conflict, owner: owner, target: target}
}

func (m *model) portRecoveryKey(key string) tea.Cmd {
	msg := m.portRecovery
	switch key {
	case "y", "Y":
		if m.width < 24 || m.height < 10 {
			return nil
		}
		m.portRecovery = nil
		m.setNotice(noticeInfo, fmt.Sprintf("Freeing TCP port %d…", msg.conflict.Port))
		ctx, s := m.ctx, m.s
		return func() tea.Msg {
			stop, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := msg.owner.Stop(stop); err != nil {
				if health.CheckPorts([]int{msg.conflict.Port}) != nil {
					return resultMsg{err: fmt.Errorf("TCP port %d: %w", msg.conflict.Port, err)}
				}
			}
			return applyServiceAction(ctx, s, supervisor.Start, msg.target)
		}
	case "n", "N", "esc", "q":
		m.portRecovery = nil
		m.busy = false
		m.setNotice(noticeError, msg.conflict.Error())
	}
	return nil
}

func (m *model) portRecoveryView() string {
	msg := m.portRecovery
	lines := []string{
		m.theme.warning.Render(fmt.Sprintf("TCP port %d occupied", msg.conflict.Port)),
		"",
		"Service: " + safe(msg.conflict.Service),
		fmt.Sprintf("Listener PID: %d", msg.owner.PID),
		"Process: " + safe(msg.owner.Name),
		"",
		"Stop the process and retry?",
		m.theme.muted.Render("y Yes   n / Esc Cancel"),
	}
	return padPanel(lines, m.width, m.height)
}
