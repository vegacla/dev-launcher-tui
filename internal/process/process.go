package process

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/config"
)

type Process struct {
	tree           *tree
	Stdout, Stderr *os.File
}

type Metrics struct {
	CPUPercent    float64
	ResidentBytes uint64
}

func Start(s config.Service) (*Process, error) {
	info, err := os.Stat(s.Dir)
	if err != nil {
		return nil, fmt.Errorf("working directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("working directory %q is not a directory", s.Dir)
	}
	path, err := exec.LookPath(s.Cmd)
	if err != nil {
		return nil, fmt.Errorf("executable %q: %w", s.Cmd, err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	out, outWriter, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer outWriter.Close()
	stderr, errWriter, err := os.Pipe()
	if err != nil {
		out.Close()
		return nil, err
	}
	defer errWriter.Close()
	child, err := startTree(path, s, outWriter, errWriter)
	if err != nil {
		out.Close()
		stderr.Close()
		return nil, err
	}
	return &Process{tree: child, Stdout: out, Stderr: stderr}, nil
}

func (p *Process) PID() int           { return p.tree.pid() }
func (p *Process) Wait() (int, error) { return p.tree.wait() }

func (p *Process) EndTree(grace time.Duration) error {
	defer p.tree.close()
	if alive, err := p.tree.alive(); err == nil && !alive {
		return nil
	}
	var signalErr error
	if grace > 0 {
		signalErr = p.tree.signal()
		if signalErr == nil {
			if err := p.awaitEmpty(grace); err == nil {
				return nil
			}
		}
	}
	if err := p.tree.kill(); err != nil {
		return errors.Join(signalErr, err)
	}
	return p.awaitEmpty(2 * time.Second)
}

func (p *Process) awaitEmpty(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		alive, err := p.tree.alive()
		if err != nil {
			return err
		}
		if !alive {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("process tree remained active after timeout")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func environment(dir string, values map[string]string) []string {
	cmd := exec.Cmd{Dir: dir}
	env := cmd.Environ()
	for k, v := range values {
		env = append(env, k+"="+v)
	}
	return env
}
