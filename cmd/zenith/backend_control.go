package main

import (
	"context"
	"errors"
	"os/exec"
	"sync"

	"zenith-tui/internal/tui"
)

// backendConn is the transport between the TUI panel and the background
// server: the local Unix-socket IPC client or an HTTP attach client.
type backendConn interface {
	Call(ctx context.Context, method string, params any, result any) error
	Close() error
}

// backendController owns the current IPC client connection to the background
// server and can stop/start that server from the TUI panel.
type backendController struct {
	configPath string
	socketPath string
	events     tui.EventChannel

	// external marks an attach-mode connection to a server this panel did
	// not spawn: start/stop server actions must not spawn or shut it down.
	external bool

	mu       sync.Mutex
	client   backendConn
	spawned  *exec.Cmd
	waitDone chan struct{}
}

// newBackendController creates a controller bound to config/socket/events.
func newBackendController(configPath, socketPath string, events tui.EventChannel) *backendController {
	return &backendController{configPath: configPath, socketPath: socketPath, events: events}
}

// attach stores an active client and optional spawned process bookkeeping.
func (controller *backendController) attach(client backendConn, cmd *exec.Cmd, waitDone chan struct{}) {
	controller.mu.Lock()
	controller.client = client
	controller.spawned = cmd
	controller.waitDone = waitDone
	controller.mu.Unlock()
}

// HasClient reports whether the panel currently has a backend connection.
func (controller *backendController) HasClient() bool {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	return controller.client != nil
}

// current returns the active IPC client or an error when the server is down.
func (controller *backendController) current() (backendConn, error) {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	if controller.client == nil {
		return nil, errors.New("background server is not running")
	}
	return controller.client, nil
}

// Call performs one RPC request on the active client.
func (controller *backendController) Call(ctx context.Context, method string, params any, result any) error {
	client, err := controller.current()
	if err != nil {
		return err
	}
	return client.Call(ctx, method, params, result)
}

// startServer ensures the background server is running and attaches a fresh
// IPC client to it. In attach mode the server is external: it is never
// spawned from the panel, only checked for reachability.
func (controller *backendController) startServer() error {
	if controller.external {
		client, err := controller.current()
		if err != nil {
			return err
		}
		return pingBackend(client)
	}
	if client, err := controller.current(); err == nil {
		if pingBackend(client) == nil {
			return nil
		}
		controller.clearClient(client)
	}
	client, cmd, waitDone, err := ensureBackend(controller.configPath, controller.socketPath, controller.events)
	if err != nil {
		return err
	}
	controller.attach(client, cmd, waitDone)
	return nil
}

// stopServer shuts down the background server and clears the active client.
// In attach mode the external server keeps running (like closing an
// OpenCode TUI attached to a `serve` backend); this is a no-op.
func (controller *backendController) stopServer() error {
	if controller.external {
		return nil
	}
	controller.mu.Lock()
	client := controller.client
	cmd := controller.spawned
	waitDone := controller.waitDone
	controller.client = nil
	controller.spawned = nil
	controller.waitDone = nil
	controller.mu.Unlock()
	if client == nil {
		return nil
	}
	shutdownBackend(client, controller.socketPath, cmd, waitDone)
	return nil
}

// clearClient drops a stale client without stopping its backend.
func (controller *backendController) clearClient(target backendConn) {
	controller.mu.Lock()
	if controller.client == target {
		controller.client = nil
		controller.spawned = nil
		controller.waitDone = nil
	}
	controller.mu.Unlock()
	_ = target.Close()
}

// closePanel disconnects the TUI panel without stopping the background server.
func (controller *backendController) closePanel() {
	controller.mu.Lock()
	client := controller.client
	controller.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
}
