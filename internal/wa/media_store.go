package wa

import (
	"context"
	"fmt"
	"strconv"

	"go.mau.fi/whatsmeow"
)

// maxPendingMedia caps the in-memory registry of downloadable incoming
// media; oldest entries are evicted (oldest seq first) beyond the cap.
const maxPendingMedia = 200

// maxPendingMediaBytes caps a single on-demand download (20 MB).
const maxPendingMediaBytes = 20 << 20

// pendingMedia is one incoming WhatsApp media item registered for
// on-demand download via the download_media tool.
type pendingMedia struct {
	UserKey      string // historyKey of the sender; only this user may download it
	Downloadable whatsmeow.DownloadableMessage
	Kind         string // "image" | "sticker" | "document"
	Mime         string
	FileName     string
	Size         uint64
	seq          uint64
}

// registerPendingMedia stores dl under a fresh short ID ("m1", "m2", ...)
// and returns it. The registry is bounded to maxPendingMedia entries.
func (c *Client) registerPendingMedia(userKey string, dl whatsmeow.DownloadableMessage, kind, mime, fileName string, size uint64) string {
	if dl == nil {
		return ""
	}
	c.mediaMu.Lock()
	defer c.mediaMu.Unlock()
	if c.pendingMedia == nil {
		c.pendingMedia = make(map[string]pendingMedia)
	}
	c.mediaSeq++
	id := "m" + strconv.FormatUint(c.mediaSeq, 10)
	c.pendingMedia[id] = pendingMedia{
		UserKey:      userKey,
		Downloadable: dl,
		Kind:         kind,
		Mime:         mime,
		FileName:     fileName,
		Size:         size,
		seq:          c.mediaSeq,
	}
	for len(c.pendingMedia) > maxPendingMedia {
		var oldestID string
		var oldestSeq uint64
		for k, v := range c.pendingMedia {
			if oldestID == "" || v.seq < oldestSeq {
				oldestID, oldestSeq = k, v.seq
			}
		}
		if oldestID == "" {
			break
		}
		delete(c.pendingMedia, oldestID)
	}
	return id
}

// downloadPendingMedia downloads the media registered under mediaID. It
// enforces that mediaID belongs to historyKey (the requesting user) and
// caps the resulting payload at 20 MB.
func (c *Client) downloadPendingMedia(ctx context.Context, historyKey, mediaID string) (data []byte, mime, fileName, kind string, err error) {
	c.mediaMu.Lock()
	pm, ok := c.pendingMedia[mediaID]
	c.mediaMu.Unlock()
	if !ok {
		return nil, "", "", "", fmt.Errorf("unknown media id %q", mediaID)
	}
	if pm.UserKey != historyKey {
		return nil, "", "", "", fmt.Errorf("media %q does not belong to this user", mediaID)
	}
	if pm.Size > maxPendingMediaBytes {
		return nil, "", "", "", fmt.Errorf("media %q too large (%d bytes, limit %d)", mediaID, pm.Size, maxPendingMediaBytes)
	}
	if c.cli == nil {
		return nil, "", "", "", fmt.Errorf("whatsapp client unavailable")
	}
	data, err = c.cli.Download(ctx, pm.Downloadable)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("download media %q: %w", mediaID, err)
	}
	if uint64(len(data)) > maxPendingMediaBytes {
		return nil, "", "", "", fmt.Errorf("downloaded media %q too large (%d bytes, limit %d)", mediaID, len(data), maxPendingMediaBytes)
	}
	return data, pm.Mime, pm.FileName, pm.Kind, nil
}
