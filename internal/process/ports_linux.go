package process

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func listenerPIDs(ctx context.Context, port int) ([]int, error) {
	sockets := make(map[string]bool)
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		if err := listeningInodes(path, port, sockets); err != nil {
			return nil, err
		}
	}
	if len(sockets) == 0 {
		return nil, nil
	}

	procs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, entry := range procs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || !entry.IsDir() {
			continue
		}
		dir := "/proc/" + entry.Name() + "/fd"
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		matched := false
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(dir, fd.Name()))
			if err != nil {
				continue
			}
			inode, ok := strings.CutPrefix(link, "socket:[")
			if !ok {
				continue
			}
			inode, ok = strings.CutSuffix(inode, "]")
			if !ok {
				continue
			}
			if _, exists := sockets[inode]; exists {
				sockets[inode] = true
				matched = true
			}
		}
		if matched {
			pids = append(pids, pid)
		}
	}
	for _, found := range sockets {
		if !found {
			return nil, fmt.Errorf("one or more TCP listeners could not be identified")
		}
	}
	return pids, nil
}

func listeningInodes(path string, port int, sockets map[string]bool) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 10 || fields[3] != "0A" {
			continue
		}
		_, hexPort, _ := strings.Cut(fields[1], ":")
		number, err := strconv.ParseUint(hexPort, 16, 16)
		if err == nil && int(number) == port {
			sockets[fields[9]] = false
		}
	}
	return scanner.Err()
}

func processIdentity(pid int) (string, string, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", "", err
	}
	stat := string(data)
	start, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if start < 0 || end <= start {
		return "", "", fmt.Errorf("invalid process information")
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) <= 19 {
		return "", "", fmt.Errorf("missing process start time")
	}
	return stat[start+1 : end], fields[19], nil
}

func (o PortOwner) Stop(ctx context.Context) error {
	handle, err := unix.PidfdOpen(o.PID, 0)
	if err != nil {
		return fmt.Errorf("open stable Linux PID %d: %w", o.PID, err)
	}
	defer unix.Close(handle)

	_, stamp, err := processIdentity(o.PID)
	if err != nil {
		return err
	}
	if stamp != o.stamp {
		return fmt.Errorf("PID %d no longer matches the confirmed process", o.PID)
	}
	if err := o.verify(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := unix.PidfdSendSignal(handle, unix.SIGKILL, nil, 0); err != nil {
		return err
	}
	ready := []unix.PollFd{{Fd: int32(handle), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(ready, 100)
		if err != nil && !errors.Is(err, unix.EINTR) {
			return err
		}
		if n > 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}
