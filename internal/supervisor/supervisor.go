package supervisor

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/logs"
	"github.com/vegacla/dev-launcher-tui/internal/process"
)

type Supervisor struct {
	Remote      Remote
	op          sync.Mutex
	mu          sync.Mutex
	cfg         *config.Config
	services    map[string]*service
	configError string
	nextRun     uint64
	ctx         context.Context
	cancel      context.CancelFunc
	Logs        *logs.Store
}

func (s *Supervisor) Usage(status Status) (process.Metrics, error) {
	if s.Remote != nil {
		return s.Remote.Usage(status)
	}
	if status.PID == 0 || status.State != Running {
		return process.Metrics{}, errors.New("service is not running")
	}
	metrics, err := process.Usage(status.PID)
	s.mu.Lock()
	defer s.mu.Unlock()
	service := s.services[status.Key]
	if service == nil || service.status.RunID != status.RunID || service.status.State != Running {
		return process.Metrics{}, errors.New("service changed while reading resource usage")
	}
	return metrics, err
}

func New(c *config.Config) *Supervisor {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Supervisor{cfg: c, services: make(map[string]*service), ctx: ctx, cancel: cancel, Logs: logs.New(c.Defaults), nextRun: uint64(time.Now().UnixNano())}
	for key, spec := range c.Services {
		s.services[key] = newService(spec)
	}
	return s
}

func (s *Supervisor) Snapshot() Snapshot {
	if s.Remote != nil {
		return s.Remote.Snapshot()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := Snapshot{s.cfg.Projects, make(map[string]Status, len(s.services)), s.configError, s.cfg.Defaults.Logs, s.cfg.Workspace}
	for key, svc := range s.services {
		status := svc.status
		status.Retrying = svc.retry != nil
		state.Statuses[key] = status
	}
	return state
}

func (s *Supervisor) Reload(path string) error {
	if s.Remote != nil {
		return s.Remote.Reload(path)
	}
	s.op.Lock()
	defer s.op.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	c, err := config.Load(path)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		for key, svc := range s.services {
			if (svc.status.Active() || svc.unsafe) && !reflect.DeepEqual(svc.spec, c.Services[key]) {
				err = fmt.Errorf("stop %s before changing or removing it", key)
				break
			}
		}
	}
	if err != nil {
		s.configError = err.Error()
		return err
	}
	next := make(map[string]*service, len(c.Services))
	for key, spec := range c.Services {
		if svc := s.services[key]; svc != nil && reflect.DeepEqual(svc.spec, spec) {
			next[key] = svc
		} else {
			next[key] = newService(spec)
		}
	}
	s.cfg, s.services, s.configError = c, next, ""
	s.Logs.Reconfigure(c)
	return nil
}

type Action string

const (
	Start   Action = "start"
	Stop    Action = "stop"
	Restart Action = "restart"
	Toggle  Action = "toggle"
)

// Apply operates on a full service ID, project ID or the empty target (all services).
func (s *Supervisor) Apply(action Action, target string) error {
	if s.Remote != nil {
		return s.Remote.Apply(action, target)
	}
	s.op.Lock()
	defer s.op.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	keys, err := s.targets(target)
	if err != nil {
		return err
	}
	if action == Toggle {
		action = Start
		s.mu.Lock()
		for key := range keys {
			if s.services[key].status.Active() {
				action = Stop
				break
			}
		}
		s.mu.Unlock()
	}
	switch action {
	case Start:
		return s.startSet(keys)
	case Stop:
		return s.stopSet(s.dependents(keys, false))
	case Restart:
		affected := s.dependents(keys, true)
		if err := s.stopSet(affected); err != nil {
			return err
		}
		return s.startSet(affected)
	default:
		return fmt.Errorf("unknown action %q", action)
	}
}

func (s *Supervisor) Close() error {
	if s.Remote != nil {
		return s.Remote.Close()
	}
	s.cancel()
	s.op.Lock()
	defer s.op.Unlock()
	keys, _ := s.targets("")
	return s.stopSet(keys)
}

func (s *Supervisor) stopSet(keys map[string]bool) error {
	var problems []error
	for i := len(s.cfg.Order) - 1; i >= 0; i-- {
		key := s.cfg.Order[i]
		if !keys[key] {
			continue
		}
		s.mu.Lock()
		svc := s.services[key]
		if svc.retry != nil {
			svc.retry.Stop()
			svc.retry = nil
		}
		run := svc.current
		if run != nil && !run.stopRequested {
			run.stopRequested = true
			svc.status.State = Stopping
			svc.status.Health = None
			close(run.stop)
		}
		// A naturally exiting run may already be cleaning its tree.
		if run == nil && !svc.unsafe {
			svc.status.State = Stopped
			svc.status.Health = None
			svc.status.Diagnostic = ""
		}
		unsafe, diagnostic := svc.unsafe, svc.status.Diagnostic
		s.mu.Unlock()
		if run != nil {
			<-run.done
			if run.cleanupErr != nil {
				problems = append(problems, fmt.Errorf("%s: %w", key, run.cleanupErr))
			}
		} else if unsafe {
			problems = append(problems, fmt.Errorf("%s: %s", key, diagnostic))
		}
	}
	return errors.Join(problems...)
}
