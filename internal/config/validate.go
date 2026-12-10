package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var validID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]*$")

func equalEnvKeys(a, b string) bool { return strings.EqualFold(a, b) }

func validURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("expected an HTTP(S) URL, got %q", raw)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("invalid URL port %q", port)
		}
	}
	return u, nil
}

func (c *Config) prepare(base string) error {
	d := c.Defaults
	if c.Version != 1 {
		return fmt.Errorf("unsupported config version %d (expected 1)", c.Version)
	}
	if err := c.Workspace.validate(); err != nil {
		return err
	}
	if cmd := c.Viewer.Editor.Cmd; strings.ContainsAny(cmd, "/\\") && !filepath.IsAbs(cmd) {
		c.Viewer.Editor.Cmd = resolve(base, cmd)
	}
	if d.StopTimeout <= 0 || d.StartupTimeout <= 0 || d.Health.Interval <= 0 || d.Health.Timeout <= 0 {
		return fmt.Errorf("default timeouts and intervals must be positive")
	}
	if d.Logs.MaxLines <= 0 || d.Logs.MaxBytes <= 0 || d.Logs.MaxLineBytes <= 0 || d.GlobalLogBytes <= 64 {
		return fmt.Errorf("invalid log limits")
	}
	if len(c.Projects) == 0 {
		return fmt.Errorf("at least one project is required")
	}
	c.Services = make(map[string]Service)
	projectIDs := make(map[string]bool)
	var keys []string
	for i := range c.Projects {
		p := &c.Projects[i]
		if !validID.MatchString(p.ID) || projectIDs[p.ID] {
			return fmt.Errorf("invalid or repeated project ID %q", p.ID)
		}
		projectIDs[p.ID] = true
		if p.Name == "" {
			p.Name = p.ID
		}
		p.Dir = resolve(base, p.Dir)
		if len(p.Services) == 0 {
			return fmt.Errorf("project %s has no services", p.ID)
		}
		for j := range p.Services {
			s := &p.Services[j]
			s.Key = p.ID + "/" + s.ID
			if !validID.MatchString(s.ID) || c.Services[s.Key].Key != "" {
				return fmt.Errorf("invalid or repeated service ID %q", s.Key)
			}
			if err := s.prepare(*p, d); err != nil {
				return fmt.Errorf("%s: %w", s.Key, err)
			}
			c.Services[s.Key] = *s
			keys = append(keys, s.Key)
		}
	}
	marks := make(map[string]uint8)
	var visit func(string) error
	visit = func(key string) error {
		switch marks[key] {
		case 1:
			return fmt.Errorf("dependency cycle at %s", key)
		case 2:
			return nil
		}
		marks[key] = 1
		for _, dep := range c.Services[key].DependsOn {
			if _, ok := c.Services[dep]; !ok {
				return fmt.Errorf("%s: unknown dependency %s", key, dep)
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		marks[key] = 2
		c.Order = append(c.Order, key)
		return nil
	}
	for _, key := range keys {
		if err := visit(key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) prepare(p Project, d Defaults) error {
	for platform, override := range s.OS {
		switch platform {
		case "windows", "linux", "darwin":
		default:
			return fmt.Errorf("unknown OS override %q", platform)
		}
		if override.Cmd != nil && strings.TrimSpace(*override.Cmd) == "" {
			return fmt.Errorf("empty %s override command", platform)
		}
		if err := validateEnv(override.Env); err != nil {
			return err
		}
	}
	s.applyOverride()
	if strings.TrimSpace(s.Cmd) == "" || strings.ContainsRune(s.Cmd, 0) {
		return fmt.Errorf("invalid or empty command")
	}
	if err := validateEnv(s.Env); err != nil {
		return err
	}
	for _, arg := range s.Args {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("argument contains a NUL")
		}
	}
	if s.Name == "" {
		s.Name = s.ID
	}
	s.Dir = resolve(p.Dir, s.Dir)
	if strings.ContainsAny(s.Cmd, "/\\") && !filepath.IsAbs(s.Cmd) {
		s.Cmd = resolve(s.Dir, s.Cmd)
	}
	for i, dep := range s.DependsOn {
		if !strings.Contains(dep, "/") {
			s.DependsOn[i] = p.ID + "/" + dep
		}
	}

	if s.Restart == "" {
		s.Restart = "never"
	}
	switch s.Restart {
	case "never", "on-failure", "always":
	default:
		return fmt.Errorf("invalid restart policy %q", s.Restart)
	}

	h := &s.Health
	if h.Interval == 0 {
		h.Interval = d.Health.Interval
	}
	if h.Timeout == 0 {
		h.Timeout = d.Health.Timeout
	}
	if h.Interval < 0 || h.Timeout < 0 {
		return fmt.Errorf("health timing must be positive")
	}
	if h.Type == "" {
		h.Type = "none"
	}
	if h.Host == "" {
		h.Host = "127.0.0.1"
	}
	switch h.Type {
	case "none", "process":
	case "tcp":
		if h.Port < 1 || h.Port > 65535 {
			return fmt.Errorf("invalid TCP health port %d", h.Port)
		}
		s.Ports = append(s.Ports, h.Port)
	case "http":
		u, err := validURL(h.URL)
		if err != nil {
			return err
		}
		if h.Status != 0 && (h.Status < 100 || h.Status > 599) {
			return fmt.Errorf("invalid HTTP health status %d", h.Status)
		}
		if host := u.Hostname(); host == "localhost" || host == "127.0.0.1" || host == "::1" {
			port, _ := strconv.Atoi(u.Port())
			if port == 0 {
				port = 80
				if u.Scheme == "https" {
					port = 443
				}
			}
			s.Ports = append(s.Ports, port)
		}
	default:
		return fmt.Errorf("unknown healthcheck type %q", h.Type)
	}
	if s.OpenURL != "" {
		if _, err := validURL(s.OpenURL); err != nil {
			return err
		}
	}
	seen := make(map[int]bool)
	ports := s.Ports[:0]
	for _, port := range s.Ports {
		if port < 1 || port > 65535 {
			return fmt.Errorf("invalid service port %d", port)
		}
		if !seen[port] {
			ports = append(ports, port)
			seen[port] = true
		}
	}
	s.Ports = ports
	return nil
}

func validateEnv(env map[string]string) error {
	for k, v := range env {
		if k == "" || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(v, 0) {
			return fmt.Errorf("invalid environment variable name or value for %q", k)
		}
	}
	return nil
}
