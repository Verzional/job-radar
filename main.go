package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	reset := flag.Bool("reset", false, "Clear seen.json history")
	dryRun := flag.Bool("dry-run", false, "Log triage decisions without mutating seen.json or pinging Discord")
	flag.Parse()

	webhookURL := strings.TrimSpace(os.Getenv("DISCORD_WEBHOOK_URL"))
	geminiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	includeStretch := strings.ToLower(os.Getenv("INCLUDE_STRETCH")) != "false"

	models := defaultGeminiModels
	if raw := strings.TrimSpace(os.Getenv("GEMINI_MODELS")); raw != "" {
		models = nil
		for _, m := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(m); trimmed != "" {
				models = append(models, trimmed)
			}
		}
	}

	seen := loadSeen(seenPath, *reset)
	pruneSeen(seen)

	start := time.Now()
	allJobs, stats := fetchAllSources()
	fmt.Printf("Fetched %d unique listings across %d sources in %s.\n", len(allJobs), len(stats), time.Since(start).Round(time.Millisecond))

	var (
		candidates    []Job
		seenSkipped   int
		stage1Dropped int
		nowStr        = time.Now().UTC().Format(time.RFC3339)
	)

	for _, j := range allJobs {
		if seen[j.URL] != "" {
			seenSkipped++
			continue
		}
		ok, matched := stage1Filter(j)
		if !ok {
			stage1Dropped++
			continue
		}
		j.MatchedTech = matched
		candidates = append(candidates, j)
		stats[j.Source].Stage1++
	}

	fmt.Printf("Funnel: %d seen-skipped, %d stage1-dropped, %d survivors.\n",
		seenSkipped, stage1Dropped, len(candidates))
	for src, s := range stats {
		fmt.Printf("  %-14s fetched=%-4d stage1=%d\n", src, s.Fetched, s.Stage1)
	}

	candidates = prioritizeCandidates(candidates)
	fmt.Printf("Stage-1 survivors: %d new jobs to triage.\n", len(candidates))

	var (
		triaged       []Job
		matches       []Job
		llmCalls      int
		lastUsedModel string
	)

	if geminiKey == "" {
		for _, j := range candidates {
			seen[j.URL] = nowStr
			j.Verdict = "APPLY"
			j.Reason = "Passed Stage-1 keyword & blocker filter"
			j.ModelUsed = "none"
			stats[j.Source].Apply++
			triaged = append(triaged, j)
			matches = append(matches, j)
		}
	} else {
		tc := newTriageClient(geminiKey, models)
		for i := 0; i < len(candidates) && llmCalls < maxBatchesPerRun; i += batchSize {
			end := i + batchSize
			if end > len(candidates) {
				end = len(candidates)
			}
			batch := candidates[i:end]

			if llmCalls > 0 {
				if lastUsedModel != "" && !isLiteModel(lastUsedModel) {
					time.Sleep(13 * time.Second)
				} else {
					time.Sleep(4 * time.Second)
				}
			}
			llmCalls++

			results, usedModel, allExhausted, err := tc.TriageBatch(batch)
			if err != nil {
				fmt.Printf("Gemini batch %d failed: %v\n", llmCalls, err)
				if allExhausted {
					fmt.Println("All Gemini models exhausted daily quota - stopping triage.")
					break
				}
				continue
			}
			lastUsedModel = usedModel

			for idx, j := range batch {
				res, ok := results[idx]
				if !ok {
					continue
				}
				seen[j.URL] = nowStr
				j.Verdict = strings.ToUpper(strings.TrimSpace(res.Verdict))
				j.Reason = strings.TrimSpace(res.Reason)
				j.ModelUsed = usedModel

				switch j.Verdict {
				case "APPLY":
					stats[j.Source].Apply++
				case "STRETCH":
					stats[j.Source].Stretch++
				default:
					stats[j.Source].Skip++
				}

				fmt.Printf("  [%s] (%s) %s - %s (%s): %s\n", j.Verdict, usedModel, j.Company, j.Title, j.Location, j.Reason)
				triaged = append(triaged, j)
				if j.Verdict == "APPLY" || (includeStretch && j.Verdict == "STRETCH") {
					matches = append(matches, j)
				}
			}
		}
	}

	writeStepSummary(stats, triaged, matches, llmCalls, *dryRun)

	if !*dryRun {
		saveSeen(seenPath, seen)
	}
	fmt.Printf("Finished triage: %d matches out of %d triaged (LLM calls: %d, dry-run: %v).\n", len(matches), len(triaged), llmCalls, *dryRun)

	if len(matches) == 0 {
		fmt.Println("No new matches today. Skipping Discord ping.")
		return
	}

	if *dryRun || webhookURL == "" {
		fmt.Println("Dry-run or DISCORD_WEBHOOK_URL unset. Matches:")
		for _, m := range matches {
			fmt.Printf("[%s] %s - %s (%s)\n  %s\n  %s\n\n", m.Verdict, m.Company, m.Title, m.Location, m.Reason, m.URL)
		}
		return
	}

	if err := sendDiscordDigest(webhookURL, matches); err != nil {
		fmt.Printf("Discord delivery failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Discord digest sent successfully.")
}