package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/config"
	"zenith-tui/internal/history"
	"zenith-tui/internal/ipc"
	"zenith-tui/internal/logfile"
	"zenith-tui/internal/prompt"
	"zenith-tui/internal/tools/media"
	"zenith-tui/internal/tools/web"
	"zenith-tui/internal/tui"
	"zenith-tui/internal/wa"
)

// runServer is the background process: WhatsApp, AI, history, and RPC server.
// Its stdout/stderr are redirected to the .log file by the supervisor so no
// stray library output can corrupt the TUI frontend. When httpAddr is set
// (-mode serve) the same RPC handler and event stream are also exposed over
// HTTP for attach-mode panels.
func runServer(configPath, socketPath, httpAddr, httpUsername, httpPassword string) error {
	appConfig, err := config.Load(configPath)
	if err != nil {
		return err
	}
	systemPrompt, err := prompt.LoadSystem(appConfig.Prompt.SystemFile)
	if err != nil {
		return err
	}
	fileLog, err := logfile.Open(logfile.DefaultPath)
	if err != nil {
		return err
	}
	defer fileLog.Close()

	historyStore := history.NewStore(appConfig.History.Dir, appConfig.History.MaxMessages)
	aiClient, err := buildAIClient(appConfig, systemPrompt)
	if err != nil {
		return err
	}
	events := tui.NewEventChannel(1024)

	requestContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverContext, cancelServer := context.WithCancel(requestContext)
	defer cancelServer()

	waClient, err := wa.NewClient(serverContext, appConfig.WhatsApp.DBPath, appConfig.WhatsApp.DebounceMS, aiClient, historyStore, events, fileLog)
	if err != nil {
		return err
	}
	defer func() {
		if err := waClient.Close(); err != nil {
			fileLog.WriteLine("warn", fmt.Sprintf("close whatsapp: %v", err), time.Now())
		}
	}()
	if err := configureWAClient(waClient, aiClient, appConfig, promptDir(appConfig)); err != nil {
		return err
	}
	emitStartupEvents(events, appConfig, aiClient)

	service := &backendService{
		waClient:     waClient,
		historyStore: historyStore,
		aiClient:     aiClient,
		cancel:       cancelServer,
	}
	hub, err := ipc.Serve(serverContext, socketPath, service.handleRPC)
	if err != nil {
		return err
	}
	defer hub.Close()

	var httpServer *ipc.HTTPServer
	if httpAddr != "" {
		httpServer, err = ipc.ServeHTTP(serverContext, httpAddr, httpUsername, httpPassword, service.handleRPC)
		if err != nil {
			return err
		}
		defer httpServer.Close()
		fmt.Printf("zenith server listening on http://%s (unix %s)\n", httpServer.Addr(), socketPath)
	}
	publish := func(event ipc.Event) {
		hub.Publish(event)
		if httpServer != nil {
			httpServer.Publish(event)
		}
	}
	go pumpBackendEvents(serverContext, events, fileLog, publish)

	waErr := make(chan error, 1)
	go func() { waErr <- waClient.Run(serverContext) }()
	select {
	case <-serverContext.Done():
		select {
		case err := <-waErr:
			if err != nil {
				return fmt.Errorf("whatsapp: %w", err)
			}
		case <-time.After(3 * time.Second):
			return fmt.Errorf("whatsapp shutdown timed out (see %s)", logfile.DefaultPath)
		}
	case err := <-waErr:
		if err != nil {
			return fmt.Errorf("whatsapp: %w", err)
		}
	}
	return nil
}

// promptDir returns the directory containing the prompt markdown files.
func promptDir(appConfig *config.Config) string {
	return filepath.Dir(appConfig.Prompt.SystemFile)
}

