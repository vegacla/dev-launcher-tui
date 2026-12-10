package supervisor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/health"
	"github.com/vegacla/dev-launcher-tui/internal/process"
)

type service struct {
	spec     config.Service
	status   Status
	current  *execution
	unsafe   bool
	retry    *time.Timer
	failures int
}

type execution struct {
	id            uint64
	process       *process.Process
	started       time.Time
	stop, done    chan struct{}
	stopRequested bool
	cleanupErr    error
}

type exit struct {
	code int
	err  error
}

// PortConflict identifies a failed start whose preflight could not bind its port.
type PortConflict struct {
	Service string
	*health.PortError
}

func newService(spec config.Service) *service {
	return &service{spec: spec, status: Status{Key: spec.Key, Name: spec.Name, State: Stopped, Health: None}}
}

func (s *Supervisor) diagnostic(svc *service, err error) {
	if err == nil {
		svc.status.Diagnostic = ""
		return
	}
	if svc.status.Diagnostic != err.Error() {
		svc.status.Diagnostic = err.Error()
		s.Logs.Add(svc.spec.Key, "supervisor", err.Error())
	}
}

func (s *Supervisor) start(svc *service) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if svc.retry != nil {
		svc.retry.Stop()
		svc.retry = nil
	}
	if svc.unsafe {
		err := errors.New(svc.status.Diagnostic)
		s.mu.Unlock()
		return err
	}
	if run := svc.current; run != nil {
		s.mu.Unlock()
		return s.awaitReady(svc, run)
	}
	svc.status = Status{Key: svc.spec.Key, Name: svc.spec.Name, State: Starting, Health: Pending}
	for _, dep := range svc.spec.DependsOn {
		if !s.services[dep].status.Ready() {
			err := fmt.Errorf("dependency %s is unavailable", dep)
			svc.status.State = Blocked
			svc.status.Health = None
			s.diagnostic(svc, err)
			s.mu.Unlock()
			return err
		}
	}
	for key, other := range s.services {
		if other == svc || !(other.status.Active() || other.unsafe) {
			continue
		}
		for _, port := range svc.spec.Ports {
			if !slices.Contains(other.spec.Ports, port) {
				continue
			}
			err := fmt.Errorf("TCP port %d reserved by %s", port, key)
			svc.status.State = Blocked
			svc.status.Health = None
			s.diagnostic(svc, err)
			s.mu.Unlock()
			return err
		}
	}
	s.nextRun++
	run := &execution{id: s.nextRun, stop: make(chan struct{}), done: make(chan struct{})}
	svc.status.RunID = run.id
	s.mu.Unlock()

	if err := health.CheckPorts(svc.spec.Ports); err != nil {
		var occupied *health.PortError
		if errors.As(err, &occupied) {
			err = &PortConflict{Service: svc.spec.Key, PortError: occupied}
		}
		return s.startError(svc, Blocked, err)
	}
	p, err := process.Start(svc.spec)
	if err != nil {
		return s.startError(svc, Failed, err)
	}

	run.process = p
	run.started = time.Now()
	s.mu.Lock()
	svc.current = run
	svc.status.PID = p.PID()
	svc.status.StartedAt = run.started
	svc.status.State = Running
	switch svc.spec.Health.Type {
	case "none":
		svc.status.Health = None
	case "process":
		svc.status.Health = Healthy
	}
	s.Logs.Add(svc.spec.Key, "supervisor", fmt.Sprintf("Started PID %d (run %d)", p.PID(), run.id))
	d := s.cfg.Defaults
	s.mu.Unlock()
	go s.monitor(svc, run, d)
	if svc.spec.Health.Type == "none" || svc.spec.Health.Type == "process" {
		return nil
	}
	return s.awaitReady(svc, run)
}

func (s *Supervisor) startError(svc *service, state State, err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	svc.status.State = state
	svc.status.Health = None
	s.diagnostic(svc, err)
	return err
}

func (s *Supervisor) awaitReady(svc *service, run *execution) error {
	check := time.NewTicker(35 * time.Millisecond)
	defer check.Stop()
	timer := time.NewTimer(s.cfg.Defaults.StartupTimeout)
	defer timer.Stop()
	for {
		s.mu.Lock()
		status := svc.status
		s.mu.Unlock()
		if status.RunID != run.id || status.State == Stopping || !status.Active() {
			if status.Diagnostic != "" {
				return errors.New(status.Diagnostic)
			}
			return fmt.Errorf("process exited before becoming ready")
		}
		if status.Ready() {
			return nil
		}
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-check.C:
		case <-run.done:
		case <-timer.C:
			err := fmt.Errorf("startup timeout waiting for %s healthcheck", svc.spec.Health.Type)
			s.mu.Lock()
			if svc.current == run && svc.status.State == Running && !svc.status.Ready() {
				svc.status.Health = Unhealthy
				s.diagnostic(svc, errors.Join(err, nonemptyError(svc.status.Diagnostic)))
			}
			ready := svc.status.Ready()
			s.mu.Unlock()
			if ready {
				return nil
			}
			return err
		}
	}
}

