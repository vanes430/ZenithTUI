package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"zenith-tui/internal/tools"
)

type groupNotesMeta struct {
	UpdatedAt string `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
	Action    string `json:"action"`
}

var wibZone = time.FixedZone("WIB", 7*3600)

func groupNotesMetaPath(notesPath string) string {
	return notesPath + ".meta.json"
}

// writeGroupNotesMeta records the last modifier/time of a group notes change
// for the change notice; failures are best-effort and never block the write.
func writeGroupNotesMeta(notesPath string, requestContext context.Context, action string) {
	actor := tools.GroupNotesActorFromContext(requestContext)
	by := strings.TrimSpace(actor.Name)
	number := strings.TrimSpace(actor.Number)
	if by != "" && number != "" {
		by = fmt.Sprintf("%s (%s)", by, number)
	} else if by == "" {
		by = number
	}
	if by == "" {
		by = strings.TrimSpace(actor.Role)
	}
	if by == "" {
		by = "session"
	}
	meta := groupNotesMeta{
		UpdatedAt: time.Now().In(wibZone).Format("2006-01-02 15:04:05 WIB"),
		UpdatedBy: by,
		Action:    action,
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = tools.AtomicWriteFile(groupNotesMetaPath(notesPath), data, 0o644)
}

// readGroupNotesMeta reads the sidecar metadata; a missing/unreadable file
// returns a zero value.
func readGroupNotesMeta(notesPath string) groupNotesMeta {
	data, err := os.ReadFile(groupNotesMetaPath(notesPath))
	if err != nil {
		return groupNotesMeta{}
	}
	var meta groupNotesMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return groupNotesMeta{}
	}
	return meta
}

// groupNotesChangeDetail returns a short human description of the latest
// change (time/author) for injection into the <group_notes_notice>.
func groupNotesChangeDetail(notesPath string) string {
	meta := readGroupNotesMeta(notesPath)
	action := strings.TrimSpace(meta.Action)
	if action == "" {
		action = "updated"
	}
	if meta.UpdatedAt != "" && meta.UpdatedBy != "" {
		return fmt.Sprintf("%s at %s by %s", action, meta.UpdatedAt, meta.UpdatedBy)
	}
	if meta.UpdatedAt != "" {
		return fmt.Sprintf("%s at %s", action, meta.UpdatedAt)
	}
	if info, err := os.Stat(notesPath); err == nil {
		return "changed at " + info.ModTime().In(wibZone).Format("2006-01-02 15:04:05 WIB")
	}
	return ""
}