// buildAIClient creates the AI client and loads/registers its prompts and
// web tools.
func buildAIClient(appConfig *config.Config, systemPrompt string) (*ai.Client, error) {
	apiKey := appConfig.OpenAI.APIKey
	baseURL := appConfig.OpenAI.BaseURL
	modelName := appConfig.OpenAI.Model
	reasoningEffort := appConfig.OpenAI.ReasoningEffort
	if appConfig.CommandCode.Enabled {
		apiKey = appConfig.CommandCode.APIKey
		baseURL = appConfig.CommandCode.BaseURL
		modelName, reasoningEffort, _ = selectCommandCodeModel(appConfig.CommandCode, time.Now())
	}
	aiClient := ai.NewClient(apiKey, baseURL, modelName, systemPrompt, appConfig.OpenAI.PromptCacheKeyPrefix, appConfig.OpenAI.MaxTokens, reasoningEffort)
	aiClient.SetMaxReplyTokens(appConfig.OpenAI.MaxReplyTokens)
	promptsDir := promptDir(appConfig)
	compactPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "compact.md"))
	if err != nil {
		return nil, err
	}
	searchCleanerPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "search_cleaner.md"))
	if err != nil {
		return nil, err
	}
	fetchCleanerPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "fetch_cleaner.md"))
	if err != nil {
		return nil, err
	}
	hotSystem := prompt.NewHotPrompt(appConfig.Prompt.SystemFile, systemPrompt)
	hotCompact := prompt.NewHotPrompt(filepath.Join(promptsDir, "compact.md"), compactPrompt)
	hotSearchCleaner := prompt.NewHotPrompt(filepath.Join(promptsDir, "search_cleaner.md"), searchCleanerPrompt)
	hotFetchCleaner := prompt.NewHotPrompt(filepath.Join(promptsDir, "fetch_cleaner.md"), fetchCleanerPrompt)
	aiClient.SetSystemPromptGetter(hotSystem.Get)
	aiClient.SetMiniPrompts(compactPrompt, searchCleanerPrompt, fetchCleanerPrompt)
	aiClient.SetMiniPromptGetters(hotCompact.Get, hotSearchCleaner.Get, hotFetchCleaner.Get)
	aiClient.RegisterTool(web.NewBrowserSearchTool(appConfig.Tinyfish.APIKey, aiClient.SummarizeSearch))
	if appConfig.Tinyfish.APIKey != "" {
		aiClient.RegisterTool(web.NewBrowserFetchTool(appConfig.Tinyfish.APIKey, aiClient.SummarizeFetch))
	}
	return aiClient, nil
}

// emitStartupEvents queues the startup log lines the old single-process main
// emitted before the TUI opened.
func emitStartupEvents(events tui.EventChannel, appConfig *config.Config, aiClient *ai.Client) {
	if appConfig.CommandCode.Enabled {
		modelName, reasoningEffort, window := selectCommandCodeModel(appConfig.CommandCode, time.Now())
		events.Emit(tui.LogEvent{
			Level:   "info",
			Message: fmt.Sprintf("command_code: %s mode -> model=%s effort=%s", window, modelName, reasoningEffort),
			At:      time.Now(),
		})
	}
	toolNames := aiClient.ToolNames()
	now := time.Now()
	events.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("registered tools (%d):", len(toolNames)), At: now})
	for _, name := range toolNames {
		events.Emit(tui.LogEvent{Level: "ai", Message: "✓ " + name, At: now})
	}
}

// configureWAClient wires whitelist, compaction, sandbox, media, and tools.
func configureWAClient(waClient *wa.Client, aiClient *ai.Client, appConfig *config.Config, promptsDir string) error {
	if err := waClient.SetWhitelistPath("data/whitelist.json"); err != nil {
		return err
	}
	waClient.SetCompaction(appConfig.History.CompactThresholdTokens, appConfig.History.CompactKeepTokens)
	waClient.SetMaxReplyTokens(appConfig.OpenAI.MaxReplyTokens)
	waClient.SetSandboxLimits(appConfig.Sandbox.MaxMB, appConfig.Sandbox.TempTTLHours)
	if appConfig.Media.BaseURL != "" && appConfig.Media.Model != "" {
		mediaPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "media_analyzer.md"))
		if err != nil {
			return err
		}
		mediaClient := ai.NewMediaClient(appConfig.Media.APIKey, appConfig.Media.BaseURL, appConfig.Media.Model, mediaPrompt)
		hotMedia := prompt.NewHotPrompt(filepath.Join(promptsDir, "media_analyzer.md"), mediaPrompt)
		mediaClient.SetSystemPromptGetter(hotMedia.Get)
		waClient.SetMediaClient(mediaClient)
		aiClient.RegisterTool(media.NewImageVisionTool(mediaClient.AnalyzeImage))
	}
	return nil
}

// pumpBackendEvents records every event in the .log file and forwards it to
// connected TUI clients over every active transport.
func pumpBackendEvents(ctx context.Context, events tui.EventChannel, fileLog *logfile.Writer, publish func(ipc.Event)) {
	for {
		select {
		case event := <-events:
			logBackendEvent(fileLog, event)
			if wireEvent, ok := ipc.FromTUI(event); ok {
				publish(wireEvent)
			}
		case <-ctx.Done():
			return
		}
	}
}

// logBackendEvent writes the backend's log/chat/status events to the .log file.
func logBackendEvent(fileLog *logfile.Writer, event tui.Event) {
	switch typedEvent := event.(type) {
	case tui.LogEvent:
		fileLog.WriteLine(typedEvent.Level, typedEvent.Message, typedEvent.At)
	case tui.ChatEvent:
		fileLog.WriteLine(typedEvent.Role, typedEvent.User+": "+typedEvent.Content, typedEvent.Timestamp)
	case tui.StatusEvent:
		fileLog.WriteLine("info", fmt.Sprintf("WhatsApp %s: %s", typedEvent.Status.String(), typedEvent.Detail), time.Time{})
	}
}