func nonemptyError(message string) error {
	if message == "" {
		return nil
	}
	return errors.New(message)
}

func (s *Supervisor) monitor(svc *service, run *execution, d config.Defaults) {
	defer close(run.done)
	p := run.process
	var pipes sync.WaitGroup
	pipes.Go(func() { s.Logs.Capture(svc.spec.Key, "stdout", p.Stdout, min(d.Logs.MaxLineBytes, d.Logs.MaxBytes)) })
	pipes.Go(func() { s.Logs.Capture(svc.spec.Key, "stderr", p.Stderr, min(d.Logs.MaxLineBytes, d.Logs.MaxBytes)) })
	drained := make(chan struct{})
	go func() { pipes.Wait(); close(drained) }()
	exited := make(chan exit, 1)
	go func() { code, err := p.Wait(); exited <- exit{code, err} }()
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	go s.probe(ctx, svc, run)

	var result exit
	var rootExited, requested bool
	select {
	case result = <-exited:
		rootExited = true
	case <-run.stop:
		requested = true
	}
	cancel()
	s.mu.Lock()
	if svc.current == run {
		svc.status.State = Stopping
		svc.status.Health = None
	}
	s.mu.Unlock()
	treeErr := p.EndTree(d.StopTimeout)
	if !rootExited {
		select {
		case result = <-exited:
		case <-time.After(time.Second):
			treeErr = errors.Join(treeErr, errors.New("root process exit could not be confirmed"))
		}
	}
	select {
	case <-drained:
	case <-time.After(200 * time.Millisecond):
	}
	p.Stdout.Close()
	p.Stderr.Close()
	<-drained
	portErr := health.CheckPorts(svc.spec.Ports)
	run.cleanupErr = errors.Join(treeErr, portErr)

	s.mu.Lock()
	defer s.mu.Unlock()
	if svc.current != run || svc.status.RunID != run.id {
		return
	}
	requested = requested || run.stopRequested
	svc.current = nil
	svc.unsafe = treeErr != nil
	svc.status.PID = 0
	svc.status.StartedAt = time.Time{}
	svc.status.ExitCode = &result.code
	svc.status.State = Exited
	naturalFailure := result.err != nil || result.code != 0
	failure := run.cleanupErr
	switch {
	case requested && failure == nil:
		svc.status.State = Stopped
	case failure != nil:
		svc.status.State = Failed
	case naturalFailure:
		svc.status.State = Failed
		failure = fmt.Errorf("process exited with code %d", result.code)
		failure = errors.Join(failure, result.err)
	}
	s.Logs.Add(svc.spec.Key, "supervisor", fmt.Sprintf("Run %d finished with code %d", run.id, result.code))
	s.diagnostic(svc, failure)
	retry := svc.spec.Restart == "always" || (svc.spec.Restart == "on-failure" && naturalFailure)
	if !requested && retry && run.cleanupErr == nil && s.ctx.Err() == nil {
		s.scheduleRetry(svc, run)
	}
}

func (s *Supervisor) probe(ctx context.Context, svc *service, run *execution) {
	h := svc.spec.Health
	if h.Type != "tcp" && h.Type != "http" {
		return
	}
	for {
		err := health.Check(ctx, h)
		s.mu.Lock()
		if ctx.Err() != nil || svc.current != run || svc.status.RunID != run.id || svc.status.State != Running {
			s.mu.Unlock()
			return
		}
		if err == nil {
			svc.status.Health = Healthy
			s.diagnostic(svc, nil)
		} else if svc.status.Health == Healthy || svc.status.Health == Unhealthy {
			svc.status.Health = Unhealthy
			s.diagnostic(svc, fmt.Errorf("healthcheck: %w", err))
		} else {
			s.diagnostic(svc, fmt.Errorf("waiting for healthcheck: %w", err))
		}
		s.mu.Unlock()
		timer := time.NewTimer(h.Interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Supervisor) scheduleRetry(svc *service, run *execution) {
	if time.Since(run.started) > 30*time.Second {
		svc.failures = 0
	}
	wait := time.Second << min(svc.failures, 5)
	svc.failures = min(svc.failures+1, 5)
	s.Logs.Add(svc.spec.Key, "supervisor", fmt.Sprintf("Retry scheduled in %s", wait))
	var timer *time.Timer
	timer = time.AfterFunc(wait, func() {
		s.op.Lock()
		defer s.op.Unlock()
		s.mu.Lock()
		valid := s.ctx.Err() == nil && s.services[svc.spec.Key] == svc && svc.retry == timer && svc.status.RunID == run.id
		if valid {
			svc.retry = nil
		}
		s.mu.Unlock()
		if valid {
			err := s.startSet(map[string]bool{svc.spec.Key: true})
			if err != nil {
				s.mu.Lock()
				if s.ctx.Err() == nil && s.services[svc.spec.Key] == svc && svc.current == nil && svc.retry == nil && !svc.unsafe {
					s.scheduleRetry(svc, &execution{id: svc.status.RunID, started: time.Now()})
				}
				s.mu.Unlock()
			}
		}
	})
	svc.retry = timer
}
