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
	actorName    string
	actorNumber  string
	actorRole    string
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
	actorName    string
	actorNumber  string
	actorRole    string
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
	actorName    string
	actorNumber  string
	actorRole    string
	replyTo      types.JID
	historyKey   string
	quotedID     string
	quotedSender types.JID
	quotedMsg    *waE2E.Message
}

// enqueueDebounced accumulates rapid-fire messages per user and flushes them
// as one combined turn after the debounce window.
func (client *Client) enqueueDebounced(userID, displayUser, actorName, actorNumber, actorRole string, replyTo types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) {
	client.mu.Lock()
	pending, ok := client.pending[userID]
	if !ok {
		pending = &pendingUser{}
		client.pending[userID] = pending
	}
	pending.parts = append(pending.parts, text)
	pending.displayUser = displayUser
	pending.actorName = actorName
	pending.actorNumber = actorNumber
	pending.actorRole = actorRole
	pending.replyTo = replyTo
	pending.quotedID = quotedID
	pending.quotedSender = quotedSender
	pending.quotedMsg = quotedMsg
	if pending.timer != nil {
		pending.timer.Stop()
	}
	pending.timer = time.AfterFunc(client.debounce, func() {
		client.mu.Lock()
		parts := pending.parts
		displayUser := pending.displayUser
		actorName, actorNumber, actorRole := pending.actorName, pending.actorNumber, pending.actorRole
		replyTo := pending.replyTo
		quotedID := pending.quotedID
		quotedSender := pending.quotedSender
		quotedMsg := pending.quotedMsg
		delete(client.pending, userID)
		client.mu.Unlock()
		client.enqueueUser(userID, displayUser, actorName, actorNumber, actorRole, replyTo, strings.Join(parts, "\n"), quotedID, quotedSender, quotedMsg)
	})
	client.mu.Unlock()
}

// enqueueUser appends a job to the user's strict FIFO queue, starting one
// drain goroutine if the user's queue is idle. For private chats whose AI
// turn is actively running, the message is instead buffered as a mid-turn
// steer (see processUser) so the model sees it immediately on the next tool
// round; group chats always use strict FIFO.
func (client *Client) enqueueUser(userID, displayUser, actorName, actorNumber, actorRole string, replyTo types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) {
	client.queueMu.Lock()
	queue, ok := client.userQueues[userID]
	if !ok {
		queue = &userQueue{}
		client.userQueues[userID] = queue
	}
	if replyTo.Server != types.GroupServer && queue.running && queue.turnActive {
		queue.steerSeq++
		queue.steer = append(queue.steer, steerJob{text: text, displayUser: displayUser, actorName: actorName, actorNumber: actorNumber, actorRole: actorRole, replyTo: replyTo, historyKey: userID, quotedID: quotedID, quotedSender: quotedSender, quotedMsg: quotedMsg})
		queue.steerSeen = queue.steerSeq
		client.queueMu.Unlock()
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("wa: steered private message for %s into running turn", userID), At: time.Now()})
		client.emitWorkerStatus()
		return
	}
	queue.jobs = append(queue.jobs, userJob{historyKey: userID, displayUser: displayUser, actorName: actorName, actorNumber: actorNumber, actorRole: actorRole, replyTo: replyTo, text: text, quotedID: quotedID, quotedSender: quotedSender, quotedMsg: quotedMsg})
	if !queue.running {
		queue.running = true
		go client.drainUserQueue(userID, queue)
	}
	client.queueMu.Unlock()
	client.emitWorkerStatus()
}

// emitWorkerStatus emits the current active worker count and total FIFO queue
// depth to the TUI.
func (client *Client) emitWorkerStatus() {
	client.queueMu.Lock()
	queued := 0
	for _, queue := range client.userQueues {
		queued += len(queue.jobs)
	}
	busy := client.activeWorkers
	client.queueMu.Unlock()
	client.sink.Emit(tui.WorkerStatusEvent{Busy: busy, Queued: queued})
}

// drainUserQueue pops jobs from the head of one user's queue in order,
// acquiring a global AI slot per job and releasing it before the next job.
func (client *Client) drainUserQueue(userID string, queue *userQueue) {
	for {
		client.queueMu.Lock()
		if len(queue.jobs) == 0 {
			queue.running = false
			if client.userQueues[userID] == queue {
				delete(client.userQueues, userID)
			}
			client.queueMu.Unlock()
			return
		}
		job := queue.jobs[0]
		queue.jobs[0] = userJob{}
		queue.jobs = queue.jobs[1:]
		client.queueMu.Unlock()
		client.emitWorkerStatus()

		client.reconnectMu.Lock()
		requestContext := client.runCtx
		client.reconnectMu.Unlock()
		if requestContext == nil {
			requestContext = context.Background()
		}

		select {
		case client.aiSem <- struct{}{}:
		case <-requestContext.Done():
			client.queueMu.Lock()
			queue.running = false
			if client.userQueues[userID] == queue {
				delete(client.userQueues, userID)
			}
			client.queueMu.Unlock()
			return
		}
		client.queueMu.Lock()
		client.activeWorkers++
		client.queueMu.Unlock()
		client.emitWorkerStatus()

		// processJobWithSlot owns the turnActive flag for this job.
		client.processJobWithSlot(userID, queue, requestContext, job)
	}
}

// processJobWithSlot runs one AI turn while holding an acquired aiSem slot and
// always releases the slot on return. For private chats it marks the turn as
// active (so enqueueUser steers into it) and, once the turn finishes,
// re-enqueues any undrained steer buffer as normal FIFO jobs so no user
// message is ever dropped.
func (client *Client) processJobWithSlot(userID string, queue *userQueue, requestContext context.Context, job userJob) {
	isPrivate := job.replyTo.Server != types.GroupServer
	if isPrivate {
		client.queueMu.Lock()
		if client.userQueues[userID] == queue {
			queue.turnActive = true
		}
		client.queueMu.Unlock()
	}
	defer func() {
		<-client.aiSem
		client.queueMu.Lock()
		client.activeWorkers--
		if isPrivate && client.userQueues[userID] == queue {
			queue.turnActive = false
			// Undrained steer messages (e.g. arrived after the last
			// tool round) become normal next-turn jobs.
			for _, s := range queue.steer {
				queue.jobs = append(queue.jobs, userJob{historyKey: s.historyKey, displayUser: s.displayUser, actorName: s.actorName, actorNumber: s.actorNumber, actorRole: s.actorRole, replyTo: s.replyTo, text: s.text, quotedID: s.quotedID, quotedSender: s.quotedSender, quotedMsg: s.quotedMsg})
			}
			queue.steer = nil
		}
		client.queueMu.Unlock()
		client.emitWorkerStatus()
	}()
	client.processUser(requestContext, job.historyKey, job.displayUser, job.actorName, job.actorNumber, job.actorRole, job.replyTo, job.text, job.quotedID, job.quotedSender, job.quotedMsg)
}

// drainSteer returns the texts of all currently buffered steer messages for
// userID and clears the buffer. It is the SteerDrainer wired into the AI turn
// for private chats.
func (client *Client) drainSteer(userID string) []string {
	client.queueMu.Lock()
	defer client.queueMu.Unlock()
	queue, ok := client.userQueues[userID]
	if !ok || len(queue.steer) == 0 {
		return nil
	}
	out := make([]string, len(queue.steer))
	for i, s := range queue.steer {
		out[i] = s.text
	}
	queue.steer = nil
	return out
}
