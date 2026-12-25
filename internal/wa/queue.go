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

// pendingUser accumulates rapid-fire messages for one user during the debounce
// window before they are flushed as a single combined turn.
type pendingUser struct {
	parts        []string
	displayUser  string
	replyTo      types.JID
	quotedID     string
	quotedSender types.JID
	quotedMsg    *waE2E.Message
	timer        *time.Timer
}

// userJob is one queued AI turn for a user.
type userJob struct {
	historyKey   string
	displayUser  string
	replyTo      types.JID
	text         string
	quotedID     string
	quotedSender types.JID
	quotedMsg    *waE2E.Message
}

// userQueue is a user's strict FIFO queue of pending AI jobs and whether a
// drain goroutine is currently running. steer holds mid-turn user messages
// (private chats only) buffered while an AI turn is actively running; they
// are drained into the running turn (see processUser) or, if never drained,
// re-enqueued as a normal next turn so no message is dropped.
type userQueue struct {
	jobs       []userJob
	running    bool
	turnActive bool
	steer      []steerJob
	steerSeq   int64
	steerSeen  int64
}

// steerJob is one mid-turn steered user message buffered for a running
// private-chat AI turn.
type steerJob struct {
	text         string
	displayUser  string
	replyTo      types.JID
	historyKey   string
	quotedID     string
	quotedSender types.JID
	quotedMsg    *waE2E.Message
}

// enqueueDebounced accumulates rapid-fire messages per user and flushes them
// as one combined turn after the debounce window.
func (c *Client) enqueueDebounced(userID, displayUser string, replyTo types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) {
	c.mu.Lock()
	p, ok := c.pending[userID]
	if !ok {
		p = &pendingUser{}
		c.pending[userID] = p
	}
	p.parts = append(p.parts, text)
	p.displayUser = displayUser
	p.replyTo = replyTo
	p.quotedID = quotedID
	p.quotedSender = quotedSender
	p.quotedMsg = quotedMsg
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(c.debounce, func() {
		c.mu.Lock()
		parts := p.parts
		displayUser := p.displayUser
		replyTo := p.replyTo
		quotedID := p.quotedID
		quotedSender := p.quotedSender
		quotedMsg := p.quotedMsg
		delete(c.pending, userID)
		c.mu.Unlock()
		c.enqueueUser(userID, displayUser, replyTo, strings.Join(parts, "\n"), quotedID, quotedSender, quotedMsg)
	})
	c.mu.Unlock()
}

// enqueueUser appends a job to the user's strict FIFO queue, starting one
// drain goroutine if the user's queue is idle. For private chats whose AI
// turn is actively running, the message is instead buffered as a mid-turn
// steer (see processUser) so the model sees it immediately on the next tool
// round; group chats always use strict FIFO.
func (c *Client) enqueueUser(userID, displayUser string, replyTo types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) {
	c.queueMu.Lock()
	q, ok := c.userQueues[userID]
	if !ok {
		q = &userQueue{}
		c.userQueues[userID] = q
	}
	if replyTo.Server != types.GroupServer && q.running && q.turnActive {
		q.steerSeq++
		q.steer = append(q.steer, steerJob{text: text, displayUser: displayUser, replyTo: replyTo, historyKey: userID, quotedID: quotedID, quotedSender: quotedSender, quotedMsg: quotedMsg})
		q.steerSeen = q.steerSeq
		c.queueMu.Unlock()
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("wa: steered private message for %s into running turn", userID), At: time.Now()})
		c.emitWorkerStatus()
		return
	}
	q.jobs = append(q.jobs, userJob{historyKey: userID, displayUser: displayUser, replyTo: replyTo, text: text, quotedID: quotedID, quotedSender: quotedSender, quotedMsg: quotedMsg})
	if !q.running {
		q.running = true
		go c.drainUserQueue(userID, q)
	}
	c.queueMu.Unlock()
	c.emitWorkerStatus()
}

