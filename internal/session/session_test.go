package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

func TestRemoteSupervisorRecoversZeroExitAndReattaches(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "projects.yaml")
	yaml := fmt.Sprintf("version: 1\nprojects:\n - id: demo\n   services:\n    - id: worker\n      cmd: %s\n      args: ['-test.run=^TestWorkerHelper$']\n      env: {DEVLAUNCHER_SESSION_HELPER: 'yes'}\n      restart: always\n", strconv.Quote(os.Args[0]))
	if err := os.WriteFile(config, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	p := Paths{Dir: dir, Endpoint: filepath.Join(dir, "endpoint.json"), Config: config}
	start := func() (context.CancelFunc, <-chan error, *Client) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- Serve(ctx, p) }()
		t.Cleanup(cancel)
		var client *Client
		waitFor(t, func() bool { var err error; client, err = p.Connect(context.Background()); return err == nil })
		return cancel, done, client
	}
	cancel, done, client := start()
	if err := client.Apply(supervisor.Start, "demo/worker"); err != nil {
		t.Fatal(err)
	}
	first := client.Snapshot().Statuses["demo/worker"].RunID
	waitFor(t, func() bool { return client.Snapshot().Statuses["demo/worker"].RunID > first })
	proxy := client.Proxy()
	waitFor(t, func() bool { return len(proxy.Logs.Entries("demo/worker", 0, 0)) > 0 })
	// Detaching this client cannot affect the independently hosted process.
	reattached, err := p.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if reattached.Snapshot().Statuses["demo/worker"].RunID < first {
		t.Fatal("lost hosted state")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("host did not stop")
	}
	_, nextDone, next := start()
	waitFor(t, func() bool { return next.Snapshot().Statuses["demo/worker"].RunID > 0 })
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-nextDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("explicit shutdown did not finish")
	}
	desired, err := os.ReadFile(filepath.Join(dir, "desired.json"))
	if err != nil || string(desired) != "[]" {
		t.Fatalf("shutdown recovery state = %q, %v", desired, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "services.jsonl"))
	if err != nil || len(data) == 0 {
		t.Fatal("service output was not persisted")
	}
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for time.Now().Before(until) {
		if condition() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

func TestWorkerHelper(t *testing.T) {
	if os.Getenv("DEVLAUNCHER_SESSION_HELPER") != "yes" {
		return
	}
	fmt.Println("persistent worker output")
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
}

func TestCrashOutputContainsStack(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashHelper$")
	cmd.Env = append(os.Environ(), "DEVLAUNCHER_CRASH_HELPER="+dir)
	if err := cmd.Run(); err == nil {
		t.Fatal("fixture did not crash")
	}
	files, err := filepath.Glob(filepath.Join(dir, "fixture-crash-*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("missing crash log: %v %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(data), "fixture crash") || !strings.Contains(string(data), "TestCrashHelper") {
		t.Fatalf("missing panic stack in crash output: %q, %v", data, err)
	}
}

func TestCrashHelper(t *testing.T) {
	dir := os.Getenv("DEVLAUNCHER_CRASH_HELPER")
	if dir == "" {
		return
	}
	_, err := CaptureCrashes(Paths{Dir: dir}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	// A goroutine bypasses the testing package's panic recovery, exercising runtime crash output.
	go func() { panic("fixture crash") }()
	time.Sleep(5 * time.Second)
	t.Fatal("fixture panic did not terminate the process")
}
