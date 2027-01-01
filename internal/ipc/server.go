package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Handler executes one RPC request from a frontend client.
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, error)

const (
	maxBacklog   = 512
	clientBuffer = 2048
)

// Hub owns the Unix socket listener, connected frontend clients, and a bounded
// event backlog replayed to newly attached clients.
type Hub struct {
	ctx        context.Context
	listener   net.Listener
	socketPath string
	handler    Handler

	mu      sync.Mutex
	clients map[*serverConn]struct{}
	backlog [][]byte
	closed  bool
}

// Serve listens on socketPath and dispatches RPC requests to handler.
func Serve(ctx context.Context, socketPath string, handler Handler) (*Hub, error) {
	if socketPath == "" {
		return nil, fmt.Errorf("ipc: empty socket path")
	}
	if dir := filepath.Dir(socketPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("ipc: create socket dir: %w", err)
		}
	}
	if _, err := os.Stat(socketPath); err == nil {
		if conn, dialErr := net.DialTimeout("unix", socketPath, 200*time.Millisecond); dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ipc: socket %s already in use", socketPath)
		}
		_ = os.Remove(socketPath)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: listen %s: %w", socketPath, err)
	}
	_ = os.Chmod(socketPath, 0o600)
	hub := &Hub{
		ctx:        ctx,
		listener:   listener,
		socketPath: socketPath,
		handler:    handler,
		clients:    make(map[*serverConn]struct{}),
	}
	go hub.acceptLoop()
	go func() {
		<-ctx.Done()
		hub.Close()
	}()
	return hub, nil
}

// acceptLoop accepts frontend connections until the listener is closed.
func (hub *Hub) acceptLoop() {
	for {
		conn, err := hub.listener.Accept()
		if err != nil {
			hub.mu.Lock()
			closed := hub.closed
			hub.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		hub.addClient(conn)
	}
}

// addClient registers a new frontend connection and replays the backlog.
func (hub *Hub) addClient(conn net.Conn) {
	client := &serverConn{hub: hub, conn: conn, out: make(chan []byte, clientBuffer), done: make(chan struct{})}
	hub.mu.Lock()
	if hub.closed {
		hub.mu.Unlock()
		client.close()
		return
	}
	for _, frame := range hub.backlog {
		client.out <- frame
	}
	hub.clients[client] = struct{}{}
	hub.mu.Unlock()
	go client.writeLoop()
	go client.readLoop()
}

// removeClient drops a disconnected frontend connection.
func (hub *Hub) removeClient(client *serverConn) {
	hub.mu.Lock()
	delete(hub.clients, client)
	hub.mu.Unlock()
}

// Publish broadcasts one event to all connected frontends and keeps a bounded
// backlog for clients that attach later (e.g. during startup or reconnect).
func (hub *Hub) Publish(event Event) {
	data, err := json.Marshal(wireMessage{Event: &event})
	if err != nil {
		return
	}
	frame := append(data, '\n')
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if hub.closed {
		return
	}
	hub.backlog = append(hub.backlog, frame)
	if len(hub.backlog) > maxBacklog {
		hub.backlog = hub.backlog[len(hub.backlog)-maxBacklog:]
	}
	for client := range hub.clients {
		select {
		case client.out <- frame:
		default:
		}
	}
}

// Close stops the listener, removes the socket file, and disconnects clients.
func (hub *Hub) Close() {
	hub.mu.Lock()
	if hub.closed {
		hub.mu.Unlock()
		return
	}
	hub.closed = true
	clients := make([]*serverConn, 0, len(hub.clients))
	for client := range hub.clients {
		clients = append(clients, client)
	}
	hub.clients = nil
	hub.mu.Unlock()
	_ = hub.listener.Close()
	_ = os.Remove(hub.socketPath)
	for _, client := range clients {
		client.close()
	}
}

// serverConn is one connected frontend connection.
type serverConn struct {
	hub       *Hub
	conn      net.Conn
	out       chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

// writeLoop serializes writes to the socket.
func (conn *serverConn) writeLoop() {
	for {
		select {
		case frame := <-conn.out:
			_ = conn.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err := conn.conn.Write(frame); err != nil {
				conn.close()
				return
			}
		case <-conn.done:
			return
		}
	}
}

// readLoop decodes RPC requests until the connection closes.
func (conn *serverConn) readLoop() {
	defer func() {
		conn.hub.removeClient(conn)
		conn.close()
	}()
	decoder := json.NewDecoder(conn.conn)
	for {
		var message wireMessage
		if err := decoder.Decode(&message); err != nil {
			return
		}
		if message.ID == 0 || message.Method == "" {
			continue
		}
		go conn.hub.dispatch(conn, message)
	}
}

// dispatch runs one RPC request and sends its response.
func (hub *Hub) dispatch(conn *serverConn, request wireMessage) {
	response := wireMessage{ID: request.ID}
	result, err := hub.call(request.Method, request.Params)
	if err != nil {
		response.Error = err.Error()
	} else if result != nil {
		data, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			response.Error = marshalErr.Error()
		} else {
			response.Result = data
		}
	}
	frame, err := json.Marshal(response)
	if err != nil {
		return
	}
	_ = conn.sendFrame(append(frame, '\n'))
}

// call invokes the handler with panic recovery so a buggy RPC cannot crash the
// whole backend process.
func (hub *Hub) call(method string, params json.RawMessage) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("ipc: handler panic in %s: %v", method, recovered)
		}
	}()
	return hub.handler(hub.ctx, method, params)
}

// sendFrame queues one reliable frame (RPC response) for the client.
func (conn *serverConn) sendFrame(frame []byte) error {
	select {
	case conn.out <- frame:
		return nil
	case <-conn.done:
		return errors.New("ipc: connection closed")
	}
}

// close idempotently tears down the connection.
func (conn *serverConn) close() {
	conn.closeOnce.Do(func() {
		close(conn.done)
		_ = conn.conn.Close()
	})
}