// emitWorkerStatus emits the current active worker count and total FIFO queue
// depth to the TUI.
func (c *Client) emitWorkerStatus() {
	c.queueMu.Lock()
	queued := 0
	for _, q := range c.userQueues {
		queued += len(q.jobs)
	}
	busy := c.activeWorkers
	c.queueMu.Unlock()
	c.sink.Emit(tui.WorkerStatusEvent{Busy: busy, Queued: queued})
}

// drainUserQueue pops jobs from the head of one user's queue in order,
// acquiring a global AI slot per job and releasing it before the next job.
func (c *Client) drainUserQueue(userID string, q *userQueue) {
	for {
		c.queueMu.Lock()
		if len(q.jobs) == 0 {
			q.running = false
			if c.userQueues[userID] == q {
				delete(c.userQueues, userID)
			}
			c.queueMu.Unlock()
			return
		}
		job := q.jobs[0]
		q.jobs[0] = userJob{}
		q.jobs = q.jobs[1:]
		c.queueMu.Unlock()
		c.emitWorkerStatus()

		c.reconnectMu.Lock()
		ctx := c.runCtx
		c.reconnectMu.Unlock()
		if ctx == nil {
			ctx = context.Background()
		}

		select {
		case c.aiSem <- struct{}{}:
		case <-ctx.Done():
			c.queueMu.Lock()
			q.running = false
			if c.userQueues[userID] == q {
				delete(c.userQueues, userID)
			}
			c.queueMu.Unlock()
			return
		}
		c.queueMu.Lock()
		c.activeWorkers++
		c.queueMu.Unlock()
		c.emitWorkerStatus()

		// processJobWithSlot owns the turnActive flag for this job.
		c.processJobWithSlot(userID, q, ctx, job)
	}
}

// processJobWithSlot runs one AI turn while holding an acquired aiSem slot and
// always releases the slot on return. For private chats it marks the turn as
// active (so enqueueUser steers into it) and, once the turn finishes,
// re-enqueues any undrained steer buffer as normal FIFO jobs so no user
// message is ever dropped.
func (c *Client) processJobWithSlot(userID string, q *userQueue, ctx context.Context, job userJob) {
	isPrivate := job.replyTo.Server != types.GroupServer
	if isPrivate {
		c.queueMu.Lock()
		if c.userQueues[userID] == q {
			q.turnActive = true
		}
		c.queueMu.Unlock()
	}
	defer func() {
		<-c.aiSem
		c.queueMu.Lock()
		c.activeWorkers--
		if isPrivate && c.userQueues[userID] == q {
			q.turnActive = false
			// Undrained steer messages (e.g. arrived after the last
			// tool round) become normal next-turn jobs.
			for _, s := range q.steer {
				q.jobs = append(q.jobs, userJob{historyKey: s.historyKey, displayUser: s.displayUser, replyTo: s.replyTo, text: s.text, quotedID: s.quotedID, quotedSender: s.quotedSender, quotedMsg: s.quotedMsg})
			}
			q.steer = nil
		}
		c.queueMu.Unlock()
		c.emitWorkerStatus()
	}()
	c.processUser(ctx, job.historyKey, job.displayUser, job.replyTo, job.text, job.quotedID, job.quotedSender, job.quotedMsg)
}

