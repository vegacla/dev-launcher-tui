//go:build linux || darwin

package process

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

type tree struct{ cmd *exec.Cmd }

func startTree(path string, s config.Service, out, stderr *os.File) (*tree, error) {
	cmd := exec.Command(path, s.Args...)
	cmd.Dir = s.Dir
	cmd.Env = environment(s.Dir, s.Env)
	cmd.Stdout = out
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &tree{cmd: cmd}, nil
}

func (t *tree) pid() int { return t.cmd.Process.Pid }

func (t *tree) wait() (int, error) {
	err := t.cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		status := exit.Sys().(syscall.WaitStatus)
		if status.Signaled() {
			return 128 + int(status.Signal()), nil
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

func (t *tree) alive() (bool, error) {
	err := syscall.Kill(-t.pid(), 0)
	if errors.Is(err, syscall.ESRCH) {
		return false, nil
	}
	return err == nil, err
}

func (t *tree) send(sig syscall.Signal) error {
	err := syscall.Kill(-t.pid(), sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
func (t *tree) signal() error { return t.send(syscall.SIGTERM) }
func (t *tree) kill() error   { return t.send(syscall.SIGKILL) }
func (t *tree) close()        {}
