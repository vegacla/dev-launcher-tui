package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/journal"
)

func Ensure(ctx context.Context, p Paths) (*Client, error) {
	if client, err := p.Connect(ctx); err == nil {
		return client, nil
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	log, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	cmd := exec.Command(executable, "--config", p.Config, "internal-host")
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		log.Close()
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTicker(100 * time.Millisecond)
	defer timer.Stop()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			return nil, errors.New("supervisor did not become ready; inspect host-errors.jsonl")
		case err := <-done:
			if client, connectErr := p.Connect(ctx); connectErr == nil {
				return client, nil
			}
			return nil, fmt.Errorf("supervisor startup: %v (see %s)", err, filepath.Join(p.Dir, "host-errors.jsonl"))
		case <-timer.C:
			if client, err := p.Connect(ctx); err == nil {
				return client, nil
			}
		}
	}
}

func Launch(ctx context.Context, p Paths) error {
	restoreTerminal := terminalRestore()
	defer restoreTerminal()
	unlock, err := lock(filepath.Join(p.Dir, "interface.lock"))
	if err != nil {
		return fmt.Errorf("another interface is attached to this configuration: %w", err)
	}
	defer unlock()
	// Opening the application explicitly starts a new session after a previous shutdown.
	_ = os.Remove(filepath.Join(p.Dir, "stopped"))
	client, err := Ensure(ctx, p)
	if err != nil {
		return err
	}
	j, err := journal.Open(filepath.Join(p.Dir, "launcher.jsonl"))
	if err != nil {
		return err
	}
	defer j.Close()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			return client.Close()
		}
		cmd := exec.Command(executable, "--config", p.Config, "internal-ui")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, io.MultiWriter(os.Stderr, j)
		started := time.Now()
		j.WriteEvent("interface-start", nil)
		if err := cmd.Start(); err != nil {
			return err
		}
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		ticker := time.NewTicker(time.Second)
		var exitErr error
		running := true
		for running {
			select {
			case exitErr = <-exited:
				running = false
			case <-ctx.Done():
				_ = cmd.Process.Kill()
				<-exited
				restoreTerminal()
				ticker.Stop()
				return client.Close()
			case <-ticker.C:
				if _, err := os.Stat(filepath.Join(p.Dir, "stopped")); err == nil {
					_ = cmd.Process.Kill()
					<-exited
					ticker.Stop()
					return nil
				}
				probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
				_, probeErr := p.Connect(probe)
				cancel()
				if probeErr != nil {
					j.WriteEvent("host-recovery", probeErr.Error())
					if recovered, err := Ensure(ctx, p); err == nil {
						client = recovered
					} else {
						j.WriteEvent("host-recovery-error", err.Error())
					}
				}
			}
		}
		ticker.Stop()
		if exitErr == nil {
			j.WriteEvent("interface-stop", "normal")
			return nil
		}
		restoreTerminal()
		j.WriteEvent("interface-crash", exitErr.Error())
		if time.Since(started) > time.Minute {
			failures = 0
		}
		failures++
		if failures > 5 {
			return fmt.Errorf("interface failed five times; services remain supervised. Inspect %s and relaunch", p.Dir)
		}
		fmt.Fprintln(os.Stderr, "DevLauncher interface failed; reconnecting to supervised services…")
		timer := time.NewTimer(time.Duration(failures) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return client.Close()
		case <-timer.C:
		}
	}
}
