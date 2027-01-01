package main

import (
	"errors"
	"os"
	"strings"
	"time"

	"zenith-tui/internal/config"
	"zenith-tui/internal/prompt"
)

// loadOptionalPrompt loads a mini-agent prompt file, returning an empty string
// when the file does not exist so the built-in default prompt is used.
func loadOptionalPrompt(path string) (string, error) {
	p, err := prompt.LoadSystem(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return p, nil
}

// isDeepSeekPeakTime reports whether t falls in the DeepSeek peak window.
// Peak: 00:30-16:30 UTC (07:30-23:30 WIB); Off-peak: 16:30-00:30 UTC
// (23:30-07:30 WIB).
func isDeepSeekPeakTime(t time.Time) bool {
	u := t.UTC()
	mins := u.Hour()*60 + u.Minute()
	return mins >= 30 && mins < 16*60+30
}

// selectCommandCodeModel picks the model for the current peak/off-peak
// window, falling back to appConfig.Model when the window-specific model is unset.
func selectCommandCodeModel(appConfig config.CommandCode, now time.Time) (model, reasoningEffort, window string) {
	if isDeepSeekPeakTime(now) {
		model = appConfig.ModelPeakTime
		window = "peak"
	} else {
		model = appConfig.ModelOffPeak
		window = "off-peak"
	}
	if model == "" {
		model = appConfig.Model
	}
	reasoningEffort = appConfig.ReasoningEffort
	if reasoningEffort == "off" && strings.Contains(strings.ToLower(model), "muse-ember") {
		// meta/muse-ember-1.1 rejects reasoning_effort "off" with HTTP 400.
		reasoningEffort = "low"
	}
	return model, reasoningEffort, window
}
