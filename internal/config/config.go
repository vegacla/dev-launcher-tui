package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"gopkg.in/yaml.v3"
)

type LogLimits struct {
	MaxLines     int `yaml:"max_lines"`
	MaxBytes     int `yaml:"max_bytes"`
	MaxLineBytes int `yaml:"max_line_bytes"`
}

type Timing struct {
	Interval time.Duration `yaml:"interval"`
	Timeout  time.Duration `yaml:"timeout"`
}

type Defaults struct {
	StopTimeout    time.Duration `yaml:"stop_timeout"`
	StartupTimeout time.Duration `yaml:"startup_timeout"`
	Logs           LogLimits     `yaml:"logs"`
	GlobalLogBytes int           `yaml:"global_log_bytes"`
	Health         Timing        `yaml:"health"`
}

type Health struct {
	Type   string `yaml:"type"`
	Host   string `yaml:"host"`
	Port   int    `yaml:"port"`
	URL    string `yaml:"url"`
	Status int    `yaml:"status"`
	Timing `yaml:",inline"`
}

type Command struct {
	Dir  string            `yaml:"dir"`
	Cmd  string            `yaml:"cmd"`
	Args []string          `yaml:"args"`
	Env  map[string]string `yaml:"env"`
}

type Override struct {
	Dir  *string           `yaml:"dir"`
	Cmd  *string           `yaml:"cmd"`
	Args *[]string         `yaml:"args"`
	Env  map[string]string `yaml:"env"`
}

type Service struct {
	ID        string `yaml:"id"`
	Name      string `yaml:"name"`
	Command   `yaml:",inline"`
	DependsOn []string            `yaml:"depends_on"`
	Ports     []int               `yaml:"ports"`
	OpenURL   string              `yaml:"open_url"`
	Health    Health              `yaml:"health"`
	Restart   string              `yaml:"restart"`
	OS        map[string]Override `yaml:"os"`
	Key       string              `yaml:"-"`
}

type Project struct {
	ID       string    `yaml:"id"`
	Name     string    `yaml:"name"`
	Dir      string    `yaml:"dir"`
	Services []Service `yaml:"services"`
}

type Config struct {
	Workspace `yaml:",inline"`
	Version   int                `yaml:"version"`
	Defaults  Defaults           `yaml:"defaults"`
	Projects  []Project          `yaml:"projects"`
	Services  map[string]Service `yaml:"-"`
	Order     []string           `yaml:"-"`
}

func Load(path string) (*Config, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(absolute)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	c := Config{Workspace: defaultWorkspace(), Defaults: Defaults{
		StopTimeout: 5 * time.Second, StartupTimeout: 30 * time.Second,
		Logs:           LogLimits{MaxLines: 500, MaxBytes: 65536, MaxLineBytes: 8192},
		GlobalLogBytes: 4 << 20, Health: Timing{Interval: 2 * time.Second, Timeout: 200 * time.Millisecond},
	}}
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected exactly one YAML document")
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.prepare(filepath.Dir(absolute)); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

func resolve(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

func (s *Service) applyOverride() {
	o := s.OS[runtime.GOOS]
	if o.Dir != nil {
		s.Dir = *o.Dir
	}
	if o.Cmd != nil {
		s.Cmd = *o.Cmd
	}
	if o.Args != nil {
		s.Args = *o.Args
	}
	if len(o.Env) > 0 {
		merged := make(map[string]string, len(s.Env)+len(o.Env))
		for k, v := range s.Env {
			merged[k] = v
		}
		for k, v := range o.Env {
			if runtime.GOOS == "windows" {
				for prev := range merged {
					if equalEnvKeys(prev, k) {
						delete(merged, prev)
					}
				}
			}
			merged[k] = v
		}
		s.Env = merged
	}
	s.OS = nil
}
