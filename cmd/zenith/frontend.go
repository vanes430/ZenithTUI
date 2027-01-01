package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"zenith-tui/internal/config"
	"zenith-tui/internal/ipc"
	"zenith-tui/internal/tui"
)

// runTUI is standalone frontend mode: attach to a running server when present
// (otherwise open the panel with the Start Server button available).
func runTUI(configPath, socketPath string) (int, error) {
	appConfig, err := config.Load(configPath)
	if err != nil {
		return 1, err
	}
	events := tui.NewEventChannel(1024)
	controller := newBackendController(configPath, socketPath, events)
	if client, err := dialBackendWithRetry(socketPath, events, 300*time.Millisecond, nil); err == nil {
		controller.attach(client, nil, nil)
	}
	action, err := runTUIWithController(appConfig, configPath, controller, events)
	if err != nil {
		controller.closePanel()
		return 1, err
	}
	if action == tui.ExitRestart {
		_ = controller.stopServer()
		return 42, nil
	}
	// Closing the panel leaves any background server running.
	controller.closePanel()
	return 0, nil
}

// runAttach is attach mode (like `opencode attach`): the panel connects to
// an already running HTTP server started with -mode serve and never spawns
// or stops it. Closing the panel leaves the server running.
func runAttach(configPath, serverURL, username, password string) (int, error) {
	appConfig, err := config.Load(configPath)
	if err != nil {
		return 1, err
	}
	events := tui.NewEventChannel(1024)
	controller := newBackendController(configPath, "", events)
	controller.external = true
	client, err := ipc.DialHTTP(serverURL, events, username, password)
	if err != nil {
		return 1, err
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
		pingErr := client.Ping(ctx)
		cancel()
		if pingErr == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = client.Close()
			return 1, fmt.Errorf("attach %s: %w (start the server with -mode serve first)", serverURL, pingErr)
		}
		time.Sleep(100 * time.Millisecond)
	}
	controller.attach(client, nil, nil)
	action, err := runTUIWithController(appConfig, configPath, controller, events)
	if err != nil {
		controller.closePanel()
		return 1, err
	}
	if action == tui.ExitRestart {
		// The server is external: restart only reopens this panel.
		controller.closePanel()
		return 42, nil
	}
	controller.closePanel()
	return 0, nil
}

// runTUIWithController builds and runs the TUI frontend wired to controller.
func runTUIWithController(appConfig *config.Config, configPath string, controller *backendController, events tui.EventChannel) (tui.ExitAction, error) {
	model := tui.NewModel(events, appConfig.TUI.MaxLogs)
	model.SetServerRunning(controller.HasClient())
	model.SetConfigPath(configPath)
	model.SetPromptsDir(filepath.Dir(appConfig.Prompt.SystemFile))
	model.SetQRSize(appConfig.WhatsApp.QRSize)
	wireFrontendHandlers(&model, controller, events)

	program := tea.NewProgram(model)
	finalModel, runErr := program.Run()
	if runErr != nil {
		return tui.ExitQuit, fmt.Errorf("tui: %w", runErr)
	}
	action := tui.ExitQuit
	if typedModel, ok := finalModel.(tui.Model); ok {
		action = typedModel.ExitAction()
	}
	return action, nil
}

// wireFrontendHandlers connects the TUI callbacks to backend RPC methods and
// local config/prompt/notes file handlers.
func wireFrontendHandlers(model *tui.Model, controller *backendController, events tui.EventChannel) {
	runAsync := func(method string, timeout time.Duration) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			if err := controller.Call(ctx, method, nil, nil); err != nil {
				events.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("%s: %v", method, err), At: time.Now()})
			}
		}()
	}
	model.SetReconnectHandler(func() { runAsync("reconnect", 15*time.Second) })
	model.SetDisconnectHandler(func() { runAsync("disconnect", 15*time.Second) })
	model.SetServerHandlers(controller.startServer, controller.stopServer)

	model.SetSessionsHandler(func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var result textResult
		if err := controller.Call(ctx, "sessions", nil, &result); err != nil {
			return "", err
		}
		return result.Out, nil
	})
	model.SetResetHandler(func(target string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var result textResult
		if err := controller.Call(ctx, "reset", resetParams{Target: target}, &result); err != nil {
			return "", err
		}
		return result.Out, nil
	})
	model.SetCompactHandler(func(target string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var result textResult
		if err := controller.Call(ctx, "compact", compactParams{Target: target}, &result); err != nil {
			return "", err
		}
		return result.Out, nil
	})
	model.SetResetMetricsHandler(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return controller.Call(ctx, "reset_metrics", nil, nil)
	})
	model.SetManageDataHandler(func() ([]tui.ManageUserItem, []tui.ManageGroupItem, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var result manageDataResult
		if err := controller.Call(ctx, "manage_data", nil, &result); err != nil {
			return nil, nil, err
		}
		return result.Users, result.Groups, nil
	})
	model.SetToggleGroupHandler(func(jid string) (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var result toggleGroupResult
		if err := controller.Call(ctx, "toggle_group", toggleGroupParams{JID: jid}, &result); err != nil {
			return false, err
		}
		return result.Unlocked, nil
	})
	model.SetManageNotesHandlers(loadGroupNotesForTUI, saveGroupNotesForTUI, clearGroupNotesForTUI)
}
