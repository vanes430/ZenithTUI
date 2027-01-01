package ipc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	httpMaxRequestBytes  = 16 << 20
	httpSubscriberBuffer = 512
)

// HTTPServer exposes the same backend Handler and event stream as the Unix
// Hub over HTTP, mirroring OpenCode's `serve`/`attach` split: request/response
// RPC under /api/rpc/{method} and a server-sent event stream at /event.
type HTTPServer struct {
	server   *http.Server
	listener net.Listener
	handler  Handler
	username string
	password string

	mu          sync.Mutex
	subscribers map[chan []byte]struct{}
	backlog     [][]byte
	closed      bool
	done        chan struct{}
}

// ServeHTTP listens on addr (host:port) and serves handler. Binding a
// non-loopback address requires a password (HTTP basic auth, user defaults
// to "zenith"); loopback binds may omit it.
func ServeHTTP(ctx context.Context, addr, username, password string, handler Handler) (*HTTPServer, error) {
	if addr == "" {
		return nil, fmt.Errorf("ipc: empty HTTP address")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("ipc: parse HTTP address %s: %w", addr, err)
	}
	if password == "" && !IsLoopbackHost(host) {
		return nil, fmt.Errorf("ipc: HTTP bind %s requires -password (non-loopback address)", addr)
	}
	if username == "" {
		username = "zenith"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ipc: listen %s: %w", addr, err)
	}
	httpServer := &HTTPServer{
		listener:    listener,
		handler:     handler,
		username:    username,
		password:    password,
		subscribers: make(map[chan []byte]struct{}),
		done:        make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/info", httpServer.handleInfo)
	mux.HandleFunc("POST /api/rpc/{method}", httpServer.handleRPC)
	mux.HandleFunc("GET /event", httpServer.handleEvents)
	httpServer.server = &http.Server{
		Handler:           httpServer.withAuth(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = httpServer.server.Serve(listener)
	}()
	go func() {
		<-ctx.Done()
		httpServer.Close()
	}()
	return httpServer, nil
}

// Addr returns the actual listening address (resolves port 0).
func (server *HTTPServer) Addr() string {
	return server.listener.Addr().String()
}

// Publish broadcasts one event to all HTTP subscribers and keeps a bounded
// backlog replayed to newly attached clients, mirroring Hub.Publish.
func (server *HTTPServer) Publish(event Event) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	if server.closed {
		return
	}
	server.backlog = append(server.backlog, data)
	if len(server.backlog) > maxBacklog {
		server.backlog = server.backlog[len(server.backlog)-maxBacklog:]
	}
	for subscriber := range server.subscribers {
		select {
		case subscriber <- data:
		default:
		}
	}
}

// Close stops the HTTP server and disconnects SSE subscribers.
func (server *HTTPServer) Close() {
	server.mu.Lock()
	if server.closed {
		server.mu.Unlock()
		return
	}
	server.closed = true
	close(server.done)
	server.subscribers = nil
	server.mu.Unlock()
	_ = server.server.Close()
}

func (server *HTTPServer) withAuth(next http.Handler) http.Handler {
	if server.password == "" {
		return next
	}
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		username, password, ok := request.BasicAuth()
		if !ok || username != server.username ||
			subtle.ConstantTimeCompare([]byte(password), []byte(server.password)) != 1 {
			writer.Header().Set("WWW-Authenticate", `Basic realm="zenith"`)
			writeHTTPJSON(writer, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func (server *HTTPServer) handleInfo(writer http.ResponseWriter, _ *http.Request) {
	writeHTTPJSON(writer, http.StatusOK, map[string]string{
		"status":    "ok",
		"server":    "zenith",
		"transport": "http",
	})
}

func (server *HTTPServer) handleRPC(writer http.ResponseWriter, request *http.Request) {
	method := request.PathValue("method")
	body, err := io.ReadAll(io.LimitReader(request.Body, httpMaxRequestBytes))
	if err != nil {
		writeHTTPJSON(writer, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var params json.RawMessage
	if len(body) > 0 {
		params = body
	}
	result, handlerErr := callHTTPHandler(server.handler, method, params)
	if handlerErr != nil {
		writeHTTPJSON(writer, http.StatusInternalServerError, map[string]string{"error": handlerErr.Error()})
		return
	}
	if result == nil {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("null"))
		return
	}
	writeHTTPJSON(writer, http.StatusOK, result)
}

func (server *HTTPServer) handleEvents(writer http.ResponseWriter, request *http.Request) {
	flusher, ok := writer.(http.Flusher)
	if !ok {
		writeHTTPJSON(writer, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	subscriber := make(chan []byte, httpSubscriberBuffer)
	server.mu.Lock()
	if server.closed {
		server.mu.Unlock()
		return
	}
	for _, frame := range server.backlog {
		select {
		case subscriber <- frame:
		default:
		}
	}
	server.subscribers[subscriber] = struct{}{}
	server.mu.Unlock()
	defer func() {
		server.mu.Lock()
		delete(server.subscribers, subscriber)
		server.mu.Unlock()
	}()

	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Connection", "keep-alive")
	writer.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-request.Context().Done():
			return
		case <-server.done:
			return
		case frame := <-subscriber:
			if _, err := fmt.Fprintf(writer, "data: %s\n\n", frame); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := writer.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// callHTTPHandler invokes the handler with panic recovery so a buggy RPC
// cannot crash the backend process.
func callHTTPHandler(handler Handler, method string, params json.RawMessage) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("ipc: handler panicked: %v", recovered)
		}
	}()
	return handler(context.Background(), method, params)
}

func writeHTTPJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

// IsLoopbackHost reports whether host resolves to a loopback bind address.
func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
