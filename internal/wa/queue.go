package wa

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"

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
