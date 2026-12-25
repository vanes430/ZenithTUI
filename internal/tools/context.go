package tools

import (
	"context"
	"time"
)

// ProgressSender delivers a short intermediate progress message to the user
// while the current AI turn continues running.
type ProgressSender func(ctx context.Context, text string) error

type progressSenderKey struct{}

// WithProgressSender returns a context carrying fn as the progress sender.
func WithProgressSender(ctx context.Context, fn ProgressSender) context.Context {
	return context.WithValue(ctx, progressSenderKey{}, fn)
}

// ProgressSenderFromContext returns the progress sender carried by ctx, if any.
func ProgressSenderFromContext(ctx context.Context) ProgressSender {
	fn, _ := ctx.Value(progressSenderKey{}).(ProgressSender)
	return fn
}

// ToolObserver receives each tool call's name, raw arguments, and result.
type ToolObserver func(name, args, result string)

type toolObserverKey struct{}

// WithToolObserver returns a context carrying fn as the tool observer.
func WithToolObserver(ctx context.Context, fn ToolObserver) context.Context {
	return context.WithValue(ctx, toolObserverKey{}, fn)
}

// ToolObserverFromContext returns the tool observer carried by ctx, if any.
func ToolObserverFromContext(ctx context.Context) ToolObserver {
	fn, _ := ctx.Value(toolObserverKey{}).(ToolObserver)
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
type GroupMemberLister func(ctx context.Context) ([]GroupMember, error)

type groupMemberListerKey struct{}

// WithGroupMemberLister returns a context carrying fn as the group member lister.
func WithGroupMemberLister(ctx context.Context, fn GroupMemberLister) context.Context {
	return context.WithValue(ctx, groupMemberListerKey{}, fn)
}

// GroupMemberListerFromContext returns the group member lister carried by ctx,
// if any.
func GroupMemberListerFromContext(ctx context.Context) GroupMemberLister {
	fn, _ := ctx.Value(groupMemberListerKey{}).(GroupMemberLister)
	return fn
}

type userWorkspaceKey struct{}

// WithUserWorkspace returns a context carrying rootDir as the caller's isolated
// file sandbox root.
func WithUserWorkspace(ctx context.Context, rootDir string) context.Context {
	return context.WithValue(ctx, userWorkspaceKey{}, rootDir)
}

// UserWorkspaceFromContext returns the file sandbox root carried by ctx, if any.
func UserWorkspaceFromContext(ctx context.Context) string {
	root, _ := ctx.Value(userWorkspaceKey{}).(string)
	return root
}

// FileSender sends a single file from the caller's sandbox to the user, with an
// optional caption. absPath is a validated absolute path within the sandbox.
type FileSender func(ctx context.Context, absPath, fileName, caption string) error

type fileSenderKey struct{}

// WithFileSender returns a context carrying fn as the file sender.
func WithFileSender(ctx context.Context, fn FileSender) context.Context {
	return context.WithValue(ctx, fileSenderKey{}, fn)
}

// FileSenderFromContext returns the file sender carried by ctx, if any.
func FileSenderFromContext(ctx context.Context) FileSender {
	fn, _ := ctx.Value(fileSenderKey{}).(FileSender)
	return fn
}

// ReminderSetter schedules a one-time reminder due at dueAt with the given
// message text in the current chat.
type ReminderSetter func(ctx context.Context, dueAt time.Time, message string) error

type reminderSetterKey struct{}

// WithReminderSetter returns a context carrying fn as the reminder setter.
func WithReminderSetter(ctx context.Context, fn ReminderSetter) context.Context {
	return context.WithValue(ctx, reminderSetterKey{}, fn)
}

// ReminderSetterFromContext returns the reminder setter carried by ctx, if any.
func ReminderSetterFromContext(ctx context.Context) ReminderSetter {
	fn, _ := ctx.Value(reminderSetterKey{}).(ReminderSetter)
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
type ReminderLister func(ctx context.Context) ([]Reminder, error)

type reminderListerKey struct{}

// WithReminderLister returns a context carrying fn as the reminder lister.
func WithReminderLister(ctx context.Context, fn ReminderLister) context.Context {
	return context.WithValue(ctx, reminderListerKey{}, fn)
}

// ReminderListerFromContext returns the reminder lister carried by ctx, if any.
func ReminderListerFromContext(ctx context.Context) ReminderLister {
	fn, _ := ctx.Value(reminderListerKey{}).(ReminderLister)
	return fn
}

// ReminderCanceller cancels one reminder by ID in the current chat. It
// returns false (no error) when no active reminder has that ID.
type ReminderCanceller func(ctx context.Context, id string) (bool, error)

type reminderCancellerKey struct{}

// WithReminderCanceller returns a context carrying fn as the reminder canceller.
func WithReminderCanceller(ctx context.Context, fn ReminderCanceller) context.Context {
	return context.WithValue(ctx, reminderCancellerKey{}, fn)
}

// ReminderCancellerFromContext returns the reminder canceller carried by ctx,
// if any.
func ReminderCancellerFromContext(ctx context.Context) ReminderCanceller {
	fn, _ := ctx.Value(reminderCancellerKey{}).(ReminderCanceller)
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
func WithSandboxLimits(ctx context.Context, limits SandboxLimits) context.Context {
	return context.WithValue(ctx, sandboxLimitsKey{}, limits)
}

// SandboxLimitsFromContext returns the sandbox limits carried by ctx, with
// any non-positive field replaced by its default (10 MB / 24h).
func SandboxLimitsFromContext(ctx context.Context) SandboxLimits {
	limits, _ := ctx.Value(sandboxLimitsKey{}).(SandboxLimits)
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
type MediaDownloader func(ctx context.Context, mediaID string) (data []byte, mime, fileName, kind string, err error)

type mediaDownloaderKey struct{}

// WithMediaDownloader returns a context carrying fn as the media downloader.
func WithMediaDownloader(ctx context.Context, fn MediaDownloader) context.Context {
	return context.WithValue(ctx, mediaDownloaderKey{}, fn)
}

// MediaDownloaderFromContext returns the media downloader carried by ctx,
// if any.
func MediaDownloaderFromContext(ctx context.Context) MediaDownloader {
	fn, _ := ctx.Value(mediaDownloaderKey{}).(MediaDownloader)
	return fn
}
