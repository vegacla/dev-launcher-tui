package supervisor

import (
	"errors"
	"fmt"
	"sync"
)

func (s *Supervisor) targets(target string) (map[string]bool, error) {
	keys := make(map[string]bool)
	if _, ok := s.services[target]; ok {
		keys[target] = true
		return keys, nil
	}
	for _, p := range s.cfg.Projects {
		if target != "" && target != p.ID {
			continue
		}
		for _, svc := range p.Services {
			keys[svc.Key] = true
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("unknown service or project %q", target)
	}
	return keys, nil
}

func (s *Supervisor) dependents(keys map[string]bool, activeOnly bool) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	affected := make(map[string]bool, len(keys))
	for _, key := range s.cfg.Order {
		if keys[key] {
			affected[key] = true
			continue
		}
		for _, dep := range s.services[key].spec.DependsOn {
			if affected[dep] {
				affected[key] = true
				break
			}
		}
	}
	if activeOnly {
		for key := range affected {
			if !keys[key] && !s.services[key].status.Active() {
				delete(affected, key)
			}
		}
	}
	return affected
}

type startResult struct {
	done chan struct{}
	err  error
}

func (s *Supervisor) startSet(keys map[string]bool) error {
	for i := len(s.cfg.Order) - 1; i >= 0; i-- {
		key := s.cfg.Order[i]
		if !keys[key] {
			continue
		}
		for _, dep := range s.services[key].spec.DependsOn {
			keys[dep] = true
		}
	}
	steps := make(map[string]*startResult, len(keys))
	for key := range keys {
		steps[key] = &startResult{done: make(chan struct{})}
	}

	var wg sync.WaitGroup
	for _, key := range s.cfg.Order {
		step := steps[key]
		if step == nil {
			continue
		}
		svc := s.services[key]
		wg.Go(func() {
			defer close(step.done)
			for _, dep := range svc.spec.DependsOn {
				previous := steps[dep]
				<-previous.done
				if previous.err != nil || !s.ready(dep) {
					step.err = fmt.Errorf("dependency %s is unavailable", dep)
					s.block(svc, step.err)
					return
				}
			}
			step.err = s.start(svc)
		})
	}
	wg.Wait()
	var result []error
	for _, key := range s.cfg.Order {
		if step := steps[key]; step != nil && step.err != nil {
			result = append(result, fmt.Errorf("%s: %w", key, step.err))
		}
	}
	return errors.Join(result...)
}

func (s *Supervisor) ready(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.services[key].status.Ready()
}

func (s *Supervisor) block(svc *service, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if svc.status.Active() || svc.unsafe {
		return
	}
	svc.status.State = Blocked
	svc.status.Health = None
	s.diagnostic(svc, err)
}
