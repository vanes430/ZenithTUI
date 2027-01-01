package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"zenith-tui/internal/tui"
)

type callResponse struct {
	raw json.RawMessage
	err error
}

// Client connects the TUI frontend to the background server.
type Client struct {
	conn    net.Conn
	writeMu sync.Mutex
	encoder *json.Encoder
	events  tui.EventChannel

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan callResponse

	done      chan struct{}
	closeOnce sync.Once
	closing   atomic.Bool
}

// Dial connects to the backend IPC socket and starts forwarding events into
// events.
func Dial(socketPath string, events tui.EventChannel) (*Client, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: dial %s: %w", socketPath, err)
	}
	client := &Client{
		conn:    conn,
		encoder: json.NewEncoder(conn),
		events:  events,
		pending: make(map[int64]chan callResponse),
		done:    make(chan struct{}),
	}
	go client.readLoop()
	return client, nil
}

// readLoop decodes server events and RPC responses.
func (client *Client) readLoop() {
	decoder := json.NewDecoder(client.conn)
	for {
		var message wireMessage
		if err := decoder.Decode(&message); err != nil {
			client.shutdown(err)
			return
		}
		if message.Event != nil {
			if event, ok := message.Event.ToTUI(); ok {
				client.events.Emit(event)
			}
			continue
		}
		if message.ID == 0 {
			continue
		}
		client.mu.Lock()
		responseChannel, ok := client.pending[message.ID]
		delete(client.pending, message.ID)
		client.mu.Unlock()
		if !ok {
			continue
		}
		if message.Error != "" {
			responseChannel <- callResponse{err: errors.New(message.Error)}
		} else {
			responseChannel <- callResponse{raw: message.Result}
		}
	}
}

// Call performs one RPC request and decodes its result into result when set.
func (client *Client) Call(ctx context.Context, method string, params any, result any) error {
	var rawParams json.RawMessage
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("ipc: encode %s params: %w", method, err)
		}
		rawParams = data
	}
	client.mu.Lock()
	client.nextID++
	id := client.nextID
	responseChannel := make(chan callResponse, 1)
	client.pending[id] = responseChannel
	client.mu.Unlock()
	defer func() {
		client.mu.Lock()
		delete(client.pending, id)
		client.mu.Unlock()
	}()

	client.writeMu.Lock()
	err := client.encoder.Encode(wireMessage{ID: id, Method: method, Params: rawParams})
	client.writeMu.Unlock()
	if err != nil {
		return fmt.Errorf("ipc: send %s: %w", method, err)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-client.done:
		return errors.New("ipc: backend connection closed")
	case response := <-responseChannel:
		if response.err != nil {
			return response.err
		}
		if result != nil && len(response.raw) > 0 {
			if err := json.Unmarshal(response.raw, result); err != nil {
				return fmt.Errorf("ipc: decode %s result: %w", method, err)
			}
		}
		return nil
	}
}

// shutdown closes the client after a socket failure and fails pending calls.
func (client *Client) shutdown(err error) {
	client.closeOnce.Do(func() {
		close(client.done)
		_ = client.conn.Close()
		client.failPending(errors.New("ipc: backend connection closed"))
	})
	if client.closing.Load() {
		return
	}
	client.events.Emit(tui.LogEvent{
		Level:   "error",
		Message: fmt.Sprintf("backend connection lost: %v", err),
		At:      time.Now(),
	})
	client.events.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "backend disconnected"})
}

// Close disconnects from the backend without reporting a connection error.
func (client *Client) Close() error {
	client.closing.Store(true)
	client.closeOnce.Do(func() {
		close(client.done)
		_ = client.conn.Close()
		client.failPending(errors.New("ipc: client closed"))
	})
	return nil
}

// failPending delivers err to all in-flight RPC callers.
func (client *Client) failPending(err error) {
	client.mu.Lock()
	pending := client.pending
	client.pending = make(map[int64]chan callResponse)
	client.mu.Unlock()
	for _, responseChannel := range pending {
		responseChannel <- callResponse{err: err}
	}
}
