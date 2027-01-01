package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/history"
	"zenith-tui/internal/tui"
	"zenith-tui/internal/wa"
)

// backendService owns the backend subsystems used to satisfy TUI RPC calls.
type backendService struct {
	waClient     *wa.Client
	historyStore *history.Store
	aiClient     *ai.Client
	cancel       context.CancelFunc
}

// handleRPC dispatches one frontend RPC method.
func (service *backendService) handleRPC(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "ping":
		return textResult{Out: "pong"}, nil
	case "reconnect":
		service.waClient.Reconnect()
		return nil, nil
	case "disconnect":
		service.waClient.Disconnect()
		return nil, nil
	case "sessions":
		out, err := service.sessions()
		return textResult{Out: out}, err
	case "reset":
		var request resetParams
		if err := decodeRPCParams(params, &request); err != nil {
			return nil, err
		}
		out, err := service.reset(request.Target)
		return textResult{Out: out}, err
	case "compact":
		var request compactParams
		if err := decodeRPCParams(params, &request); err != nil {
			return nil, err
		}
		out, err := service.waClient.CompactUser(ctx, request.Target)
		return textResult{Out: out}, err
	case "reset_metrics":
		return nil, service.waClient.ResetMetrics()
	case "manage_data":
		users, groups, err := service.manageData(ctx)
		return manageDataResult{Users: users, Groups: groups}, err
	case "toggle_group":
		var request toggleGroupParams
		if err := decodeRPCParams(params, &request); err != nil {
			return nil, err
		}
		unlocked, err := service.waClient.ToggleGroupLock(request.JID)
		return toggleGroupResult{Unlocked: unlocked}, err
	case "shutdown":
		// Let the RPC response flush before tearing down the server context.
		time.AfterFunc(50*time.Millisecond, service.cancel)
		return nil, nil
	default:
		return nil, fmt.Errorf("ipc: unknown method %q", method)
	}
}

// decodeRPCParams decodes optional JSON params into target.
func decodeRPCParams(params json.RawMessage, target any) error {
	if len(params) == 0 {
		return nil
	}
	if err := json.Unmarshal(params, target); err != nil {
		return fmt.Errorf("ipc: decode params: %w", err)
	}
	return nil
}

// sessions formats the active history sessions for the console command.
func (service *backendService) sessions() (string, error) {
	sessions, err := service.historyStore.ListSessions()
	if err != nil {
		return "", err
	}
	if len(sessions) == 0 {
		return "no active history sessions", nil
	}
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("active sessions (%d):", len(sessions)))
	for _, session := range sessions {
		builder.WriteString(fmt.Sprintf("\n%s — %d messages — updated %s", session.UserID, session.Messages, session.UpdatedAt.Format("2006-01-02 15:04:05")))
	}
	return builder.String(), nil
}

// reset clears one session (or every session for "all").
func (service *backendService) reset(target string) (string, error) {
	if strings.EqualFold(strings.TrimSpace(target), "all") {
		count, err := service.historyStore.ResetAll()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("reset all: removed %d session(s)", count), nil
	}
	if err := service.historyStore.Reset(target); err != nil {
		return "", err
	}
	return fmt.Sprintf("reset %s: history cleared", target), nil
}

// manageData builds the Manage tab's user and group rows.
func (service *backendService) manageData(ctx context.Context) ([]tui.ManageUserItem, []tui.ManageGroupItem, error) {
	sessions, err := service.historyStore.ListSessions()
	if err != nil {
		return nil, nil, err
	}
	users := make([]tui.ManageUserItem, 0, len(sessions))
	for _, session := range sessions {
		memory, err := service.historyStore.LoadMemory(session.UserID)
		if err != nil {
			return nil, nil, err
		}
		historyMessages, err := service.historyStore.Load(session.UserID)
		if err != nil {
			return nil, nil, err
		}
		userMsgs, botMsgs := 0, 0
		for _, message := range historyMessages {
			switch message.Role {
			case "user":
				userMsgs++
			case "assistant":
				botMsgs++
			}
		}
		users = append(users, tui.ManageUserItem{
			UserID:    session.UserID,
			Name:      service.waClient.UserName(session.UserID),
			Messages:  session.Messages,
			EstTokens: service.aiClient.EstimateContextTokens(memory, historyMessages),
			HasMemory: strings.TrimSpace(memory) != "",
			UpdatedAt: session.UpdatedAt.Format("2006-01-02 15:04:05"),
			UserMsgs:  userMsgs,
			BotMsgs:   botMsgs,
		})
	}
	groups, err := service.waClient.ListGroups(ctx)
	if err != nil {
		return nil, nil, err
	}
	groupItems := make([]tui.ManageGroupItem, 0, len(groups))
	for _, group := range groups {
		groupItems = append(groupItems, tui.ManageGroupItem{
			JID:      group.JID,
			Name:     group.Name,
			Unlocked: group.Unlocked,
		})
	}
	attachManageGroupNotes(groupItems)
	return users, groupItems, nil
}
