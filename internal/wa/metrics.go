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

// metricsFilePath returns the metrics persistence path (client.metricsPath when
// set, otherwise data/metrics.json).
func (client *Client) metricsFilePath() string {
	if client.metricsPath != "" {
		return client.metricsPath
	}
	return filepath.Join("data", "metrics.json")
}

// loadMetrics loads the persisted prompt-cache counters into the client. A
// missing file is not an error: counters simply start at zero.
func (client *Client) loadMetrics() error {
	path := client.metricsFilePath()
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
	client.metricsMu.Lock()
	client.requests = m.Requests
	client.cachedTokens = m.CachedTokens
	client.promptTokens = m.PromptTokens
	client.completionTokens = m.CompletionTokens
	client.totalAIDuration = time.Duration(m.TotalAIDurationNS)
	client.tpsSamples = append(client.tpsSamples[:0], m.TPSSamples...)
	if len(client.tpsSamples) > maxTPSSamples {
		client.tpsSamples = append(client.tpsSamples[:0], client.tpsSamples[len(client.tpsSamples)-maxTPSSamples:]...)
	}
	client.metricsMu.Unlock()
	return nil
}

// saveMetricsIfDirty atomically persists the prompt-cache counters when they
// changed since the last save. The counters are snapshotted and the dirty
// flag cleared under metricsMu; on any write failure the flag is restored so
// the next tick retries.
func (client *Client) saveMetricsIfDirty() error {
	client.metricsMu.Lock()
	if !client.metricsDirty {
		client.metricsMu.Unlock()
		return nil
	}
	snap := persistedMetrics{
		Requests:          client.requests,
		CachedTokens:      client.cachedTokens,
		PromptTokens:      client.promptTokens,
		CompletionTokens:  client.completionTokens,
		TotalAIDurationNS: int64(client.totalAIDuration),
		TPSSamples:        append([]tpsSample(nil), client.tpsSamples...),
	}
	client.metricsDirty = false
	client.metricsMu.Unlock()

	fail := func(err error) error {
		client.metricsMu.Lock()
		client.metricsDirty = true
		client.metricsMu.Unlock()
		return err
	}

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fail(fmt.Errorf("wa: marshal metrics: %w", err))
	}
	data = append(data, '\n')

	path := client.metricsFilePath()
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
func (client *Client) ResetMetrics() error {
	client.metricsMu.Lock()
	client.requests = 0
	client.cachedTokens = 0
	client.promptTokens = 0
	client.completionTokens = 0
	client.totalAIDuration = 0
	client.tpsSamples = nil
	client.metricsDirty = true
	client.metricsMu.Unlock()
	if err := client.saveMetricsIfDirty(); err != nil {
		return err
	}
	client.emitMetrics()
	return nil
}

// rollingAvgTPSLocked computes Avg TPS over the last <=10 request samples
// (sum of tokens / sum of duration in seconds); 0 when there are no samples
// or the total duration is not positive. Caller must hold metricsMu.
func (client *Client) rollingAvgTPSLocked() float64 {
	var tokens, ms int64
	for _, s := range client.tpsSamples {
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
func (client *Client) recordTPSSampleLocked(tokens int64, d time.Duration) {
	client.tpsSamples = append(client.tpsSamples, tpsSample{Tokens: tokens, DurationMs: d.Milliseconds()})
	if len(client.tpsSamples) > maxTPSSamples {
		client.tpsSamples = append(client.tpsSamples[:0], client.tpsSamples[len(client.tpsSamples)-maxTPSSamples:]...)
	}
}

// emitMetrics emits the current cumulative prompt-cache counters to the TUI.
func (client *Client) emitMetrics() {
	client.metricsMu.Lock()
	avgTPS := client.rollingAvgTPSLocked()
	ev := tui.CacheMetricsEvent{
		Requests:         client.requests,
		CachedTokens:     client.cachedTokens,
		PromptTokens:     client.promptTokens,
		CompletionTokens: client.completionTokens,
		AvgTPS:           avgTPS,
	}
	client.metricsMu.Unlock()
	if client.sink != nil {
		client.sink.Emit(ev)
	}
}

// runMetricsSaver persists dirty prompt-cache counters every 5 seconds until
// requestContext is done, with one final save on shutdown.
func (client *Client) runMetricsSaver(requestContext context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-requestContext.Done():
			if err := client.saveMetricsIfDirty(); err != nil {
				client.emitMetricsSaveWarn(err)
			}
			return
		case <-ticker.C:
			if err := client.saveMetricsIfDirty(); err != nil {
				client.emitMetricsSaveWarn(err)
			}
		}
	}
}

func (client *Client) emitMetricsSaveWarn(err error) {
	if client.sink != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: save metrics: %v", err), At: time.Now()})
	}
}
