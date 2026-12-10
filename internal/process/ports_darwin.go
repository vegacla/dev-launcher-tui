package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func listenerPIDs(ctx context.Context, port int) ([]int, error) {
	data, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fp").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && len(data) == 0 && len(exit.Stderr) == 0 {
			return nil, nil
		}
		return nil, err
	}
	var pids []int
	for line := range strings.SplitSeq(string(data), "\n") {
		if pid, err := strconv.Atoi(strings.TrimPrefix(line, "p")); strings.HasPrefix(line, "p") && err == nil {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

func processIdentity(pid int) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=", "-o", "comm=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	data, err := cmd.Output()
	if err != nil {
		return "", "", err
	}
	value := strings.TrimSpace(string(data))
	fields := strings.Fields(value)
	if len(fields) < 6 {
		return "", "", fmt.Errorf("invalid process information")
	}
	return strings.Join(fields[5:], " "), value, nil
}

func (o PortOwner) Stop(ctx context.Context) error {
	if err := o.verify(ctx); err != nil {
		return err
	}
	p, err := os.FindProcess(o.PID)
	if err != nil {
		return err
	}
	defer p.Release()
	_, stamp, err := processIdentity(o.PID)
	if err != nil {
		return err
	}
	if stamp != o.stamp {
		return fmt.Errorf("PID %d no longer matches the confirmed process", o.PID)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.Kill(); err != nil {
		return err
	}
	for {
		pids, err := listenerPIDs(ctx, o.port)
		if err != nil {
			return err
		}
		if len(pids) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
