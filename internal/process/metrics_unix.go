//go:build linux || darwin

package process

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func Usage(pid int) (Metrics, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "pcpu=,rss=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return Metrics{}, err
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 {
		return Metrics{}, fmt.Errorf("unexpected ps output for PID %d", pid)
	}
	cpu, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return Metrics{}, err
	}
	rss, err := strconv.ParseUint(fields[1], 10, 64)
	return Metrics{CPUPercent: cpu, ResidentBytes: rss * 1024}, err
}
