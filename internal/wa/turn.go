package wa

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/history"
	"zenith-tui/internal/tools"
	"zenith-tui/internal/tui"
)

var workspaceUnsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeWorkspaceUser maps a user ID to a safe single directory name for the
// per-user file sandbox.
func sanitizeWorkspaceUser(userID string) string {
	name := workspaceUnsafeChars.ReplaceAllString(strings.TrimSpace(userID), "")
	if name == "" || name == "." || name == ".." {
		return "default"
	}
	return name
}

// processUser serializes the AI turn per user via the history store lock:
// append user message → call AI → append assistant reply → send → metrics.
func (client *Client) processUser(requestContext context.Context, userID, displayUser, actorName, actorNumber, actorRole string, replyTo types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) {
	if displayUser == "" {
		displayUser = userID
	}
	var reply string
	var steered []string
	err := client.historyStore.WithUserLock(userID, func() error {
		// One stable provider session ID per conversation (per-user history
		// key), inherited by compaction, Reply, tools, and media calls.
		requestContext = ai.WithSessionID(requestContext, client.ai.CacheKey(userID))
		memory, err := client.historyStore.LoadMemory(userID)
		if err != nil {
			return err
		}
		historyMessages, err := client.historyStore.Load(userID)
		if err != nil {
			return err
		}
		var notesStore *groupNotesStore
		notesStartHash := ""
		if replyTo.Server == types.GroupServer {
			notesStore, notesStartHash, text = client.prepareGroupTurnNotes(requestContext, userID, replyTo, text)
		}
		userMsg := history.Message{Role: "user", Content: text, Timestamp: time.Now().UTC()}
		inMem := append(historyMessages, userMsg)
		est := client.ai.EstimateContextTokens(memory, inMem)
		if client.compactThreshold > 0 && est > client.compactThreshold {
			older, keep := history.SplitForCompaction(historyMessages, client.compactKeep)
			if len(older) > 0 {
				client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("ai: compacting %s (%d estimated tokens > %d)...", userID, est, client.compactThreshold), At: time.Now()})
				func() {
					if client.cli != nil && quotedID != "" {
						if _, err := client.cli.SendMessage(requestContext, replyTo, client.cli.BuildReaction(replyTo, quotedSender, types.MessageID(quotedID), "🔄")); err != nil {
							client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction reaction for %s failed: %v", userID, err), At: time.Now()})
						}
						defer func() {
							if _, err := client.cli.SendMessage(requestContext, replyTo, client.cli.BuildReaction(replyTo, quotedSender, types.MessageID(quotedID), "")); err != nil {
								client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction reaction clear for %s failed: %v", userID, err), At: time.Now()})
							}
						}()
					}
					newMem, cerr := client.ai.Compact(requestContext, memory, older)
					if cerr == nil && strings.TrimSpace(newMem) != "" {
						if err := client.historyStore.SaveMemoryLocked(userID, newMem); err != nil {
							client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction save memory for %s failed: %v", userID, err), At: time.Now()})
						} else if err := client.historyStore.ReplaceLocked(userID, keep); err != nil {
							client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction replace history for %s failed: %v", userID, err), At: time.Now()})
						} else {
							memory = newMem
							inMem = append(keep, userMsg)
							client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("ai: compacted %s: summarized %d turns into memory, kept %d recent turns (~%dk tokens)", userID, len(older), len(keep), client.compactKeep/1000), At: time.Now()})
						}
					} else {
						if cerr == nil {
							cerr = fmt.Errorf("empty memory returned")
						}
						client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction for %s failed: %v", userID, cerr), At: time.Now()})
					}
				}()
			}
		}
		t0 := time.Now()
		stopTyping := client.startTypingPresence(requestContext, replyTo)
		defer stopTyping()
		replyCtx := tools.WithProgressSender(requestContext, func(pctx context.Context, message string) error {
			limit := client.maxProgressTokenLimit()
			if est := ai.EstimateTokens(message); est > limit {
				return fmt.Errorf("progress message too long: estimated ~%d tokens exceeds progress limit %d; resend as one short sentence", est, limit)
			}
			if err := client.sendReply(pctx, replyTo, message, quotedID, quotedSender, quotedMsg); err != nil {
				return err
			}
			client.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: message, Timestamp: time.Now()})
			return nil
		})
		replyCtx = tools.WithToolObserver(replyCtx, func(name, args, result string) {
			client.sink.Emit(tui.LogEvent{Level: "ai", Message: fmt.Sprintf("tool %s(%s) => %s", name, strings.TrimSpace(args), result), At: time.Now()})
		})
		replyCtx = ai.WithRawObserver(replyCtx, func(direction, model, summary, payload string) {
			client.sink.Emit(tui.AIRawEvent{At: time.Now(), User: displayUser, Direction: direction, Model: model, Summary: summary, Payload: payload})
		})
		replyCtx = tools.WithUserWorkspace(replyCtx, filepath.Join("data", "workspaces", sanitizeWorkspaceUser(userID)))
		replyCtx = tools.WithGroupNotesActor(replyCtx, tools.GroupNotesActor{Name: actorName, Number: actorNumber, Role: actorRole})
		if notesStore != nil {
			replyCtx = tools.WithGroupNotesStore(replyCtx, notesStore)
		}
		replyCtx = tools.WithGroupMemberLister(replyCtx, func(lctx context.Context) ([]tools.GroupMember, error) {
			if replyTo.Server != types.GroupServer {
				return nil, fmt.Errorf("list_group_members is only available in group chats")
			}
			if client.cli == nil {
				return nil, fmt.Errorf("whatsapp client unavailable")
			}
			info, err := client.cli.GetGroupInfo(lctx, replyTo)
			if err != nil {
				return nil, fmt.Errorf("get group info: %w", err)
			}
			members := make([]tools.GroupMember, 0, len(info.Participants))
			for _, participant := range info.Participants {
				num := participant.PhoneNumber.User
				if num == "" {
					num = participant.JID.User
				}
				name := ""
				if client.cli.Store != nil && client.cli.Store.Contacts != nil {
					contactJID := participant.JID
					if participant.PhoneNumber.User != "" {
						contactJID = participant.PhoneNumber
					}
					if contact, cerr := client.cli.Store.Contacts.GetContact(lctx, contactJID); cerr == nil && contact.Found {
						switch {
						case contact.FullName != "":
							name = contact.FullName
						case contact.PushName != "":
							name = contact.PushName
						case contact.FirstName != "":
							name = contact.FirstName
						case contact.BusinessName != "":
							name = contact.BusinessName
						}
					}
				}
				members = append(members, tools.GroupMember{
					Number:       num,
					Name:         strings.TrimSpace(name),
					IsAdmin:      participant.IsAdmin,
					IsSuperAdmin: participant.IsSuperAdmin,
				})
			}
			return members, nil
		})
		replyCtx = tools.WithFileSender(replyCtx, func(sctx context.Context, absPath, fileName, caption string) error {
			if client.cli == nil {
				return fmt.Errorf("whatsapp client unavailable")
			}
			data, err := os.ReadFile(absPath)
			if err != nil {
				return fmt.Errorf("read file %s: %w", fileName, err)
			}
			mimeType := mime.TypeByExtension(filepath.Ext(fileName))
			if mimeType == "" {
				mimeType = http.DetectContentType(data)
			}
			uploaded, err := client.cli.Upload(sctx, data, whatsmeow.MediaDocument)
			if err != nil {
				return fmt.Errorf("upload file %s: %w", fileName, err)
			}
			doc := &waE2E.DocumentMessage{
				URL:           &uploaded.URL,
				DirectPath:    &uploaded.DirectPath,
				MediaKey:      uploaded.MediaKey,
				Mimetype:      proto.String(mimeType),
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    &uploaded.FileLength,
				FileName:      proto.String(fileName),
			}
			if caption != "" {
				doc.Caption = proto.String(caption)
			}
			if _, err := client.cli.SendMessage(sctx, replyTo, &waE2E.Message{DocumentMessage: doc}); err != nil {
				return fmt.Errorf("send file %s: %w", fileName, err)
			}
			content := fmt.Sprintf("sent file: %s", fileName)
			if caption != "" {
				content += " - " + caption
			}
			client.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: content, Timestamp: time.Now()})
			return nil
		})
		replyToChat := replyTo
		display := displayUser
		replyCtx = tools.WithReminderSetter(replyCtx, func(sctx context.Context, dueAt time.Time, message string) error {
			return client.addReminder(replyToChat, display, dueAt, message)
		})
		replyCtx = tools.WithReminderLister(replyCtx, func(sctx context.Context) ([]tools.Reminder, error) {
			items := client.listReminders(replyToChat)
			out := make([]tools.Reminder, 0, len(items))
			for _, reminder := range items {
				out = append(out, tools.Reminder{ID: reminder.ID, DueAt: reminder.DueAt, Message: reminder.Message})
			}
			return out, nil
		})
		replyCtx = tools.WithReminderCanceller(replyCtx, func(sctx context.Context, id string) (bool, error) {
			return client.cancelReminder(replyToChat, id)
		})
		replyCtx = tools.WithMediaDownloader(replyCtx, func(dctx context.Context, mediaID string) ([]byte, string, string, string, error) {
			return client.downloadPendingMedia(dctx, userID, mediaID)
		})
		replyCtx = tools.WithSandboxLimits(replyCtx, tools.SandboxLimits{MaxMB: client.sandboxMaxMB(), TempTTLHours: client.sandboxTempTTLHours()})
		isPrivate := replyTo.Server != types.GroupServer
		if isPrivate {
			// Private-chat mid-turn steering: messages arriving while
			// tools run are drained here and handed to the next tool
			// round. They are also collected so they can be appended
			// to history cleanly after the reply. Any leftovers are
			// re-enqueued as a normal turn by processJobWithSlot.
			replyCtx = ai.WithSteerDrainer(replyCtx, func() []string {
				msgs := client.drainSteer(userID)
				steered = append(steered, msgs...)
				return msgs
			})
		}
		res, err := client.ai.Reply(replyCtx, userID, memory, inMem)
		if err != nil {
			return err
		}
		if err := client.historyStore.AppendPairLocked(userID, text, res.Reply); err != nil {
			return err
		}
		// Steered mid-turn user messages were already seen by the model
		// this turn; append them cleanly as their own user turns after
		// the pair so they are never lost from history.
		for _, smsg := range steered {
			if err := client.historyStore.AppendTurnLocked(userID, "user", smsg); err != nil {
				return err
			}
		}
		client.saveGroupTurnNotesSHA(requestContext, userID, notesStore, notesStartHash)
		reply = res.Reply
		client.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: res.Reply, Timestamp: time.Now()})

		client.metricsMu.Lock()
		client.requests++
		client.cachedTokens += res.CachedTokens
		client.promptTokens += res.PromptTokens
		client.completionTokens += res.CompletionTokens
		dur := time.Since(t0)
		client.totalAIDuration += dur
		client.recordTPSSampleLocked(res.CompletionTokens, dur)
		client.metricsDirty = true
		avgTPS := client.rollingAvgTPSLocked()
		reqs, cached, prompt, completion := client.requests, client.cachedTokens, client.promptTokens, client.completionTokens
		client.metricsMu.Unlock()
		client.sink.Emit(tui.CacheMetricsEvent{
			Requests:         reqs,
			CachedTokens:     cached,
			PromptTokens:     prompt,
			CompletionTokens: completion,
			AvgTPS:           avgTPS,
		})
		return nil
	})
	if err != nil {
		client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("ai turn for %s: %v", userID, err)})
		if requestContext.Err() == nil {
			fallbackMsg := "Maaf, sedang ada kendala pada sistem AI kami. Silakan coba lagi ya — jika masih berulang, coba beberapa saat lagi atau hubungi owner."
			if serr := client.sendReply(requestContext, replyTo, fallbackMsg, quotedID, quotedSender, quotedMsg); serr != nil {
				client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("send fallback reply to %s: %v", replyTo, serr), At: time.Now()})
			} else {
				client.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: fallbackMsg, Timestamp: time.Now()})
			}
		}
		return
	}
	if reply == "" {
		return
	}
	if err := client.sendReply(requestContext, replyTo, reply, quotedID, quotedSender, quotedMsg); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("send reply to %s: %v", replyTo, err)})
	}
}
