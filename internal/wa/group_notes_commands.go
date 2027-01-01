package wa

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tools"
	"zenith-tui/internal/tui"
)

// handleGroupNotesCommand handles admin commands /notes and /resetnotes in
// group chats. It reports whether the message was consumed as a command.
func (client *Client) handleGroupNotesCommand(requestContext context.Context, info types.MessageInfo, event *events.Message) bool {
	if !info.IsGroup || event.Message == nil {
		return false
	}
	cmd := strings.TrimSpace(strings.ToLower(extractText(event.Message)))
	if cmd != "/notes" && cmd != "/resetnotes" {
		return false
	}
	phone := client.resolveSenderPhone(requestContext, info)
	role := client.senderGroupRole(requestContext, info, phone)
	if role != "admin" && role != "superadmin" {
		client.replyGroupNotesCommand(requestContext, info, event, "Only group admins/superadmins can use "+cmd+".")
		return true
	}
	store := client.groupNotesStore(info.Chat)
	if cmd == "/notes" {
		notes, err := store.Load(requestContext)
		if err != nil {
			client.replyGroupNotesCommand(requestContext, info, event, "Failed to read group notes: "+err.Error())
			return true
		}
		if strings.TrimSpace(notes) == "" {
			client.replyGroupNotesCommand(requestContext, info, event, "No group notes yet.")
			return true
		}
		client.replyGroupNotesCommand(requestContext, info, event, "Group notes:\n\n"+notes)
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group notes viewed for %s", info.Chat.String()), At: time.Now()})
		return true
	}
	actor := tools.GroupNotesActor{Name: info.PushName, Number: phone, Role: role}
	if actor.Name == "" {
		actor.Name = phone
	}
	notesContext := tools.WithGroupNotesActor(requestContext, actor)
	if err := store.Clear(notesContext); err != nil {
		client.replyGroupNotesCommand(requestContext, info, event, "Failed to reset group notes: "+err.Error())
		return true
	}
	client.replyGroupNotesCommand(requestContext, info, event, "Group notes cleared.")
	client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group notes cleared for %s", info.Chat.String()), At: time.Now()})
	return true
}

// replyGroupNotesCommand sends a direct command reply and emits it to the TUI
// chat monitor.
func (client *Client) replyGroupNotesCommand(requestContext context.Context, info types.MessageInfo, event *events.Message, message string) {
	display := info.PushName
	if display == "" {
		display = info.Chat.String()
	}
	if err := client.sendReply(requestContext, info.Chat, message, string(info.ID), info.Sender.ToNonAD(), event.Message); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("group notes reply: %v", err), At: time.Now()})
		return
	}
	client.sink.Emit(tui.ChatEvent{User: display, Role: "assistant", Content: message, Timestamp: time.Now()})
}
