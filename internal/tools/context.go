package tools

import (
	"context"
	"time"
)

// ProgressSender delivers a short intermediate progress message to the user
// while the current AI turn continues running.
type ProgressSender func(requestContext context.Context, text string) error

type progressSenderKey struct{}

// WithProgressSender returns a context carrying fn as the progress sender.
func WithProgressSender(requestContext context.Context, fn ProgressSender) context.Context {
	return context.WithValue(requestContext, progressSenderKey{}, fn)
}

// ProgressSenderFromContext returns the progress sender carried by requestContext, if any.
func ProgressSenderFromContext(requestContext context.Context) ProgressSender {
	fn, _ := requestContext.Value(progressSenderKey{}).(ProgressSender)
	return fn
}

// ToolObserver receives each tool call's name, raw arguments, and result.
type ToolObserver func(name, args, result string)

type toolObserverKey struct{}

// WithToolObserver returns a context carrying fn as the tool observer.
func WithToolObserver(requestContext context.Context, fn ToolObserver) context.Context {
	return context.WithValue(requestContext, toolObserverKey{}, fn)
}

// ToolObserverFromContext returns the tool observer carried by requestContext, if any.
func ToolObserverFromContext(requestContext context.Context) ToolObserver {
	fn, _ := requestContext.Value(toolObserverKey{}).(ToolObserver)
	return fn
}

// GroupMember holds a group participant's phone number and display name.
type GroupMember struct {
	Number       string
	Name         string
	IsAdmin      bool
	IsSuperAdmin bool
}

// GroupMemberLister returns the current group's members (number + name).
type GroupMemberLister func(requestContext context.Context) ([]GroupMember, error)

type groupMemberListerKey struct{}

// WithGroupMemberLister returns a context carrying fn as the group member lister.
func WithGroupMemberLister(requestContext context.Context, fn GroupMemberLister) context.Context {
	return context.WithValue(requestContext, groupMemberListerKey{}, fn)
}

// GroupMemberListerFromContext returns the group member lister carried by requestContext,
// if any.
func GroupMemberListerFromContext(requestContext context.Context) GroupMemberLister {
	fn, _ := requestContext.Value(groupMemberListerKey{}).(GroupMemberLister)
	return fn
}

// MaxGroupNotesChars caps the shared group notes file size in runes so the
// notes injected into every group turn stay bounded.
const MaxGroupNotesChars = 12000

// GroupNotesActor identifies the sender interacting with group_notes.
type GroupNotesActor struct {
	Name   string
	Number string
	Role   string // "superadmin", "admin", "member", or ""
}

// CanEditAll reports whether the actor is a group admin or superadmin.
func (actor GroupNotesActor) CanEditAll() bool {
	return actor.Role == "superadmin" || actor.Role == "admin"
}

type groupNotesActorKey struct{}

// WithGroupNotesActor returns a context carrying the current sender identity
// for group_notes permission checks.
func WithGroupNotesActor(requestContext context.Context, actor GroupNotesActor) context.Context {
	return context.WithValue(requestContext, groupNotesActorKey{}, actor)
}

// GroupNotesActorFromContext returns the group_notes sender identity, if any.
func GroupNotesActorFromContext(requestContext context.Context) GroupNotesActor {
	actor, _ := requestContext.Value(groupNotesActorKey{}).(GroupNotesActor)
	return actor
}

// GroupNotesStore persists the shared persistent notes for the current group
// chat (like a shared AGENTS.md). It is only wired for group chats.
type GroupNotesStore interface {
	Load(requestContext context.Context) (string, error)
	Append(requestContext context.Context, content string) (string, error)
	Replace(requestContext context.Context, content string) (string, error)
	Clear(requestContext context.Context) error
	UpsertMember(requestContext context.Context, name, number, content string) (string, error)
}

type groupNotesStoreKey struct{}

// WithGroupNotesStore returns a context carrying store as the current group's
// notes store.
func WithGroupNotesStore(requestContext context.Context, store GroupNotesStore) context.Context {
	return context.WithValue(requestContext, groupNotesStoreKey{}, store)
}

// GroupNotesStoreFromContext returns the group notes store carried by
// requestContext, or nil outside group chats.
func GroupNotesStoreFromContext(requestContext context.Context) GroupNotesStore {
	store, _ := requestContext.Value(groupNotesStoreKey{}).(GroupNotesStore)
	return store
}

type userWorkspaceKey struct{}

// WithUserWorkspace returns a context carrying rootDir as the caller's isolated
// file sandbox root.
func WithUserWorkspace(requestContext context.Context, rootDir string) context.Context {
	return context.WithValue(requestContext, userWorkspaceKey{}, rootDir)
}

// UserWorkspaceFromContext returns the file sandbox root carried by requestContext, if any.
func UserWorkspaceFromContext(requestContext context.Context) string {
	root, _ := requestContext.Value(userWorkspaceKey{}).(string)
	return root
}

// FileSender sends a single file from the caller's sandbox to the user, with an
// optional caption. absPath is a validated absolute path within the sandbox.
type FileSender func(requestContext context.Context, absPath, fileName, caption string) error

