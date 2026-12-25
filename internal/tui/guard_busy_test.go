package tui

import (
	"strings"
	"testing"
)

func mustModel(t *testing.T, out any) Model {
	t.Helper()
	m, ok := out.(Model)
	if !ok {
		t.Fatalf("model type %T, want Model", out)
	}
	return m
}

func TestGuardBusyAction(t *testing.T) {
	// Idle: quit and reconnect execute immediately.
	idle := NewModel(nil, 20)
	reconnected := 0
	idle.onReconnect = func() { reconnected++ }
	out, cmd := idle.activateButton(2) // quit
	mm := mustModel(t, out)
	if mm.exitAction != ExitQuit || cmd == nil {
		t.Fatalf("idle quit: exitAction=%v cmd=%v, want ExitQuit + quit cmd", mm.exitAction, cmd != nil)
	}
	idle = NewModel(nil, 20)
	idle.onReconnect = func() { reconnected++ }
	out, cmd = idle.activateButton(3) // reconnect
	mm = mustModel(t, out)
	if reconnected != 1 || cmd != nil {
		t.Fatalf("idle reconnect: calls=%d cmd=%v, want 1 call/nil cmd", reconnected, cmd)
	}
	_ = mm

	// Busy: first call warns and does not exit/reconnect; second within 5s succeeds.
	busy := NewModel(nil, 20)
	busy.workerBusy = 1
	reconnected = 0
	busy.onReconnect = func() { reconnected++ }
	out, cmd = busy.activateButton(3)
	mm = mustModel(t, out)
	if reconnected != 0 || cmd != nil {
		t.Fatalf("busy reconnect first: calls=%d cmd=%v, want 0/nil", reconnected, cmd)
	}
	if len(mm.logs) == 0 || mm.logs[len(mm.logs)-1].Level != "warn" || !strings.Contains(mm.logs[len(mm.logs)-1].Message, "1 worker(s) busy") || !strings.Contains(mm.logs[len(mm.logs)-1].Message, "reconnect again within 5s") {
		t.Fatalf("busy reconnect first: logs=%+v, want warn with busy/5s message", mm.logs)
	}
	out, cmd = mm.activateButton(3)
	mm = mustModel(t, out)
	if reconnected != 1 {
		t.Fatalf("busy reconnect second: calls=%d, want 1", reconnected)
	}
	_ = cmd

	busy = NewModel(nil, 20)
	busy.workerBusy = 1
	out, cmd = busy.activateButton(2)
	mm = mustModel(t, out)
	if mm.exitAction != ExitQuit || cmd != nil { // ExitQuit is zero value; cmd distinguishes exit
		t.Fatalf("busy quit first: exitAction=%v cmd=%v, want no quit cmd", mm.exitAction, cmd)
	}
	if len(mm.logs) == 0 || mm.logs[len(mm.logs)-1].Level != "warn" || !strings.Contains(mm.logs[len(mm.logs)-1].Message, "quit again within 5s") {
		t.Fatalf("busy quit first: logs=%+v, want warn", mm.logs)
	}
	out, cmd = mm.activateButton(2)
	mm = mustModel(t, out)
	if mm.exitAction != ExitQuit || cmd == nil {
		t.Fatalf("busy quit second: exitAction=%v cmd=%v, want ExitQuit + quit cmd", mm.exitAction, cmd != nil)
	}

	// Console: --force bypasses the guard while busy.
	busy = NewModel(nil, 20)
	busy.workerBusy = 1
	busy.input = []rune("quit --force")
	out, cmd = busy.runCommand()
	mm = mustModel(t, out)
	if mm.exitAction != ExitQuit || cmd == nil {
		t.Fatalf("busy quit --force: exitAction=%v cmd=%v, want ExitQuit + quit cmd", mm.exitAction, cmd != nil)
	}
}
