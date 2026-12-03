package main

import "time"

const (
	seenPath         = "seen.json"
	batchSize        = 10
	maxBatchesPerRun = 5 // 50 jobs/run x 2 runs/day = 100 jobs/day
	descHeadRunes    = 1800
	descTailRunes    = 1400
	seenTTL          = 90 * 24 * time.Hour
	maxJobAge        = 45 * 24 * time.Hour // Drop stale listings older than 45 days
)

type Job struct {
	Source      string
	Company     string
	Title       string
	Location    string
	URL         string
	Description string
	MatchedTech []string
	Verdict     string // APPLY, STRETCH, SKIP
	Reason      string
	ModelUsed   string
}

type BoardConfig struct {
	Slug      string
	AllRemote bool // Skip location string check for 100% distributed companies
}

type TriageResult struct {
	ID      int    `json:"id"`
	Verdict string `json:"verdict"` // APPLY, STRETCH, SKIP
	Reason  string `json:"reason"`
}

type SourceStat struct {
	Fetched int
	Stage1  int
	Apply   int
	Stretch int
	Skip    int
}