type fileSenderKey struct{}

// WithFileSender returns a context carrying fn as the file sender.
func WithFileSender(requestContext context.Context, fn FileSender) context.Context {
	return context.WithValue(requestContext, fileSenderKey{}, fn)
}

// FileSenderFromContext returns the file sender carried by requestContext, if any.
func FileSenderFromContext(requestContext context.Context) FileSender {
	fn, _ := requestContext.Value(fileSenderKey{}).(FileSender)
	return fn
}

// ReminderSetter schedules a one-time reminder due at dueAt with the given
// message text in the current chat.
type ReminderSetter func(requestContext context.Context, dueAt time.Time, message string) error

type reminderSetterKey struct{}

// WithReminderSetter returns a context carrying fn as the reminder setter.
func WithReminderSetter(requestContext context.Context, fn ReminderSetter) context.Context {
	return context.WithValue(requestContext, reminderSetterKey{}, fn)
}

// ReminderSetterFromContext returns the reminder setter carried by requestContext, if any.
func ReminderSetterFromContext(requestContext context.Context) ReminderSetter {
	fn, _ := requestContext.Value(reminderSetterKey{}).(ReminderSetter)
	return fn
}

// Reminder is one active reminder in the current chat, as listed by the
// reminder tool.
type Reminder struct {
	ID      string
	DueAt   time.Time
	Message string
}

// ReminderLister lists the active reminders in the current chat.
type ReminderLister func(requestContext context.Context) ([]Reminder, error)

type reminderListerKey struct{}

// WithReminderLister returns a context carrying fn as the reminder lister.
func WithReminderLister(requestContext context.Context, fn ReminderLister) context.Context {
	return context.WithValue(requestContext, reminderListerKey{}, fn)
}

// ReminderListerFromContext returns the reminder lister carried by requestContext, if any.
func ReminderListerFromContext(requestContext context.Context) ReminderLister {
	fn, _ := requestContext.Value(reminderListerKey{}).(ReminderLister)
	return fn
}

// ReminderCanceller cancels one reminder by ID in the current chat. It
// returns false (no error) when no active reminder has that ID.
type ReminderCanceller func(requestContext context.Context, id string) (bool, error)

type reminderCancellerKey struct{}

// WithReminderCanceller returns a context carrying fn as the reminder canceller.
func WithReminderCanceller(requestContext context.Context, fn ReminderCanceller) context.Context {
	return context.WithValue(requestContext, reminderCancellerKey{}, fn)
}

// ReminderCancellerFromContext returns the reminder canceller carried by requestContext,
// if any.
func ReminderCancellerFromContext(requestContext context.Context) ReminderCanceller {
	fn, _ := requestContext.Value(reminderCancellerKey{}).(ReminderCanceller)
	return fn
}

// SandboxLimits carries the per-user sandbox size quota and the temp-file /
// sandbox auto-cleanup age threshold.
type SandboxLimits struct {
	MaxMB        int
	TempTTLHours int
}

// Default sandbox limits, applied when a limit is unset (<= 0).
const (
	DefaultSandboxMaxMB        = 10
	DefaultSandboxTempTTLHours = 24
)

type sandboxLimitsKey struct{}

// WithSandboxLimits returns a context carrying limits as the sandbox limits.
// Non-positive fields fall back to the defaults in SandboxLimitsFromContext.
func WithSandboxLimits(requestContext context.Context, limits SandboxLimits) context.Context {
	return context.WithValue(requestContext, sandboxLimitsKey{}, limits)
}

// SandboxLimitsFromContext returns the sandbox limits carried by requestContext, with
// any non-positive field replaced by its default (10 MB / 24h).
func SandboxLimitsFromContext(requestContext context.Context) SandboxLimits {
	limits, _ := requestContext.Value(sandboxLimitsKey{}).(SandboxLimits)
	if limits.MaxMB <= 0 {
		limits.MaxMB = DefaultSandboxMaxMB
	}
	if limits.TempTTLHours <= 0 {
		limits.TempTTLHours = DefaultSandboxTempTTLHours
	}
	return limits
}

// MediaDownloader downloads a pending incoming media item (registered by
// the WhatsApp layer under a short media ID) for the current user. It
// returns the raw bytes plus the item's mime type, original file name (if
// any), and kind ("image" | "sticker" | "document").
type MediaDownloader func(requestContext context.Context, mediaID string) (data []byte, mime, fileName, kind string, err error)

type mediaDownloaderKey struct{}

// WithMediaDownloader returns a context carrying fn as the media downloader.
func WithMediaDownloader(requestContext context.Context, fn MediaDownloader) context.Context {
	return context.WithValue(requestContext, mediaDownloaderKey{}, fn)
}

// MediaDownloaderFromContext returns the media downloader carried by requestContext,
// if any.
func MediaDownloaderFromContext(requestContext context.Context) MediaDownloader {
	fn, _ := requestContext.Value(mediaDownloaderKey{}).(MediaDownloader)
	return fn
}
