package wa

import (
	"context"
	"fmt"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/history"
)

// CompactUser manually compacts a user's history into memory.json, keeping
// the most recent compactKeep tokens of turns.
func (client *Client) CompactUser(requestContext context.Context, target string) (string, error) {
	var summary string
	err := client.historyStore.WithUserLock(target, func() error {
		memory, err := client.historyStore.LoadMemory(target)
		if err != nil {
			return err
		}
		historyMessages, err := client.historyStore.Load(target)
		if err != nil {
			return err
		}
		if len(historyMessages) < 2 {
			summary = "not enough messages to compact"
			return nil
		}
		older, keep := history.SplitForCompaction(historyMessages, client.compactKeep)
		if len(older) == 0 {
			mid := len(historyMessages) / 2
			older, keep = historyMessages[:mid], historyMessages[mid:]
		}
		requestContext = ai.WithSessionID(requestContext, client.ai.CacheKey(target))
		newMem, err := client.ai.Compact(requestContext, memory, older)
		if err != nil {
			return err
		}
		if err := client.historyStore.SaveMemoryLocked(target, newMem); err != nil {
			return err
		}
		if err := client.historyStore.ReplaceLocked(target, keep); err != nil {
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
