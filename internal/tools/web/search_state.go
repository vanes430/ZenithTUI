package web

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	searchCacheTTL         = 5 * time.Minute
	searchRateLimitCooling = 5 * time.Minute
	maxSearchCacheEntries  = 200
)

type searchCacheEntry struct {
	value   string
	expires time.Time
}

var (
	searchCacheMu sync.Mutex
	searchCache   = make(map[string]searchCacheEntry)

	searchCooldownMu sync.Mutex
	searchCooldowns  = make(map[string]time.Time)
)

func searchCacheKey(query string, limit int) string {
	return fmt.Sprintf("%s\x00%d", query, limit)
}

func searchCacheGet(key string) (string, bool) {
	searchCacheMu.Lock()
	defer searchCacheMu.Unlock()
	entry, ok := searchCache[key]
	if !ok {
		return "", false
	}
	if time.Now().After(entry.expires) {
		delete(searchCache, key)
		return "", false
	}
	return entry.value, true
}

func searchCacheSet(key, value string) {
	searchCacheMu.Lock()
	defer searchCacheMu.Unlock()
	now := time.Now()
	if len(searchCache) >= maxSearchCacheEntries {
		for existingKey, entry := range searchCache {
			if now.After(entry.expires) {
				delete(searchCache, existingKey)
			}
		}
		if len(searchCache) >= maxSearchCacheEntries {
			searchCache = make(map[string]searchCacheEntry)
		}
	}
	searchCache[key] = searchCacheEntry{value: value, expires: now.Add(searchCacheTTL)}
}

func searchProviderCoolingDown(provider string) (time.Duration, bool) {
	searchCooldownMu.Lock()
	defer searchCooldownMu.Unlock()
	until, ok := searchCooldowns[provider]
	if !ok {
		return 0, false
	}
	remaining := time.Until(until)
	if remaining <= 0 {
		delete(searchCooldowns, provider)
		return 0, false
	}
	return remaining, true
}

func markSearchRateLimited(provider string) {
	searchCooldownMu.Lock()
	defer searchCooldownMu.Unlock()
	searchCooldowns[provider] = time.Now().Add(searchRateLimitCooling)
}

// searchStatusError carries the HTTP status from a provider call so the
// orchestrator can apply per-provider 429 cooldowns.
type searchStatusError struct {
	provider string
	status   int
	detail   string
}

func (e *searchStatusError) Error() string {
	return fmt.Sprintf("%s status %d: %s", e.provider, e.status, e.detail)
}

func isSearchRateLimited(err error) bool {
	var statusErr *searchStatusError
	return errors.As(err, &statusErr) && statusErr.status == 429
}
