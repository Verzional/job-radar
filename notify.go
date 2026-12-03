package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type DiscordEmbed struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Color       int    `json:"color"`
}

func sendDiscordDigest(webhookURL string, jobs []Job) error {
	dateLabel := time.Now().In(time.FixedZone("WIB", 7*3600)).Format("Mon, 02 Jan 2006")

	for i := 0; i < len(jobs); i += 10 {
		end := i + 10
		if end > len(jobs) {
			end = len(jobs)
		}
		batch := jobs[i:end]

		var embeds []DiscordEmbed
		for _, j := range batch {
			color := 3066993 // Green for APPLY
			badge := "APPLY"
			if j.Verdict == "STRETCH" {
				color = 15844367 // Amber for STRETCH
				badge = "STRETCH"
			}
			loc := j.Location
			if loc == "" {
				title := fmt.Sprintf("[%s] %s - %s", badge, j.Company, strings.TrimSpace(j.Title))
				title = truncateEllipsis(title, 250)
			}
			title := fmt.Sprintf("[%s] %s — %s", badge, j.Company, strings.TrimSpace(j.Title))
			if len(title) > 250 {
				title = title[:247] + "..."
			}
			desc := fmt.Sprintf("**Location:** %s | **Source:** %s\n**Stack:** `%s`\n**Note:** %s",
				loc, j.Source, strings.Join(j.MatchedTech, ", "), j.Reason)

			embeds = append(embeds, DiscordEmbed{
				Title:       title,
				URL:         j.URL,
				Description: desc,
				Color:       color,
			})
		}

		content := ""
		if i == 0 {
			content = fmt.Sprintf("**Daily Job Radar — %s (%d matches)**", dateLabel, len(jobs))
		}
		payload, _ := json.Marshal(map[string]any{
			"username": "Job Radar",
			"content":  content,
			"embeds":   embeds,
		})

		req, err := http.NewRequest("POST", webhookURL, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("discord HTTP %d: %s", resp.StatusCode, string(body))
		}
		if end < len(jobs) {
			time.Sleep(1 * time.Second)
		}
	}
	return nil
}

// writeStepSummary writes a clean Markdown dashboard to $GITHUB_STEP_SUMMARY.
func writeStepSummary(stats map[string]*SourceStat, triaged []Job, matches []Job, llmCalls int, dryRun bool) {
	summaryPath := os.Getenv("GITHUB_STEP_SUMMARY")
	if summaryPath == "" {
		return
	}

	var b strings.Builder
	mode := "Live"
	if dryRun {
		mode = "Dry Run"
	}
	fmt.Fprintf(&b, "## Job Radar Summary (%s)\n\n", mode)
	fmt.Fprintf(&b, "- **LLM Batches:** %d | **Triaged:** %d | **Matches Sent:** %d\n\n", llmCalls, len(triaged), len(matches))

	b.WriteString("### Source Breakdown\n\n| Source | Fetched | Stage-1 | APPLY | STRETCH | SKIP |\n| :--- | ---: | ---: | ---: | ---: | ---: |\n")
	sources := make([]string, 0, len(stats))
	for k := range stats {
		sources = append(sources, k)
	}
	sort.Strings(sources)
	for _, src := range sources {
		s := stats[src]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d |\n", src, s.Fetched, s.Stage1, s.Apply, s.Stretch, s.Skip)
	}

	if len(triaged) > 0 {
		b.WriteString("\n### Triage Audit Log\n\n| Verdict | Company | Title | Location | Reason | Model |\n| :--- | :--- | :--- | :--- | :--- | :--- |\n")
		for _, j := range triaged {
			esc := func(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "|", "/") }
			fmt.Fprintf(&b, "| **%s** | %s | [%s](%s) | %s | %s | `%s` |\n",
				j.Verdict, esc(j.Company), esc(j.Title), j.URL, esc(j.Location), esc(j.Reason), j.ModelUsed)
		}
	}

	f, err := os.OpenFile(summaryPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		defer f.Close()
		_, _ = f.WriteString(b.String())
	}
}
