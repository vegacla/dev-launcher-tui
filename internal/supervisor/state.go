package supervisor

import (
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Running  State = "running"
	Stopping State = "stopping"
	Exited   State = "exited"
	Failed   State = "failed"
	Blocked  State = "blocked"
)

type Health string

const (
	None      Health = "none"
	Pending   Health = "pending"
	Healthy   Health = "healthy"
	Unhealthy Health = "unhealthy"
)

type Status struct {
	Key        string    `json:"key"`
	Name       string    `json:"name"`
	State      State     `json:"state"`
	Health     Health    `json:"health"`
	PID        int       `json:"pid,omitempty"`
	RunID      uint64    `json:"run_id,omitempty"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	ExitCode   *int      `json:"exit_code,omitempty"`
	Diagnostic string    `json:"diagnostic,omitempty"`
	Retrying   bool      `json:"retrying,omitempty"`
}

func (s Status) Active() bool {
	return s.State == Starting || s.State == Running || s.State == Stopping
}
func (s Status) Ready() bool { return s.State == Running && (s.Health == None || s.Health == Healthy) }

type Snapshot struct {
	Projects    []config.Project  `json:"-"`
	Statuses    map[string]Status `json:"services"`
	ConfigError string            `json:"config_error,omitempty"`
	LogLimits   config.LogLimits  `json:"-"`
	Workspace   config.Workspace  `json:"-"`
}
