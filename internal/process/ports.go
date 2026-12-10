package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
)

// PortOwner captures the process identity observed before confirmation.
type PortOwner struct {
	PID   int
	Name  string
	port  int
	stamp string
}

func TCPPortListening(port int) bool {
	pids, err := listenerPIDs(context.Background(), port)
	return err == nil && len(pids) > 0
}

func ListeningOwner(ctx context.Context, port int) (PortOwner, error) {
	pid, err := soleListener(ctx, port)
	if err != nil {
		return PortOwner{}, err
	}
	if pid == os.Getpid() || pid <= 4 {
		return PortOwner{}, fmt.Errorf("cannot stop protected PID %d", pid)
	}
	name, stamp, err := processIdentity(pid)
	if err != nil {
		return PortOwner{}, fmt.Errorf("identify PID %d: %w", pid, err)
	}
	return PortOwner{PID: pid, Name: name, port: port, stamp: stamp}, nil
}

func (o PortOwner) verify(ctx context.Context) error {
	pid, err := soleListener(ctx, o.port)
	if err != nil {
		return err
	}
	if pid != o.PID {
		return fmt.Errorf("TCP %d now belongs to PID %d", o.port, pid)
	}
	return nil
}

func soleListener(ctx context.Context, port int) (int, error) {
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid TCP port %d", port)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	pids, err := listenerPIDs(ctx, port)
	if err != nil {
		return 0, err
	}
	slices.Sort(pids)
	pids = slices.Compact(pids)
	switch len(pids) {
	case 0:
		return 0, errors.New("no accessible TCP listener found")
	case 1:
		return pids[0], nil
	default:
		return 0, fmt.Errorf("multiple listeners use this port (PIDs %v)", pids)
	}
}
