package main

import (
	"encoding/json"
	"os"
	"time"
)

func loadSeen(path string, reset bool) map[string]string {
	seen := make(map[string]string)
	if reset {
		return seen
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return seen
	}
	_ = json.Unmarshal(data, &seen)
	return seen
}

func pruneSeen(seen map[string]string) {
	cutoff := time.Now().UTC().Add(-seenTTL)
	for url, ts := range seen {
		if t, err := time.Parse(time.RFC3339, ts); err == nil && t.Before(cutoff) {
			delete(seen, url)
		}
	}
}

func saveSeen(path string, seen map[string]string) {
	data, err := json.MarshalIndent(seen, "", "  ")
	if err == nil {
		_ = os.WriteFile(path, data, 0644)
	}
}