// drainSteer returns the texts of all currently buffered steer messages for
// userID and clears the buffer. It is the SteerDrainer wired into the AI turn
// for private chats.
func (c *Client) drainSteer(userID string) []string {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	q, ok := c.userQueues[userID]
	if !ok || len(q.steer) == 0 {
		return nil
	}
	out := make([]string, len(q.steer))
	for i, s := range q.steer {
		out[i] = s.text
	}
	q.steer = nil
	return out
}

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
func (c *Client) processUser(ctx context.Context, userID, displayUser string, replyTo types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) {
	if displayUser == "" {
		displayUser = userID
	}
	var reply string
	var steered []string
	err := c.hist.WithUserLock(userID, func() error {
		memory, err := c.hist.LoadMemory(userID)
		if err != nil {
			return err
		}
		hist, err := c.hist.Load(userID)
		if err != nil {
			return err
		}
		userMsg := history.Message{Role: "user", Content: text, Timestamp: time.Now().UTC()}
		inMem := append(hist, userMsg)
		if est := c.ai.EstimateContextTokens(memory, inMem); c.compactThreshold > 0 && est > c.compactThreshold {
			older, keep := history.SplitForCompaction(hist, c.compactKeep)
			if len(older) > 0 {
				c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("ai: compacting %s (%d estimated tokens > %d)...", userID, est, c.compactThreshold), At: time.Now()})
				func() {
					if c.cli != nil && quotedID != "" {
						if _, err := c.cli.SendMessage(ctx, replyTo, c.cli.BuildReaction(replyTo, quotedSender, types.MessageID(quotedID), "🔄")); err != nil {
							c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction reaction for %s failed: %v", userID, err), At: time.Now()})
						}
						defer func() {
							if _, err := c.cli.SendMessage(ctx, replyTo, c.cli.BuildReaction(replyTo, quotedSender, types.MessageID(quotedID), "")); err != nil {
								c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction reaction clear for %s failed: %v", userID, err), At: time.Now()})
							}
						}()
					}
					newMem, cerr := c.ai.Compact(ctx, memory, older)
					if cerr == nil && strings.TrimSpace(newMem) != "" {
						if err := c.hist.SaveMemoryLocked(userID, newMem); err != nil {
							c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction save memory for %s failed: %v", userID, err), At: time.Now()})
						} else if err := c.hist.ReplaceLocked(userID, keep); err != nil {
							c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction replace history for %s failed: %v", userID, err), At: time.Now()})
						} else {
							memory = newMem
							inMem = append(keep, userMsg)
							c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("ai: compacted %s: summarized %d turns into memory, kept %d recent turns (~%dk tokens)", userID, len(older), len(keep), c.compactKeep/1000), At: time.Now()})
						}
					} else {
						if cerr == nil {
							cerr = fmt.Errorf("empty memory returned")
						}
						c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("ai: compaction for %s failed: %v", userID, cerr), At: time.Now()})
					}
				}()
			}
		}
		t0 := time.Now()
		if c.cli != nil {
			_ = c.cli.SendChatPresence(ctx, replyTo, types.ChatPresenceComposing, types.ChatPresenceMediaText)
			defer func() {
				_ = c.cli.SendChatPresence(ctx, replyTo, types.ChatPresencePaused, types.ChatPresenceMediaText)
			}()
		}
		replyCtx := tools.WithProgressSender(ctx, func(pctx context.Context, msg string) error {
			if err := c.sendReply(pctx, replyTo, msg, quotedID, quotedSender, quotedMsg); err != nil {
				return err
			}
			c.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: msg, Timestamp: time.Now()})
			return nil
		})
		replyCtx = tools.WithToolObserver(replyCtx, func(name, args, result string) {
			c.recordToolCall(userID, result)
			c.sink.Emit(tui.LogEvent{Level: "ai", Message: fmt.Sprintf("tool %s(%s) => %s", name, strings.TrimSpace(args), result), At: time.Now()})
		})
		replyCtx = ai.WithRawObserver(replyCtx, func(direction, model, summary, payload string) {
			c.sink.Emit(tui.AIRawEvent{At: time.Now(), User: displayUser, Direction: direction, Model: model, Summary: summary, Payload: payload})
		})
		replyCtx = tools.WithUserWorkspace(replyCtx, filepath.Join("data", "workspaces", sanitizeWorkspaceUser(userID)))
		replyCtx = tools.WithGroupMemberLister(replyCtx, func(lctx context.Context) ([]tools.GroupMember, error) {
			if replyTo.Server != types.GroupServer {
				return nil, fmt.Errorf("list_group_members is only available in group chats")
			}
			if c.cli == nil {
				return nil, fmt.Errorf("whatsapp client unavailable")
			}
			info, err := c.cli.GetGroupInfo(lctx, replyTo)
			if err != nil {
				return nil, fmt.Errorf("get group info: %w", err)
			}
			members := make([]tools.GroupMember, 0, len(info.Participants))
			for _, p := range info.Participants {
				num := p.PhoneNumber.User
				if num == "" {
					num = p.JID.User
				}
				name := ""
				if c.cli.Store != nil && c.cli.Store.Contacts != nil {
					contactJID := p.JID
					if p.PhoneNumber.User != "" {
						contactJID = p.PhoneNumber
					}
					if contact, cerr := c.cli.Store.Contacts.GetContact(lctx, contactJID); cerr == nil && contact.Found {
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
					IsAdmin:      p.IsAdmin,
					IsSuperAdmin: p.IsSuperAdmin,
				})
			}
			return members, nil
		})
		replyCtx = tools.WithFileSender(replyCtx, func(sctx context.Context, absPath, fileName, caption string) error {
			if c.cli == nil {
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
			uploaded, err := c.cli.Upload(sctx, data, whatsmeow.MediaDocument)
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
			if _, err := c.cli.SendMessage(sctx, replyTo, &waE2E.Message{DocumentMessage: doc}); err != nil {
				return fmt.Errorf("send file %s: %w", fileName, err)
			}
			content := fmt.Sprintf("sent file: %s", fileName)
			if caption != "" {
				content += " - " + caption
			}
			c.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: content, Timestamp: time.Now()})
			return nil
		})
		replyToChat := replyTo
		display := displayUser
		replyCtx = tools.WithReminderSetter(replyCtx, func(sctx context.Context, dueAt time.Time, message string) error {
			return c.addReminder(replyToChat, display, dueAt, message)
		})
		replyCtx = tools.WithReminderLister(replyCtx, func(sctx context.Context) ([]tools.Reminder, error) {
			items := c.listReminders(replyToChat)
			out := make([]tools.Reminder, 0, len(items))
			for _, r := range items {
				out = append(out, tools.Reminder{ID: r.ID, DueAt: r.DueAt, Message: r.Message})
			}
			return out, nil
		})
		replyCtx = tools.WithReminderCanceller(replyCtx, func(sctx context.Context, id string) (bool, error) {
			return c.cancelReminder(replyToChat, id)
		})
		replyCtx = tools.WithMediaDownloader(replyCtx, func(dctx context.Context, mediaID string) ([]byte, string, string, string, error) {
			return c.downloadPendingMedia(dctx, userID, mediaID)
		})
		replyCtx = tools.WithSandboxLimits(replyCtx, tools.SandboxLimits{MaxMB: c.sandboxMaxMB(), TempTTLHours: c.sandboxTempTTLHours()})
		isPrivate := replyTo.Server != types.GroupServer
		if isPrivate {
			// Private-chat mid-turn steering: messages arriving while
			// tools run are drained here and handed to the next tool
			// round. They are also collected so they can be appended
			// to history cleanly after the reply. Any leftovers are
			// re-enqueued as a normal turn by processJobWithSlot.
			replyCtx = ai.WithSteerDrainer(replyCtx, func() []string {
				msgs := c.drainSteer(userID)
				steered = append(steered, msgs...)
				return msgs
			})
		}
		res, err := c.ai.Reply(replyCtx, userID, memory, inMem)
		if err != nil {
			return err
		}
		if err := c.hist.AppendPairLocked(userID, text, res.Reply); err != nil {
			return err
		}
		// Steered mid-turn user messages were already seen by the model
		// this turn; append them cleanly as their own user turns after
		// the pair so they are never lost from history.
		for _, smsg := range steered {
			if err := c.hist.AppendTurnLocked(userID, "user", smsg); err != nil {
				return err
			}
		}
		reply = res.Reply
		c.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: res.Reply, Timestamp: time.Now()})

		c.metricsMu.Lock()
		c.requests++
		c.cachedTokens += res.CachedTokens
		c.promptTokens += res.PromptTokens
		c.completionTokens += res.CompletionTokens
		dur := time.Since(t0)
		c.totalAIDuration += dur
		c.recordTPSSampleLocked(res.CompletionTokens, dur)
		c.metricsDirty = true
		avgTPS := c.rollingAvgTPSLocked()
		reqs, cached, prompt, completion := c.requests, c.cachedTokens, c.promptTokens, c.completionTokens
		c.metricsMu.Unlock()
		c.sink.Emit(tui.CacheMetricsEvent{
			Requests:         reqs,
			CachedTokens:     cached,
			PromptTokens:     prompt,
			CompletionTokens: completion,
			AvgTPS:           avgTPS,
		})
		return nil
	})
	if err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("ai turn for %s: %v", userID, err)})
		if ctx.Err() == nil {
			fallbackMsg := "Maaf, sedang ada kendala pada sistem AI kami. Silakan coba lagi ya — jika masih berulang, coba beberapa saat lagi atau hubungi owner."
			if serr := c.sendReply(ctx, replyTo, fallbackMsg, quotedID, quotedSender, quotedMsg); serr != nil {
				c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("send fallback reply to %s: %v", replyTo, serr), At: time.Now()})
			} else {
				c.sink.Emit(tui.ChatEvent{User: displayUser, Role: "assistant", Content: fallbackMsg, Timestamp: time.Now()})
			}
		}
		return
	}
	if reply == "" {
		return
	}
	if err := c.sendReply(ctx, replyTo, reply, quotedID, quotedSender, quotedMsg); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("send reply to %s: %v", replyTo, err)})
	}
}

