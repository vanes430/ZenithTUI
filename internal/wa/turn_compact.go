package wa

import (
	"context"
	"fmt"

	"zenith-tui/internal/history"
)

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
