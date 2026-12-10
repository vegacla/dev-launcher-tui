package tui

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/vegacla/dev-launcher-tui/internal/supervisor"
)

func TestPortRecoveryRequiresConfirmationAndRetriesStart(t *testing.T) {
	m := codeFixture(t)
	external := exec.Command(os.Args[0], "-test.run=^TestPortFixtureProcess$")
	external.Env = append(os.Environ(), "DEVLAUNCHER_PORT_FIXTURE=0")
	out, err := external.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := external.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = external.Process.Kill(); _ = external.Wait() })
	portText, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText[:len(portText)-1])
	if err != nil {
		t.Fatal(err)
	}

	cfg := fmt.Sprintf("version: 1\nprojects:\n - id: demo\n   services:\n    - id: app\n      cmd: %s\n      args: ['-test.run=^TestPortFixtureProcess$']\n      env: {DEVLAUNCHER_PORT_FIXTURE: '%d'}\n      health: {type: tcp, port: %d, interval: 20ms}\n", strconv.Quote(os.Args[0]), port, port)
	if err := os.WriteFile(m.path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.s.Reload(m.path); err != nil {
		t.Fatal(err)
	}

	attempt := func() {
		t.Helper()
		cmd := m.action(supervisor.Start, "demo/app", "")
		result := cmd()
		msg, ok := result.(portOccupiedMsg)
		if !ok || msg.owner.PID != external.Process.Pid || msg.conflict.Port != port {
			t.Fatalf("expected PID %d on TCP %d, got %+v", external.Process.Pid, port, result)
		}
		send(m, msg)
	}
	attempt()
	if cmd := send(m, tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		t.Fatal("Enter must not authorize stopping a process")
	}
	send(m, press("n"))
	if m.busy || m.portRecovery != nil {
		t.Fatal("declining kept the app busy")
	}

	attempt()
	confirmed := send(m, press("y"))
	result, ok := confirmed().(resultMsg)
	if !ok || result.err != nil {
		t.Fatalf("recovery failed: %#v", result)
	}
	send(m, result)
	status := m.s.Snapshot().Statuses["demo/app"]
	if !status.Ready() || status.PID == external.Process.Pid {
		t.Fatalf("the retry did not start a new listener: %+v", status)
	}
}

func TestPortFixtureProcess(t *testing.T) {
	port, ok := os.LookupEnv("DEVLAUNCHER_PORT_FIXTURE")
	if !ok {
		return
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fmt.Println(listener.Addr().(*net.TCPAddr).Port)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}
}