// CompactUser manually compacts a user's history into memory.json, keeping
// the most recent compactKeep tokens of turns.
func (c *Client) CompactUser(ctx context.Context, target string) (string, error) {
	var summary string
	err := c.hist.WithUserLock(target, func() error {
		memory, err := c.hist.LoadMemory(target)
		if err != nil {
			return err
		}
		hist, err := c.hist.Load(target)
		if err != nil {
			return err
		}
		if len(hist) < 2 {
			summary = "not enough messages to compact"
			return nil
		}
		older, keep := history.SplitForCompaction(hist, c.compactKeep)
		if len(older) == 0 {
			mid := len(hist) / 2
			older, keep = hist[:mid], hist[mid:]
		}
		newMem, err := c.ai.Compact(ctx, memory, older)
		if err != nil {
			return err
		}
		if err := c.hist.SaveMemoryLocked(target, newMem); err != nil {
			return err
		}
		if err := c.hist.ReplaceLocked(target, keep); err != nil {
			return err
		}
		summary = fmt.Sprintf("compacted %s: %d turns -> memory.json, kept %d turns", target, len(older), len(keep))
		return nil
	})
	if err != nil {
		return "", err
	}
	return summary, nil
}

// sendReply delivers an assistant message to a WhatsApp chat.
func (c *Client) sendReply(ctx context.Context, to types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) error {
	mentioned := extractOutgoingMentions(text)
	var msg *waE2E.Message
	if quotedID == "" && len(mentioned) == 0 {
		msg = &waE2E.Message{Conversation: proto.String(text)}
	} else {
		ctxInfo := &waE2E.ContextInfo{}
		if len(mentioned) > 0 {
			ctxInfo.MentionedJID = mentioned
		}
		if quotedID != "" {
			ctxInfo.StanzaID = proto.String(quotedID)
			if !quotedSender.IsEmpty() {
				ctxInfo.Participant = proto.String(quotedSender.ToNonAD().String())
			}
			ctxInfo.QuotedMessage = quotedMsg
		}
		msg = &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:        proto.String(text),
				ContextInfo: ctxInfo,
			},
		}
	}
	_, err := c.cli.SendMessage(ctx, to, msg)
	return err
}

// markReadAsync waits 300ms and marks an incoming message as read (blue
// ticks). Runs in its own goroutine so concurrent messages wait in parallel.
func (c *Client) markReadAsync(info types.MessageInfo) {
	if info.ID == "" || c.cli == nil {
		return
	}
	c.reconnectMu.Lock()
	ctx := c.runCtx
	c.reconnectMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}

	timer := time.NewTimer(300 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}

	if err := c.cli.MarkRead(ctx, []types.MessageID{info.ID}, time.Now(), info.Chat, info.Sender); err != nil && ctx.Err() == nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("mark read %s: %v", info.ID, err), At: time.Now()})
	}
}
