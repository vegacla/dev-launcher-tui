package session

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/journal"
	"github.com/vegacla/dev-launcher-tui/internal/logs"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

type Control struct {
	s         *supervisor.Supervisor
	paths     Paths
	journal   *journal.Writer
	mutations sync.Mutex
	done      chan struct{}
	stopOnce  sync.Once
}

func replyError(reply *Reply, err error) {
	if err == nil {
		return
	}
	reply.Error = err.Error()
	var conflict *supervisor.PortConflict
	if errors.As(err, &conflict) {
		reply.ConflictPort = conflict.Port
		reply.ConflictService = conflict.Service
	}
}

func (c *Control) Ping(_ Request, _ *Reply) error { return nil }
func (c *Control) Snapshot(_ Request, r *Reply) error {
	r.Snapshot = c.s.Snapshot()
	if err := c.journal.Error(); err != nil {
		r.Snapshot.ConfigError = "Persistent log: " + err.Error()
	}
	return nil
}
func (c *Control) Apply(request Request, reply *Reply) error {
	c.mutations.Lock()
	defer c.mutations.Unlock()
	c.journal.WriteEvent("action", request)
	err := c.s.Apply(request.Action, request.Target)
	saveErr := c.saveDesired()
	replyError(reply, errors.Join(err, saveErr))
	return nil
}
func (c *Control) Reload(_ Request, reply *Reply) error {
	c.mutations.Lock()
	defer c.mutations.Unlock()
	replyError(reply, c.s.Reload(c.paths.Config))
	c.journal.WriteEvent("reload", reply.Error)
	return nil
}
func (c *Control) Usage(request Request, reply *Reply) error {
	var err error
	reply.Metrics, err = c.s.Usage(request.Status)
	replyError(reply, err)
	return nil
}
func (c *Control) Logs(request Request, reply *Reply) error {
	reply.Entries = c.s.Logs.Entries(request.Target, request.After, request.Tail)
	return nil
}
func (c *Control) Clear(request Request, _ *Reply) error {
	c.s.Logs.Clear(request.Target)
	return nil
}
func (c *Control) Shutdown(_ Request, reply *Reply) error {
	c.mutations.Lock()
	defer c.mutations.Unlock()
	c.journal.WriteEvent("shutdown", "requested")
	// Persist the user's stop before terminating processes, so recovery cannot resurrect them.
	if err := writeJSON(filepath.Join(c.paths.Dir, "desired.json"), []string{}); err != nil {
		replyError(reply, err)
		return nil
	}
	if err := os.WriteFile(filepath.Join(c.paths.Dir, "stopped"), []byte(time.Now().Format(time.RFC3339)), 0600); err != nil {
		replyError(reply, err)
		return nil
	}
	replyError(reply, c.s.Close())
	c.stopOnce.Do(func() { close(c.done) })
	return nil
}
func (c *Control) saveDesired() error {
	var keys []string
	for key, status := range c.s.Snapshot().Statuses {
		if status.Active() || status.Retrying {
			keys = append(keys, key)
		}
	}
	return writeJSON(filepath.Join(c.paths.Dir, "desired.json"), keys)
}

func Serve(ctx context.Context, p Paths) error {
	unlock, err := lock(filepath.Join(p.Dir, "supervisor.lock"))
	if err != nil {
		return fmt.Errorf("supervisor already running or locked: %w", err)
	}
	defer unlock()
	_ = os.Remove(filepath.Join(p.Dir, "stopped"))
	cfg, err := config.Load(p.Config)
	if err != nil {
		return err
	}
	j, err := journal.Open(filepath.Join(p.Dir, "services.jsonl"))
	if err != nil {
		return err
	}
	defer j.Close()
	s := supervisor.New(cfg)
	s.Logs.OnEntry = func(event logs.Event) { j.WriteEvent("service", event) }
	defer s.Close()
	control := &Control{s: s, paths: p, journal: j, done: make(chan struct{})}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	server := rpc.NewServer()
	if err := server.RegisterName("Control", control); err != nil {
		return err
	}
	if err := writeJSON(p.Endpoint, Endpoint{listener.Addr().String(), hex.EncodeToString(token)}); err != nil {
		return err
	}
	defer os.Remove(p.Endpoint)
	j.WriteEvent("host-start", os.Getpid())

	var clients sync.WaitGroup
	slots := make(chan struct{}, 16)
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				conn.Close()
				continue
			}
			clients.Add(1)
			go func() {
				defer clients.Done()
				defer func() { <-slots }()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
				var provided [32]byte
				if _, err := io.ReadFull(conn, provided[:]); err != nil || subtle.ConstantTimeCompare(provided[:], token) != 1 {
					return
				}
				_ = conn.SetDeadline(time.Now().Add(24 * time.Hour))
				server.ServeConn(conn)
			}()
		}
	}()
	control.mutations.Lock()
	go func() {
		defer control.mutations.Unlock()
		if data, err := os.ReadFile(filepath.Join(p.Dir, "desired.json")); err == nil {
			var keys []string
			if err := json.Unmarshal(data, &keys); err != nil {
				j.WriteEvent("restore-error", err.Error())
				return
			}
			for _, key := range keys {
				if _, ok := cfg.Services[key]; !ok {
					continue
				}
				if err := s.Apply(supervisor.Start, key); err != nil {
					j.WriteEvent("restore-error", err.Error())
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			j.WriteEvent("restore-error", err.Error())
		}

	}()

	select {
	case <-ctx.Done():
		// An OS signal preserves desired state. A later launch can recover it.
		j.WriteEvent("host-signal", ctx.Err().Error())
		_ = s.Close()
	case <-control.done:
	}
	listener.Close()
	<-acceptDone
	clients.Wait()
	j.WriteEvent("host-stop", nil)
	return nil
}
