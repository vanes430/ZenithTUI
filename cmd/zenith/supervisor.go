package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"time"

	"zenith-tui/internal/config"
	"zenith-tui/internal/ipc"
	"zenith-tui/internal/logfile"
	"zenith-tui/internal/tui"
)

// runSupervisor ensures the background server process is running (attaching
// to an existing one, or spawning a detached one), then runs the TUI panel.
// Closing the panel normally leaves the background server running; an explicit
// Restart action stops it so the next launch applies the new config.
func runSupervisor(configPath, socketPath string) (int, error) {
	appConfig, err := config.Load(configPath)
	if err != nil {
		return 1, err
	}
	events := tui.NewEventChannel(1024)
	controller := newBackendController(configPath, socketPath, events)
	if err := controller.startServer(); err != nil {
		return 1, err
	}
	action, runErr := runTUIWithController(appConfig, configPath, controller, events)
	if runErr != nil {
		controller.closePanel()
		return 1, runErr
	}
	if action == tui.ExitRestart {
		_ = controller.stopServer()
		return 42, nil
	}
	// Quit / Ctrl+C / panel close: leave the background server running.
	controller.closePanel()
	return 0, nil
}

// ensureBackend attaches to a healthy running server or starts a detached
// background server process.
func ensureBackend(configPath, socketPath string, events tui.EventChannel) (*ipc.Client, *exec.Cmd, chan struct{}, error) {
	if client, err := ipc.Dial(socketPath, events); err == nil {
		if pingBackend(client) == nil {
			return client, nil, nil, nil
		}
		_ = client.Close()
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolve executable: %w", err)
	}
	logFile, err := logfile.OpenFile(logfile.DefaultPath)
	if err != nil {
		return nil, nil, nil, err
	}
	cmd := exec.Command(executable, "-mode", "server", "-config", configPath, "-socket", socketPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detachProcess(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, nil, nil, fmt.Errorf("start backend: %w", err)
	}
	_ = logFile.Close()
	waitDone := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(waitDone)
	}()
	client, err := dialBackendWithRetry(socketPath, events, 10*time.Second, waitDone)
	if err != nil {
		stopSpawnedProcess(cmd, waitDone)
		if waitErr != nil {
			return nil, nil, nil, fmt.Errorf("%w (backend: %v; see %s)", err, waitErr, logfile.DefaultPath)
		}
		return nil, nil, nil, fmt.Errorf("%w (see %s)", err, logfile.DefaultPath)
	}
	return client, cmd, waitDone, nil
}

// pingBackend verifies that the transport belongs to a responsive Zenith backend.
func pingBackend(client backendConn) error {
	ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	defer cancel()
	return client.Call(ctx, "ping", nil, nil)
}

// dialBackendWithRetry keeps dialing the IPC socket until the server is ready,
// the startup timeout expires, or the child process exits.
func dialBackendWithRetry(socketPath string, events tui.EventChannel, timeout time.Duration, processDone <-chan struct{}) (*ipc.Client, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		client, err := ipc.Dial(socketPath, events)
		if err == nil {
			if pingErr := pingBackend(client); pingErr == nil {
				return client, nil
			} else {
				_ = client.Close()
				lastErr = pingErr
			}
		} else {
			lastErr = err
		}
		select {
		case <-processDone:
			return nil, fmt.Errorf("backend exited before becoming ready")
		default:
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("backend did not become ready: %w", lastErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// stopSpawnedProcess kills a backend that failed to become ready.
func stopSpawnedProcess(cmd *exec.Cmd, waitDone <-chan struct{}) {
	select {
	case <-waitDone:
		return
	default:
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
	}
}

// shutdownBackend asks the server to shut down and waits until it is gone.
func shutdownBackend(client backendConn, socketPath string, cmd *exec.Cmd, waitDone chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	_ = client.Call(ctx, "shutdown", nil, nil)
	cancel()
	_ = client.Close()
	if waitDone != nil {
		select {
		case <-waitDone:
			return
		case <-time.After(5 * time.Second):
		}
		stopSpawnedProcess(cmd, waitDone)
		return
	}
	// Server was already running before this supervisor attached: wait for
	// its socket to disappear so the next launch starts fresh.
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("unix", socketPath, 100*time.Millisecond)
		if err != nil {
			return
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// runStop shuts down the background server if one is running.
func runStop(socketPath string) (int, error) {
	events := tui.NewEventChannel(16)
	client, err := ipc.Dial(socketPath, events)
	if err != nil {
		return 0, nil
	}
	shutdownBackend(client, socketPath, nil, nil)
	return 0, nil
}
