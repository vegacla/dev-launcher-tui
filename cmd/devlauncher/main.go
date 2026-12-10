package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/config"
	"github.com/vegacla/dev-launcher-tui/internal/journal"
	"github.com/vegacla/dev-launcher-tui/internal/logs"
	"github.com/vegacla/dev-launcher-tui/internal/session"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
	"github.com/vegacla/dev-launcher-tui/internal/tui"
)

const usage = `DevLauncher 0.1.0

Usage:
  devlauncher [--config PATH]
  devlauncher [--config PATH] init
  devlauncher [--config PATH] validate
  devlauncher [--config PATH] list [--json]
  devlauncher [--config PATH] run [PROJECT | PROJECT/SERVICE] [--json]
  devlauncher [--config PATH] shutdown
  devlauncher [--config PATH] log-dir

Default configuration: projects.yaml
`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := dispatch(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func dispatch(ctx context.Context, args []string) (err error) {
	flags := flag.NewFlagSet("devlauncher", flag.ContinueOnError)
	path := flags.String("config", "projects.yaml", "configuration file")
	version := flags.Bool("version", false, "print the version")
	flags.Usage = func() { fmt.Fprint(flags.Output(), usage) }
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	args = flags.Args()
	if *version {
		fmt.Println("0.1.0")
		return nil
	}
	command, target := "tui", ""
	asJSON := false
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "help":
		fmt.Print(usage)
		return nil
	case "version", "--version":
		fmt.Println("0.1.0")
		return nil
	case "tui", "init", "validate", "list", "run", "internal-host", "internal-ui", "shutdown", "log-dir":
	default:
		return fmt.Errorf("unknown command %q (see devlauncher --help)", command)
	}
	for _, arg := range args {
		switch {
		case arg == "--json" && (command == "list" || command == "run"):
			asJSON = true
		case command == "run" && target == "" && !strings.HasPrefix(arg, "-"):
			target = arg
		default:
			return fmt.Errorf("unexpected argument %q for %s", arg, command)
		}
	}
	if command == "init" {
		return initConfig(*path)
	}
	paths, err := session.Locate(*path)
	if err != nil {
		return err
	}
	if command == "log-dir" {
		fmt.Println(paths.Dir)
		return nil
	}
	if command == "shutdown" {
		client, err := paths.Connect(ctx)
		if err != nil {
			return err
		}
		return client.Close()
	}
	role := "launcher"
	switch command {
	case "internal-host":
		role = "host"
	case "internal-ui":
		role = "interface"
	case "run":
		role = "foreground"
	}
	if command == "tui" || command == "internal-host" || command == "internal-ui" || command == "run" {
		var cleanup func()
		cleanup, err = session.CaptureCrashes(paths, role)
		if err != nil {
			return err
		}
		defer cleanup()
		defer func() {
			if err != nil {
				if report, openErr := journal.Open(filepath.Join(paths.Dir, role+"-errors.jsonl")); openErr == nil {
					report.WriteEvent("error", err.Error())
					report.Close()
				}
			}
		}()
	}
	if command == "internal-host" {
		return session.Serve(ctx, paths)
	}
	if command == "internal-ui" {
		client, err := paths.Connect(ctx)
		if err != nil {
			return err
		}
		err = tui.Run(ctx, client.Proxy(), paths.Config)
		if err == nil || ctx.Err() != nil {
			return client.Close()
		}
		return err
	}
	c, err := config.Load(*path)
	if err != nil {
		return err
	}
	if command == "validate" {
		fmt.Printf("Valid configuration: %d project(s), %d service(s)\n", len(c.Projects), len(c.Services))
		return nil
	}
	if command == "list" {
		return listServices(c, asJSON)
	}
	if command == "tui" {
		return session.Launch(ctx, paths)
	}

	s := supervisor.New(c)
	report, openErr := journal.Open(filepath.Join(paths.Dir, "foreground-services.jsonl"))
	if openErr != nil {
		_ = s.Close()
		return openErr
	}
	s.Logs.OnEntry = func(event logs.Event) { report.WriteEvent("service", event) }
	defer func() { err = errors.Join(err, s.Close()); report.Close() }()
	return runForeground(ctx, s, target, asJSON)
}

func initConfig(path string) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = out.WriteString(config.Starter)
	err = errors.Join(err, out.Close())
	if err != nil {
		_ = os.Remove(path)
		return err
	}
	fmt.Println("Created", path)
	return nil
}

type listedService struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Directory string   `json:"directory"`
	Command   string   `json:"command"`
	Ports     []int    `json:"ports,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
}

func listServices(c *config.Config, asJSON bool) error {
	var list []listedService
	for _, p := range c.Projects {
		for _, svc := range p.Services {
			list = append(list, listedService{svc.Key, svc.Name, svc.Dir, svc.Cmd, svc.Ports, svc.DependsOn})
		}
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(list)
	}
	for _, svc := range list {
		fmt.Printf("%-32s %s\n", svc.Key, svc.Name)
	}
	return nil
}

type event struct {
	Type    string             `json:"type"`
	Service string             `json:"service"`
	Status  *supervisor.Status `json:"status,omitempty"`
	Log     *logs.Entry        `json:"log,omitempty"`
}

func runForeground(ctx context.Context, s *supervisor.Supervisor, target string, asJSON bool) error {
	started := make(chan error, 1)
	go func() { started <- s.Apply(supervisor.Start, target) }()
	last := make(map[string]supervisor.Status)
	var sequence uint64
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	encoder := json.NewEncoder(os.Stdout)
	emit := func(e event) error {
		if asJSON {
			return encoder.Encode(e)
		}
		if e.Log != nil {
			_, err := fmt.Fprintf(os.Stdout, "[%s %s] %s\n", e.Service, e.Log.Stream, e.Log.Message)
			return err
		}
		_, err := fmt.Fprintf(os.Stdout, "[%s] %s / %s\n", e.Service, e.Status.State, e.Status.Health)
		return err
	}
	flush := func() (bool, error) {
		snapshot := s.Snapshot()
		var active bool
		for _, p := range snapshot.Projects {
			for _, svc := range p.Services {
				key := svc.Key
				status := snapshot.Statuses[key]
				active = active || status.Active() || status.Retrying
				if !reflect.DeepEqual(status, last[key]) {
					last[key] = status
					if status.State != supervisor.Stopped || status.RunID != 0 {
						if err := emit(event{Type: "status", Service: key, Status: &status}); err != nil {
							return false, err
						}
					}
				}
			}
		}
		for _, item := range s.Logs.Events(sequence) {
			if err := emit(event{Type: "log", Service: item.Key, Log: &item.Entry}); err != nil {
				return false, err
			}
			sequence = item.Entry.Sequence
		}
		return active, nil
	}
	var ready bool
	for {
		select {
		case <-ctx.Done():
			closeErr := s.Close()
			_, outputErr := flush()
			return errors.Join(closeErr, outputErr)
		case err := <-started:
			if err != nil {
				_, outputErr := flush()
				return errors.Join(err, outputErr)
			}
			ready = true
		case <-tick.C:
		}
		active, err := flush()
		if err != nil {
			return err
		}
		if ready && !active {
			for _, status := range last {
				if status.State == supervisor.Failed || status.State == supervisor.Blocked {
					return fmt.Errorf("%s: %s", status.Key, status.Diagnostic)
				}
			}
			return nil
		}
	}
}
