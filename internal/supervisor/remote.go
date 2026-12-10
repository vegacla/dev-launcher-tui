package supervisor

import "github.com/vegacla/dev-launcher-tui/internal/process"

// Remote is the boundary between the terminal and a persistent supervisor.
type Remote interface {
	Snapshot() Snapshot
	Apply(Action, string) error
	Reload(string) error
	Usage(Status) (process.Metrics, error)
	Close() error
}
