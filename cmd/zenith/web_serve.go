package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"zenith-tui/internal/config"
	"zenith-tui/internal/ipc"
	"zenith-tui/internal/tools"
	"zenith-tui/internal/tui"
	"zenith-tui/internal/webui"
)

const webMaxRequestBytes = 16 << 20

type webServeState struct {
	configPath string
	socketPath string
	username   string
	password   string
	startTime  time.Time
	events     tui.EventChannel

	mu         sync.Mutex
	client     *ipc.Client
	spawned    *exec.Cmd
	waitDone   chan struct{}
	shutdownCh chan struct{}
	closeOnce  sync.Once
}

type ipcWireEvent struct {
	Event *ipc.Event `json:"event,omitempty"`
}

// runWebServe ensures the detached background zenith server is running, exposes
// the HTTP API + SSE stream + embedded Web UI, and cleanly shuts down only the
// HTTP server on Ctrl+C / SIGTERM so the bot backend stays alive.
func runWebServe(configPath, socketPath, host string, port int, username, password string) error {
	if username == "" {
		username = "zenith"
	}

	events := tui.NewEventChannel(64)
	state := &webServeState{
		configPath: configPath,
		socketPath: socketPath,
		username:   username,
		password:   password,
		startTime:  time.Now(),
		events:     events,
		shutdownCh: make(chan struct{}),
	}

	if err := state.ensureConnected(); err != nil {
		return fmt.Errorf("web serve: start/attach backend: %w", err)
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		state.closeClientOnly()
		return fmt.Errorf("web serve: listen %s: %w", addr, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/info", state.handleInfo)
	mux.HandleFunc("POST /api/rpc/{method}", state.handleRPC)
	mux.HandleFunc("GET /event", state.handleEvents)
	mux.HandleFunc("GET /api/sysstats", state.handleSysStats)
	mux.HandleFunc("GET /api/config", state.handleGetConfig)
	mux.HandleFunc("POST /api/config", state.handleSaveConfig)
	mux.HandleFunc("GET /api/prompts", state.handleListPrompts)
	mux.HandleFunc("GET /api/prompts/{name}", state.handleGetPrompt)
	mux.HandleFunc("POST /api/prompts/{name}", state.handleSavePrompt)
	mux.HandleFunc("GET /api/group-notes/{jid}", state.handleGetGroupNotes)
	mux.HandleFunc("POST /api/group-notes/{jid}", state.handleSaveGroupNotes)
	mux.HandleFunc("DELETE /api/group-notes/{jid}", state.handleDeleteGroupNotes)
	mux.HandleFunc("POST /api/airaw/export", state.handleExportAIRaw)
	mux.HandleFunc("POST /api/server/start", state.handleServerStart)
	mux.HandleFunc("POST /api/server/stop", state.handleServerStop)
	mux.Handle("/", webui.Handler())

	httpServer := &http.Server{
		Handler:           state.withCORSAndAuth(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	publicIP := fetchPublicIP(ctx)
	printWebServeBanner(host, port, socketPath, username, password, publicIP)

	select {
	case err := <-serveErr:
		state.closeClientOnly()
		if err != nil {
			return fmt.Errorf("web serve: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	fmt.Println()
	state.signalShutdown()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	state.closeClientOnly()
	fmt.Println("Web server stopped. Background zenith server is still running.")
	return nil
}

func (s *webServeState) signalShutdown() {
	s.closeOnce.Do(func() {
		close(s.shutdownCh)
	})
}

func (s *webServeState) ensureConnected() error {
	s.mu.Lock()
	existing := s.client
	s.mu.Unlock()
	if existing != nil && pingBackend(existing) == nil {
		return nil
	}
	client, cmd, waitDone, err := ensureBackend(s.configPath, s.socketPath, s.events)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.client
	s.client = client
	s.spawned = cmd
	s.waitDone = waitDone
	s.mu.Unlock()
	if old != nil && old != client {
		_ = old.Close()
	}
	return nil
}

func (s *webServeState) getClient() (*ipc.Client, error) {
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client != nil {
		return client, nil
	}
	reconnected, err := ipc.Dial(s.socketPath, s.events)
	if err != nil {
		return nil, errors.New("background server is not running")
	}
	s.mu.Lock()
	if s.client == nil {
		s.client = reconnected
		client = reconnected
		s.mu.Unlock()
		return client, nil
	}
	client = s.client
	s.mu.Unlock()
	_ = reconnected.Close()
	return client, nil
}

func (s *webServeState) clearClient(target *ipc.Client) {
	s.mu.Lock()
	if s.client == target {
		s.client = nil
		s.spawned = nil
		s.waitDone = nil
	}
	s.mu.Unlock()
	if target != nil {
		_ = target.Close()
	}
}

func (s *webServeState) stopBackend() error {
	s.mu.Lock()
	client := s.client
	cmd := s.spawned
	waitDone := s.waitDone
	s.client = nil
	s.spawned = nil
	s.waitDone = nil
	s.mu.Unlock()

	if client == nil {
		dialed, err := ipc.Dial(s.socketPath, s.events)
		if err != nil {
			return nil
		}
		client = dialed
	}
	shutdownBackend(client, s.socketPath, cmd, waitDone)
	return nil
}

// closeClientOnly disconnects the local IPC socket without stopping the
// detached background server.
func (s *webServeState) closeClientOnly() {
	s.mu.Lock()
	client := s.client
	s.client = nil
	s.spawned = nil
	s.waitDone = nil
	s.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
}

func (s *webServeState) withCORSAndAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if s.password != "" {
			user, pass, ok := r.BasicAuth()
			if !ok || user != s.username ||
				subtle.ConstantTimeCompare([]byte(pass), []byte(s.password)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="zenith"`)
				writeWebJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *webServeState) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeWebJSON(w, http.StatusOK, map[string]string{
		"server":      "zenith",
		"status":      "ok",
		"transport":   "web",
		"config_path": s.configPath,
		"socket_path": s.socketPath,
	})
}

func (s *webServeState) handleRPC(w http.ResponseWriter, r *http.Request) {
	method := r.PathValue("method")
	body, err := io.ReadAll(io.LimitReader(r.Body, webMaxRequestBytes))
	if err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var params any
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 {
		params = json.RawMessage(trimmed)
	}

	timeout := 30 * time.Second
	switch method {
	case "compact":
		timeout = 10 * time.Minute
	case "manage_data":
		timeout = 60 * time.Second
	}

	callOnce := func() (json.RawMessage, *ipc.Client, error) {
		client, err := s.getClient()
		if err != nil {
			return nil, nil, err
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		var rawResult json.RawMessage
		if err := client.Call(ctx, method, params, &rawResult); err != nil {
			return nil, client, err
		}
		return rawResult, client, nil
	}

	rawResult, client, err := callOnce()
	if err != nil && strings.Contains(err.Error(), "ipc: backend connection closed") {
		s.clearClient(client)
		rawResult, _, err = callOnce()
	}
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if len(rawResult) == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("null"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(rawResult)
}

func (s *webServeState) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	conn, err := net.DialTimeout("unix", s.socketPath, 2*time.Second)
	if err != nil {
		writeWebJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "background server is not running"})
		return
	}
	defer conn.Close()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-r.Context().Done():
			_ = conn.Close()
		case <-s.shutdownCh:
			_ = conn.Close()
		case <-done:
		}
	}()

	eventCh := make(chan []byte, 512)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		decoder := json.NewDecoder(conn)
		for {
			var frame ipcWireEvent
			if err := decoder.Decode(&frame); err != nil {
				return
			}
			if frame.Event == nil {
				continue
			}
			data, err := json.Marshal(frame.Event)
			if err != nil {
				continue
			}
			select {
			case eventCh <- data:
			case <-done:
				return
			}
		}
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCh:
			return
		case <-readDone:
			return
		case data := <-eventCh:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

type webSysStats struct {
	MemUsedMB   int64   `json:"mem_used_mb"`
	MemTotalMB  int64   `json:"mem_total_mb"`
	MemPct      float64 `json:"mem_pct"`
	Load1       float64 `json:"load1"`
	Load5       float64 `json:"load5"`
	Load15      float64 `json:"load15"`
	UptimeSec   int64   `json:"uptime_sec"`
	ProcAllocMB int64   `json:"proc_alloc_mb"`
	ProcSysMB   int64   `json:"proc_sys_mb"`
	ProcPct     float64 `json:"proc_pct"`
	Goroutines  int     `json:"goroutines"`
}

func (s *webServeState) handleSysStats(w http.ResponseWriter, _ *http.Request) {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	stats := webSysStats{
		UptimeSec:   int64(time.Since(s.startTime).Seconds()),
		ProcAllocMB: int64(memStats.Alloc) / (1024 * 1024),
		ProcSysMB:   int64(memStats.Sys) / (1024 * 1024),
		Goroutines:  runtime.NumGoroutine(),
	}

	if file, err := os.Open("/proc/meminfo"); err == nil {
		var totalKB, availKB int64
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "MemTotal:"):
				totalKB = parseProcMemKB(line)
			case strings.HasPrefix(line, "MemAvailable:"):
				availKB = parseProcMemKB(line)
			}
			if totalKB > 0 && availKB > 0 {
				break
			}
		}
		_ = file.Close()
		if totalKB > 0 {
			stats.MemTotalMB = totalKB / 1024
			usedKB := totalKB - availKB
			if usedKB < 0 {
				usedKB = 0
			}
			stats.MemUsedMB = usedKB / 1024
			stats.MemPct = 100 * float64(usedKB) / float64(totalKB)
			stats.ProcPct = 100 * float64(stats.ProcSysMB) / float64(stats.MemTotalMB)
		}
	}

	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				stats.Load1 = v
			}
			if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
				stats.Load5 = v
			}
			if v, err := strconv.ParseFloat(fields[2], 64); err == nil {
				stats.Load15 = v
			}
		}
	}

	writeWebJSON(w, http.StatusOK, stats)
}

func parseProcMemKB(line string) int64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (s *webServeState) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.Load(s.configPath)
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	type configResp struct {
		Path string `json:"path"`
		*config.Config
	}
	writeWebJSON(w, http.StatusOK, configResp{Path: s.configPath, Config: cfg})
}

func (s *webServeState) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	if err := json.NewDecoder(io.LimitReader(r.Body, webMaxRequestBytes)).Decode(&cfg); err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.Save(s.configPath, &cfg); err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *webServeState) promptsDir() (string, error) {
	cfg, err := config.Load(s.configPath)
	if err != nil {
		return "", err
	}
	return filepath.Dir(cfg.Prompt.SystemFile), nil
}

func resolvePromptPath(dir, name string) (string, error) {
	if name == "" || name == "." || name == ".." {
		return "", errors.New("invalid prompt filename")
	}
	if strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return "", errors.New("invalid prompt filename")
	}
	if !strings.HasSuffix(name, ".md") {
		return "", errors.New("prompt filename must end in .md")
	}
	cleanDir := filepath.Clean(dir)
	target := filepath.Clean(filepath.Join(cleanDir, name))
	if filepath.Dir(target) != cleanDir {
		return "", errors.New("invalid prompt path")
	}
	return target, nil
}

type promptListItem struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (s *webServeState) handleListPrompts(w http.ResponseWriter, _ *http.Request) {
	dir, err := s.promptsDir()
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	items := make([]promptListItem, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, promptListItem{Name: entry.Name(), Size: info.Size()})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})
	writeWebJSON(w, http.StatusOK, items)
}

func (s *webServeState) handleGetPrompt(w http.ResponseWriter, r *http.Request) {
	dir, err := s.promptsDir()
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	name := r.PathValue("name")
	path, err := resolvePromptPath(dir, name)
	if err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			writeWebJSON(w, http.StatusNotFound, map[string]string{"error": "prompt not found"})
			return
		}
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]any{
		"name":    name,
		"content": string(data),
		"size":    len(data),
	})
}

func (s *webServeState) handleSavePrompt(w http.ResponseWriter, r *http.Request) {
	dir, err := s.promptsDir()
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	name := r.PathValue("name")
	path, err := resolvePromptPath(dir, name)
	if err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, webMaxRequestBytes)).Decode(&req); err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := tools.AtomicWriteFile(path, []byte(req.Content), 0o644); err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"size": len(req.Content),
	})
}

func (s *webServeState) handleGetGroupNotes(w http.ResponseWriter, r *http.Request) {
	jid := r.PathValue("jid")
	content, updated, err := loadGroupNotesFile(jid)
	if err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]string{
		"jid":     jid,
		"content": content,
		"updated": updated,
	})
}

func (s *webServeState) handleSaveGroupNotes(w http.ResponseWriter, r *http.Request) {
	jid := r.PathValue("jid")
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, webMaxRequestBytes)).Decode(&req); err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := saveGroupNotesFile(jid, req.Content, "Web"); err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *webServeState) handleDeleteGroupNotes(w http.ResponseWriter, r *http.Request) {
	jid := r.PathValue("jid")
	if err := clearGroupNotesFile(jid, "Web"); err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *webServeState) handleExportAIRaw(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Direction string `json:"direction"`
		Payload   string `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, webMaxRequestBytes)).Decode(&req); err != nil {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	dir := strings.ToLower(strings.TrimSpace(req.Direction))
	if dir != "req" && dir != "res" {
		writeWebJSON(w, http.StatusBadRequest, map[string]string{"error": "direction must be REQ or RES"})
		return
	}
	exportDir := filepath.Join("data", "exports")
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	filename := fmt.Sprintf("ai_raw_%s_%s.json", time.Now().Format("20060102_150405"), dir)
	exportPath := filepath.Join(exportDir, filename)
	if err := tools.AtomicWriteFile(exportPath, []byte(req.Payload), 0o644); err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]string{"path": exportPath})
}

func (s *webServeState) handleServerStart(w http.ResponseWriter, _ *http.Request) {
	if err := s.ensureConnected(); err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]bool{"running": true})
}

func (s *webServeState) handleServerStop(w http.ResponseWriter, _ *http.Request) {
	if err := s.stopBackend(); err != nil {
		writeWebJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeWebJSON(w, http.StatusOK, map[string]bool{"running": false})
}

func writeWebJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fetchPublicIP(parent context.Context) string {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()

	if out, err := exec.CommandContext(ctx, "curl", "-s", "--max-time", "4", "https://ifconfig.me").Output(); err == nil {
		ip := strings.TrimSpace(string(out))
		if net.ParseIP(ip) != nil {
			return ip
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ifconfig.me/ip", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "curl/8.0")
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	ip := strings.TrimSpace(string(body))
	if net.ParseIP(ip) != nil {
		return ip
	}
	return ""
}

func printWebServeBanner(host string, port int, socketPath, username, password, publicIP string) {
	publicURL := "(unavailable)"
	if publicIP != "" {
		publicURL = fmt.Sprintf("http://%s:%d", publicIP, port)
	}
	authStatus := "disabled (no -password set)"
	if password != "" {
		authStatus = fmt.Sprintf("Basic Auth enabled (user: %s)", username)
	}

	fmt.Println()
	fmt.Println("╔══════════════════════════════════════════════════════════════════╗")
	fmt.Println("║                     Zenith Web UI Server                         ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════════╣")
	fmt.Printf("║  Local URL:         http://127.0.0.1:%-28d║\n", port)
	fmt.Printf("║  Network/Bind:      http://%-38s║\n", net.JoinHostPort(host, strconv.Itoa(port)))
	fmt.Printf("║  Public URL:        %-45s║\n", publicURL)
	fmt.Printf("║  Background Server: running (socket: %-28s║\n", socketPath+")")
	fmt.Printf("║  Auth:              %-45s║\n", authStatus)
	fmt.Println("╠══════════════════════════════════════════════════════════════════╣")
	fmt.Println("║  Press Ctrl+C to stop web server                                 ║")
	fmt.Println("║  (background bot server will keep running)                       ║")
	fmt.Println("╚══════════════════════════════════════════════════════════════════╝")
	fmt.Println()
}
