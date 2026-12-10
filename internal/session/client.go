package session

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/rpc"
	"os"
	"sync"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/health"
	"github.com/vegacla/dev-launcher-tui/internal/logs"
	"github.com/vegacla/dev-launcher-tui/internal/process"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

type Request struct {
	Action supervisor.Action
	Target string
	Status supervisor.Status
	After  uint64
	Tail   int
}

type Reply struct {
	Snapshot        supervisor.Snapshot
	Entries         []logs.Entry
	Metrics         process.Metrics
	Error           string
	ConflictService string
	ConflictPort    int
}

func (r Reply) err() error {
	if r.ConflictPort > 0 {
		return &supervisor.PortConflict{Service: r.ConflictService, PortError: &health.PortError{Port: r.ConflictPort, Err: errors.New(r.Error)}}
	}
	if r.Error != "" {
		return errors.New(r.Error)
	}
	return nil
}

type Client struct {
	paths  Paths
	mu     sync.Mutex
	cached supervisor.Snapshot
}

func (c *Client) ping(ctx context.Context, e Endpoint) error {
	var reply Reply
	return c.invoke(ctx, e, "Ping", Request{}, &reply)
}

func (c *Client) invoke(ctx context.Context, e Endpoint, method string, request Request, reply *Reply) error {
	token, err := hex.DecodeString(e.Token)
	if err != nil || len(token) != 32 {
		return errors.New("invalid session credential")
	}
	address, err := net.ResolveTCPAddr("tcp", e.Address)
	if err != nil || address.IP == nil || !address.IP.IsLoopback() {
		return errors.New("invalid session address")
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", e.Address)
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(token); err != nil {
		return err
	}
	client := rpc.NewClient(conn)
	defer client.Close()
	return client.Call("Control."+method, request, reply)
}

func (c *Client) call(method string, request Request, timeout time.Duration) (Reply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	data, err := os.ReadFile(c.paths.Endpoint)
	if err != nil {
		return Reply{}, err
	}
	var e Endpoint
	if err := json.Unmarshal(data, &e); err != nil {
		return Reply{}, err
	}
	var reply Reply
	err = c.invoke(ctx, e, method, request, &reply)
	if err != nil {
		return Reply{}, err
	}
	return reply, reply.err()
}

func (c *Client) Snapshot() supervisor.Snapshot {
	reply, err := c.call("Snapshot", Request{}, 2*time.Second)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		cached := c.cached
		cached.ConfigError = fmt.Sprintf("Supervisor connection: %v", err)
		return cached
	}
	c.cached = reply.Snapshot
	return reply.Snapshot
}
func (c *Client) Apply(action supervisor.Action, target string) error {
	_, err := c.call("Apply", Request{Action: action, Target: target}, 24*time.Hour)
	return err
}
func (c *Client) Reload(path string) error {
	if path != c.paths.Config {
		return errors.New("reload must use the current session configuration")
	}
	_, err := c.call("Reload", Request{}, time.Minute)
	return err
}
func (c *Client) Usage(status supervisor.Status) (process.Metrics, error) {
	reply, err := c.call("Usage", Request{Status: status}, 3*time.Second)
	return reply.Metrics, err
}
func (c *Client) Close() error {
	_, err := c.call("Shutdown", Request{}, 2*time.Minute)
	return err
}
func (c *Client) Proxy() *supervisor.Supervisor {
	store := &logs.Store{}
	store.RemoteEntries = func(key string, after uint64, tail int) []logs.Entry {
		reply, _ := c.call("Logs", Request{Target: key, After: after, Tail: tail}, 2*time.Second)
		return reply.Entries
	}
	store.RemoteClear = func(key string) { _, _ = c.call("Clear", Request{Target: key}, 2*time.Second) }
	return &supervisor.Supervisor{Remote: c, Logs: store}
}
