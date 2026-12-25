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
func (client *Client) registerPendingMedia(userKey string, dl whatsmeow.DownloadableMessage, kind, mime, fileName string, size uint64) string {
	if dl == nil {
		return ""
	}
	client.mediaMu.Lock()
	defer client.mediaMu.Unlock()
	if client.pendingMedia == nil {
		client.pendingMedia = make(map[string]pendingMedia)
	}
	client.mediaSeq++
	id := "m" + strconv.FormatUint(client.mediaSeq, 10)
	client.pendingMedia[id] = pendingMedia{
		UserKey:      userKey,
		Downloadable: dl,
		Kind:         kind,
		Mime:         mime,
		FileName:     fileName,
		Size:         size,
		seq:          client.mediaSeq,
	}
	for len(client.pendingMedia) > maxPendingMedia {
		var oldestID string
		var oldestSeq uint64
		for k, v := range client.pendingMedia {
			if oldestID == "" || v.seq < oldestSeq {
				oldestID, oldestSeq = k, v.seq
			}
		}
		if oldestID == "" {
			break
		}
		delete(client.pendingMedia, oldestID)
	}
	return id
}

// downloadPendingMedia downloads the media registered under mediaID. It
// enforces that mediaID belongs to historyKey (the requesting user) and
// caps the resulting payload at 20 MB.
func (client *Client) downloadPendingMedia(requestContext context.Context, historyKey, mediaID string) (data []byte, mime, fileName, kind string, err error) {
	client.mediaMu.Lock()
	pm, ok := client.pendingMedia[mediaID]
	client.mediaMu.Unlock()
	if !ok {
		return nil, "", "", "", fmt.Errorf("unknown media id %q", mediaID)
	}
	if pm.UserKey != historyKey {
		return nil, "", "", "", fmt.Errorf("media %q does not belong to this user", mediaID)
	}
	if pm.Size > maxPendingMediaBytes {
		return nil, "", "", "", fmt.Errorf("media %q too large (%d bytes, limit %d)", mediaID, pm.Size, maxPendingMediaBytes)
	}
	if client.cli == nil {
		return nil, "", "", "", fmt.Errorf("whatsapp client unavailable")
	}
	data, err = client.cli.Download(requestContext, pm.Downloadable)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("download media %q: %w", mediaID, err)
	}
	if uint64(len(data)) > maxPendingMediaBytes {
		return nil, "", "", "", fmt.Errorf("downloaded media %q too large (%d bytes, limit %d)", mediaID, len(data), maxPendingMediaBytes)
	}
	return data, pm.Mime, pm.FileName, pm.Kind, nil
}
