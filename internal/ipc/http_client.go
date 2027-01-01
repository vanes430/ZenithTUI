package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"zenith-tui/internal/tui"
)

const httpMaxResponseBytes = 64 << 20

// HTTPClient is the attach-mode transport: RPC over POST /api/rpc/{method}
// plus a reconnecting SSE subscription to /event, mirroring how an OpenCode
// TUI attaches to a running `serve` backend.
type HTTPClient struct {
	baseURL  string
	client   *http.Client
	username string
	password string
	events   tui.EventChannel

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// DialHTTP connects to a Zenith HTTP server (see ServeHTTP) and starts
// forwarding its event stream into events.
func DialHTTP(serverURL string, events tui.EventChannel, username, password string) (*HTTPClient, error) {
	normalized := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	parsed, err := url.Parse(normalized)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("ipc: invalid server URL %q (want http://host:port)", serverURL)
	}
	ctx, cancel := context.WithCancel(context.Background())
	client := &HTTPClient{
		baseURL:  normalized,
		client:   &http.Client{},
		username: username,
		password: password,
		events:   events,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
	}
	go client.eventLoop()
	return client, nil
}

// Call performs one RPC request against /api/rpc/{method}.
func (client *HTTPClient) Call(ctx context.Context, method string, params any, result any) error {
	var body io.Reader
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("ipc: encode %s params: %w", method, err)
		}
		body = strings.NewReader(string(data))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.baseURL+"/api/rpc/"+method, body)
	if err != nil {
		return fmt.Errorf("ipc: build %s request: %w", method, err)
	}
	request.Header.Set("Content-Type", "application/json")
	client.setAuth(request)
	response, err := client.client.Do(request)
	if err != nil {
		return fmt.Errorf("ipc: call %s: %w", method, err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, httpMaxResponseBytes))
	if err != nil {
		return fmt.Errorf("ipc: read %s response: %w", method, err)
	}
	if response.StatusCode != http.StatusOK {
		var errorBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &errorBody)
		if errorBody.Error != "" {
			return fmt.Errorf("ipc: %s: %s", method, errorBody.Error)
		}
		return fmt.Errorf("ipc: %s: HTTP %d: %s", method, response.StatusCode, strings.TrimSpace(string(data)))
	}
	if result == nil || len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("ipc: decode %s result: %w", method, err)
	}
	return nil
}

// Ping verifies the HTTP server answers RPC ping.
func (client *HTTPClient) Ping(ctx context.Context) error {
	return client.Call(ctx, "ping", nil, nil)
}

// Close stops the event stream and releases the client.
func (client *HTTPClient) Close() error {
	client.once.Do(func() {
		client.cancel()
		close(client.done)
	})
	return nil
}

// eventLoop subscribes to the SSE stream, reconnecting until Close.
func (client *HTTPClient) eventLoop() {
	for {
		select {
		case <-client.done:
			return
		default:
		}
		if err := client.streamEvents(); err != nil {
			select {
			case <-client.done:
				return
			case <-time.After(time.Second):
			}
			continue
		}
		return
	}
}

func (client *HTTPClient) streamEvents() error {
	request, err := http.NewRequestWithContext(client.ctx, http.MethodGet, client.baseURL+"/event", nil)
	if err != nil {
		return err
	}
	client.setAuth(request)
	response, err := client.client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("ipc: event stream HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(data)))
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 10<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event Event
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event); err != nil {
			continue
		}
		if tuiEvent, ok := event.ToTUI(); ok {
			client.events.Emit(tuiEvent)
		}
	}
	return scanner.Err()
}

func (client *HTTPClient) setAuth(request *http.Request) {
	if client.password != "" {
		username := client.username
		if username == "" {
			username = "zenith"
		}
		request.SetBasicAuth(username, client.password)
	}
}
