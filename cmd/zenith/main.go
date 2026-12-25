// zenith-tui: WhatsApp AI bot with a Bubble Tea v2 monitoring dashboard.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/config"
	"zenith-tui/internal/history"
	"zenith-tui/internal/prompt"
	"zenith-tui/internal/tools/media"
	"zenith-tui/internal/tools/web"
	"zenith-tui/internal/tui"
	"zenith-tui/internal/wa"
)

func main() {
	configPath := flag.String("config", "config.conf", "path to HOCON config file")
	flag.Parse()

	if err := run(*configPath); err != nil {
		fmt.Fprintf(os.Stderr, "zenith-tui: %v\n", err)
		os.Exit(1)
	}
}

// loadOptionalPrompt loads a mini-agent prompt file, returning an empty string
// when the file does not exist so the built-in default prompt is used.
func loadOptionalPrompt(path string) (string, error) {
	p, err := prompt.LoadSystem(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return p, nil
}

// isDeepSeekPeakTime reports whether t falls in the DeepSeek peak window.
// Peak: 00:30-16:30 UTC (07:30-23:30 WIB); Off-peak: 16:30-00:30 UTC
// (23:30-07:30 WIB).
func isDeepSeekPeakTime(t time.Time) bool {
	u := t.UTC()
	mins := u.Hour()*60 + u.Minute()
	return mins >= 30 && mins < 16*60+30
}

// selectCommandCodeModel picks the model for the current peak/off-peak
// window, falling back to appConfig.Model when the window-specific model is unset.
func selectCommandCodeModel(appConfig config.CommandCode, now time.Time) (model, reasoningEffort, window string) {
	if isDeepSeekPeakTime(now) {
		model = appConfig.ModelPeakTime
		window = "peak"
	} else {
		model = appConfig.ModelOffPeak
		window = "off-peak"
	}
	if model == "" {
		model = appConfig.Model
	}
	reasoningEffort = appConfig.ReasoningEffort
	if reasoningEffort == "off" && strings.Contains(strings.ToLower(model), "muse-ember") {
		// meta/muse-ember-1.1 rejects reasoning_effort "off" with HTTP 400.
		reasoningEffort = "low"
	}
	return model, reasoningEffort, window
}

func run(configPath string) error {
	appConfig, err := config.Load(configPath)
	if err != nil {
		return err
	}

	systemPrompt, err := prompt.LoadSystem(appConfig.Prompt.SystemFile)
	if err != nil {
		return err
	}

	historyStore := history.NewStore(appConfig.History.Dir, appConfig.History.MaxMessages)

	apiKey := appConfig.OpenAI.APIKey
	baseURL := appConfig.OpenAI.BaseURL
	modelName := appConfig.OpenAI.Model
	reasoningEffort := appConfig.OpenAI.ReasoningEffort
	var commandCodeWindow string
	if appConfig.CommandCode.Enabled {
		apiKey = appConfig.CommandCode.APIKey
		baseURL = appConfig.CommandCode.BaseURL
		modelName, reasoningEffort, commandCodeWindow = selectCommandCodeModel(appConfig.CommandCode, time.Now())
	}

	events := tui.NewEventChannel(256)
	if appConfig.CommandCode.Enabled {
		events.Emit(tui.LogEvent{
			Level:   "info",
			Message: fmt.Sprintf("command_code: %s mode -> model=%s effort=%s", commandCodeWindow, modelName, reasoningEffort),
			At:      time.Now(),
		})
	}
	aiClient := ai.NewClient(
		apiKey,
		baseURL,
		modelName,
		systemPrompt,
		appConfig.OpenAI.PromptCacheKeyPrefix,
		appConfig.OpenAI.MaxTokens,
		reasoningEffort,
	)
	promptsDir := filepath.Dir(appConfig.Prompt.SystemFile)
	compactPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "compact.md"))
	if err != nil {
		return err
	}
	searchCleanerPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "search_cleaner.md"))
	if err != nil {
		return err
	}
	fetchCleanerPrompt, err := loadOptionalPrompt(filepath.Join(promptsDir, "fetch_cleaner.md"))
	if err != nil {
		return err
	}
	hotSystem := prompt.NewHotPrompt(appConfig.Prompt.SystemFile, systemPrompt)
	hotCompact := prompt.NewHotPrompt(filepath.Join(promptsDir, "compact.md"), compactPrompt)
	hotSearchCleaner := prompt.NewHotPrompt(filepath.Join(promptsDir, "search_cleaner.md"), searchCleanerPrompt)
	hotFetchCleaner := prompt.NewHotPrompt(filepath.Join(promptsDir, "fetch_cleaner.md"), fetchCleanerPrompt)
	aiClient.SetSystemPromptGetter(hotSystem.Get)
	aiClient.SetMiniPrompts(compactPrompt, searchCleanerPrompt, fetchCleanerPrompt)
	aiClient.SetMiniPromptGetters(hotCompact.Get, hotSearchCleaner.Get, hotFetchCleaner.Get)
	if appConfig.Search.URL != "" {
		aiClient.RegisterTool(web.NewBrowserSearchTool(appConfig.Search.URL, appConfig.Search.APIKey, appConfig.Search.Model, aiClient.SummarizeSearch))
	}
	if appConfig.Tinyfish.APIKey != "" {
		aiClient.RegisterTool(web.NewBrowserFetchTool(appConfig.Tinyfish.APIKey, aiClient.SummarizeFetch))
	}

	requestContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	waClient, err := wa.NewClient(requestContext, appConfig.WhatsApp.DBPath, appConfig.WhatsApp.DebounceMS, aiClient, historyStore, events)
	if err != nil {
		return err
	}
	defer func() {
		if err := waClient.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "zenith-tui: close whatsapp: %v\n", err)
		}
	}()
	if err := waClient.SetWhitelistPath("data/whitelist.json"); err != nil {
		return err
	}
	waClient.SetCompaction(appConfig.History.CompactThresholdTokens, appConfig.History.CompactKeepTokens)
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

	toolNames := aiClient.ToolNames()
	now := time.Now()
	events.Emit(tui.LogEvent{
		Level:   "info",
		Message: fmt.Sprintf("registered tools (%d):", len(toolNames)),
		At:      now,
	})
	for _, name := range toolNames {
		events.Emit(tui.LogEvent{
			Level:   "ai",
			Message: "✓ " + name,
			At:      now,
		})
	}

	// WhatsApp client runs in the background; the TUI owns the terminal.
	waErr := make(chan error, 1)
	go func() { waErr <- waClient.Run(requestContext) }()

	model := tui.NewModel(events, appConfig.TUI.MaxLogs)
	model.SetConfigPath(configPath)
	model.SetPromptsDir(promptsDir)
	model.SetQRSize(appConfig.WhatsApp.QRSize)
	model.SetReconnectHandler(waClient.Reconnect)
	model.SetDisconnectHandler(waClient.Disconnect)
	model.SetSessionsHandler(func() (string, error) {
		sessions, err := historyStore.ListSessions()
		if err != nil {
			return "", err
		}
		if len(sessions) == 0 {
			return "no active history sessions", nil
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("active sessions (%d):", len(sessions)))
		for _, s := range sessions {
			b.WriteString(fmt.Sprintf("\n%s — %d messages — updated %s", s.UserID, s.Messages, s.UpdatedAt.Format("2006-01-02 15:04:05")))
		}
		return b.String(), nil
	})
	model.SetResetHandler(func(target string) (string, error) {
		if strings.EqualFold(strings.TrimSpace(target), "all") {
			n, err := historyStore.ResetAll()
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("reset all: removed %d session(s)", n), nil
		}
		if err := historyStore.Reset(target); err != nil {
			return "", err
		}
		return fmt.Sprintf("reset %s: history cleared", target), nil
	})
	model.SetCompactHandler(func(target string) (string, error) {
		return waClient.CompactUser(requestContext, target)
	})
	model.SetResetMetricsHandler(waClient.ResetMetrics)
	model.SetManageDataHandler(func() ([]tui.ManageUserItem, []tui.ManageGroupItem, error) {
		sessions, err := historyStore.ListSessions()
		if err != nil {
			return nil, nil, err
		}
		users := make([]tui.ManageUserItem, 0, len(sessions))
		for _, s := range sessions {
			memory, err := historyStore.LoadMemory(s.UserID)
			if err != nil {
				return nil, nil, err
			}
			historyMessages, err := historyStore.Load(s.UserID)
			if err != nil {
				return nil, nil, err
			}
			userMsgs, botMsgs := 0, 0
			for _, m := range historyMessages {
				switch m.Role {
				case "user":
					userMsgs++
				case "assistant":
					botMsgs++
				}
			}
			users = append(users, tui.ManageUserItem{
				UserID:    s.UserID,
				Name:      waClient.UserName(s.UserID),
				Messages:  s.Messages,
				EstTokens: aiClient.EstimateContextTokens(memory, historyMessages),
				HasMemory: strings.TrimSpace(memory) != "",
				UpdatedAt: s.UpdatedAt.Format("2006-01-02 15:04:05"),
				UserMsgs:  userMsgs,
				BotMsgs:   botMsgs,
			})
		}
		groups, err := waClient.ListGroups(requestContext)
		if err != nil {
			return nil, nil, err
		}
		groupItems := make([]tui.ManageGroupItem, 0, len(groups))
		for _, g := range groups {
			groupItems = append(groupItems, tui.ManageGroupItem{
				JID:      g.JID,
				Name:     g.Name,
				Unlocked: g.Unlocked,
			})
		}
		return users, groupItems, nil
	})
	model.SetToggleGroupHandler(waClient.ToggleGroupLock)
	program := tea.NewProgram(model)
	finalModel, runErr := program.Run()
	stop() // cancel WA context on exit

	select {
	case err := <-waErr:
		if err != nil {
			return fmt.Errorf("whatsapp: %w", err)
		}
	case <-time.After(3 * time.Second):
		fmt.Fprintln(os.Stderr, "zenith-tui: whatsapp shutdown timed out")
	}
	if runErr != nil {
		return fmt.Errorf("tui: %w", runErr)
	}

	// Exit-code contract with start.sh: 42 = restart the process.
	if fm, ok := finalModel.(tui.Model); ok && fm.ExitAction() == tui.ExitRestart {
		if err := waClient.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "zenith-tui: close whatsapp: %v\n", err)
		}
		os.Exit(42)
	}
	return nil
}
