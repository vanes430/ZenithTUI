package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"zenith-tui/internal/tui"
)

// maxTPSSamples bounds the rolling TPS window to the last 10 AI requests.
const maxTPSSamples = 10

// tpsSample is one AI request's completion-token count and wall-clock
// duration, used for the rolling Avg TPS calculation.
type tpsSample struct {
	Tokens     int64 `json:"tokens"`
	DurationMs int64 `json:"duration_ms"`
}

// persistedMetrics is the on-disk JSON representation of the cumulative
// prompt-cache counters shown in the TUI right panel.
type persistedMetrics struct {
	Requests          int64       `json:"requests"`
	CachedTokens      int64       `json:"cached_tokens"`
	PromptTokens      int64       `json:"prompt_tokens"`
	CompletionTokens  int64       `json:"completion_tokens"`
	TotalAIDurationNS int64       `json:"total_ai_duration_ns"`
	TPSSamples        []tpsSample `json:"tps_samples,omitempty"`
}

// metricsFilePath returns the metrics persistence path (c.metricsPath when
// set, otherwise data/metrics.json).
func (c *Client) metricsFilePath() string {
	if c.metricsPath != "" {
		return c.metricsPath
	}
	return filepath.Join("data", "metrics.json")
}

// loadMetrics loads the persisted prompt-cache counters into the client. A
// missing file is not an error: counters simply start at zero.
func (c *Client) loadMetrics() error {
	path := c.metricsFilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("wa: read metrics %s: %w", path, err)
	}
	var m persistedMetrics
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("wa: parse metrics %s: %w", path, err)
	}
	c.metricsMu.Lock()
	c.requests = m.Requests
	c.cachedTokens = m.CachedTokens
	c.promptTokens = m.PromptTokens
	c.completionTokens = m.CompletionTokens
	c.totalAIDuration = time.Duration(m.TotalAIDurationNS)
	c.tpsSamples = append(c.tpsSamples[:0], m.TPSSamples...)
	if len(c.tpsSamples) > maxTPSSamples {
		c.tpsSamples = append(c.tpsSamples[:0], c.tpsSamples[len(c.tpsSamples)-maxTPSSamples:]...)
	}
	c.metricsMu.Unlock()
	return nil
}

// saveMetricsIfDirty atomically persists the prompt-cache counters when they
// changed since the last save. The counters are snapshotted and the dirty
// flag cleared under metricsMu; on any write failure the flag is restored so
// the next tick retries.
func (c *Client) saveMetricsIfDirty() error {
	c.metricsMu.Lock()
	if !c.metricsDirty {
		c.metricsMu.Unlock()
		return nil
	}
	snap := persistedMetrics{
		Requests:          c.requests,
		CachedTokens:      c.cachedTokens,
		PromptTokens:      c.promptTokens,
		CompletionTokens:  c.completionTokens,
		TotalAIDurationNS: int64(c.totalAIDuration),
		TPSSamples:        append([]tpsSample(nil), c.tpsSamples...),
	}
	c.metricsDirty = false
	c.metricsMu.Unlock()

	fail := func(err error) error {
		c.metricsMu.Lock()
		c.metricsDirty = true
		c.metricsMu.Unlock()
		return err
	}

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fail(fmt.Errorf("wa: marshal metrics: %w", err))
	}
	data = append(data, '\n')

	path := c.metricsFilePath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail(fmt.Errorf("wa: create metrics dir: %w", err))
	}
	tmp, err := os.CreateTemp(dir, ".metrics-*.tmp")
	if err != nil {
		return fail(fmt.Errorf("wa: create temp metrics: %w", err))
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fail(fmt.Errorf("wa: write temp metrics: %w", err))
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fail(fmt.Errorf("wa: sync temp metrics: %w", err))
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fail(fmt.Errorf("wa: close temp metrics: %w", err))
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fail(fmt.Errorf("wa: rename temp metrics: %w", err))
	}
	return nil
}

// ResetMetrics zeroes the cumulative prompt-cache counters, persists them
// immediately, and emits the zeroed values to the TUI.
func (c *Client) ResetMetrics() error {
	c.metricsMu.Lock()
	c.requests = 0
	c.cachedTokens = 0
	c.promptTokens = 0
	c.completionTokens = 0
	c.totalAIDuration = 0
	c.tpsSamples = nil
	c.metricsDirty = true
	c.metricsMu.Unlock()
	if err := c.saveMetricsIfDirty(); err != nil {
		return err
	}
	c.emitMetrics()
	return nil
}

// rollingAvgTPSLocked computes Avg TPS over the last <=10 request samples
// (sum of tokens / sum of duration in seconds); 0 when there are no samples
// or the total duration is not positive. Caller must hold metricsMu.
func (c *Client) rollingAvgTPSLocked() float64 {
	var tokens, ms int64
	for _, s := range c.tpsSamples {
		tokens += s.Tokens
		ms += s.DurationMs
	}
	if ms <= 0 {
		return 0
	}
	return float64(tokens) / (float64(ms) / 1000)
}

// recordTPSSampleLocked appends one request sample to the rolling window,
// trimming it to the last maxTPSSamples entries. Caller must hold metricsMu.
func (c *Client) recordTPSSampleLocked(tokens int64, d time.Duration) {
	c.tpsSamples = append(c.tpsSamples, tpsSample{Tokens: tokens, DurationMs: d.Milliseconds()})
	if len(c.tpsSamples) > maxTPSSamples {
		c.tpsSamples = append(c.tpsSamples[:0], c.tpsSamples[len(c.tpsSamples)-maxTPSSamples:]...)
	}
}

// emitMetrics emits the current cumulative prompt-cache counters to the TUI.
func (c *Client) emitMetrics() {
	c.metricsMu.Lock()
	avgTPS := c.rollingAvgTPSLocked()
	ev := tui.CacheMetricsEvent{
		Requests:         c.requests,
		CachedTokens:     c.cachedTokens,
		PromptTokens:     c.promptTokens,
		CompletionTokens: c.completionTokens,
		AvgTPS:           avgTPS,
	}
	c.metricsMu.Unlock()
	if c.sink != nil {
		c.sink.Emit(ev)
	}
}

// runMetricsSaver persists dirty prompt-cache counters every 5 seconds until
// ctx is done, with one final save on shutdown.
func (c *Client) runMetricsSaver(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if err := c.saveMetricsIfDirty(); err != nil {
				c.emitMetricsSaveWarn(err)
			}
			return
		case <-ticker.C:
			if err := c.saveMetricsIfDirty(); err != nil {
				c.emitMetricsSaveWarn(err)
			}
		}
	}
}

func (c *Client) emitMetricsSaveWarn(err error) {
	if c.sink != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: save metrics: %v", err), At: time.Now()})
	}
}
