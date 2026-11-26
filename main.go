package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"math/rand"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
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
}

type TriageResult struct {
	ID      int    `json:"id"`
	Verdict string `json:"verdict"` // APPLY, STRETCH, SKIP
	Reason  string `json:"reason"`
}

var (
	htmlTagRe    = regexp.MustCompile(`<[^>]*>`)
	spaceRe      = regexp.MustCompile(`\s+`)
	client       = &http.Client{Timeout: 20 * time.Second}
	geminiClient = &http.Client{Timeout: 60 * time.Second}

	// Target role keywords (must match at least one in the title)
	roleKeywords = []string{
		"full stack", "fullstack", "full-stack",
		"backend", "back end", "back-end",
		"software engineer", "software developer",
		"web developer", "product engineer", "founding engineer",
	}

	// Your core stack (must match at least one in title/description)
	stackKeywords = []string{
		"typescript", "node.js", "nodejs", "react", "next.js", "nextjs",
		"golang", " go ", "laravel", "php", "postgres", "postgresql", "mysql",
	}

	// Reject immediately if in title (paid internships are intentionally allowed)
	titleBlockers = []string{
		"senior", "sr.", "sr ", "staff", "principal", "lead", "architect",
		"manager", "director", "head of", "vp ", "chief",
		"devops", "sre", "site reliability", "platform engineer", "cloud engineer",
		"ios", "android", "mobile", "flutter", "react native",
		"qa ", "quality assurance", "sdet", "test engineer",
		"data scientist", "data engineer", "machine learning", "ml engineer",
		"security engineer", "embedded", "firmware", "blockchain", "web3", "solidity",
		"sales", "marketing", "designer", "recruiter", "support", 
		"ruby", "rails", "(java)", "java ", "spring", "kotlin",
		"c++", "c#", ".net", "(rust)", "rust ", "scala", "elixir",
		"salesforce", "sap ", "servicenow", "wordpress", "drupal",
	}

	// Reject immediately if found anywhere in title + location + description.
	// Deliberately avoids blocking timezone strings (EST/PST/CET) so global overlap roles pass.
	globalBlockers = []string{
		"5+ years", "5 years", "6+ years", "6 years", "7+ years", "7 years",
		"8+ years", "8 years", "10+ years",
		"unpaid", "volunteer", "academic credit only", "no compensation",
		"equity only", "equity-only", "commission only",
		"mandarin", "chinese speaking", "fluent in thai", "thai and english",
		"fluent in japanese", "jlpt", "fluent in korean", "fluent in german", "fluent in french",
		"us only", "u.s. only", "united states only", "us residents only",
		"must reside in the us", "must reside in the united states", "must be located in the us",
		"authorized to work in the united states", "work authorization in the us", "us work authorization",
		"remote - us", "remote (us)", "north america only", "americas only",
		"uk only", "must reside in the uk", "right to work in the uk",
		"eu only", "europe only", "emea only", "eu residents only",
		"canada only", "australia only", "india only", "latam only",
		"remote from the philippines", "philippines only",
		"right to work in malaysia", "on-site only", "onsite only",
	}

	greenhouseBoards = []string{
		// Verified global / remote-first tech & dev-tools
		"gitlab",            // GitLab (all-remote)
		"canonical",         // Canonical (home-based worldwide)
		"remotecom",         // Remote.com (globally remote)
		"automatticcareers", // Automattic / WordPress (globally distributed)
		"grafanalabs",       // Grafana Labs (remote-first)
		"vercel",            // Vercel (Next.js / TS core stack)
		"netlify",           // Netlify (fully distributed)
		"cloudflare",        // Cloudflare (global engineering hubs + remote)
		"planetscale",       // PlanetScale (remote Postgres/MySQL)
		"mattermost",        // Mattermost (remote-first Go/React/TS)
		"elastic",           // Elastic (distributed)
		"sourcegraph91",     // Sourcegraph (note the "91" suffix)
		"webflow",           // Webflow (remote-first)
		"bitwarden",         // Bitwarden (remote-first)
		"tailscale",         // Tailscale (Go/TS, distributed)
		"datadog",           // Datadog (observability / backend)
		"figma",             // Figma (TS/product engineering)
	}

	ashbyBoards = []string{
		// Verified global-remote & modern TS / Node / Go startups
		"supabase",     // Supabase (moved from Greenhouse -> Ashby; hires globally)
		"railway",      // Railway (explicitly Global remote)
		"resend",       // Resend (TS / Next.js / React)
		"Linear",       // Linear (capitalized slug)
		"n8n",          // n8n (moved to Ashby; TypeScript / Node.js)
		"triggerdev",   // Trigger.dev (TypeScript / Node.js)
		"buffer",       // Buffer (fully remote worldwide)
		"zapier",       // Zapier (all-remote, includes APAC)
		"duck-duck-go", // DuckDuckGo (remote worldwide)
		"clerk",        // Clerk (100% remote, TS / Next.js)
		"circle",       // Circle (fully remote worldwide)
		"deel",         // Deel (global remote hiring)
		"clickhouse",   // ClickHouse (also hosts Langfuse TS/Python openings)
		"elevenlabs",   // ElevenLabs (fast-growing AI, global remote)
		"replit",       // Replit (AI / dev tools)
		"Mintlify",     // Mintlify (capitalized slug)
		"convex-dev",   // Convex (TS / backend platform)
		"inngest",      // Inngest (Go + TypeScript / Next.js)
		"wynd-labs",    // Wynd Labs (fully remote TS / Go / Playwright, EST overlap)
		"dash0",        // Dash0 (React / TS / Go observability)
		"duna",         // Duna (Node.js / TS / Postgres)
		"dtact",        // DTACT (Go / Rust remote contractor)
		"airwallex",    // Airwallex (APAC / global fintech)
		"lumilens",     // Lumilens (Singapore)
		"bjakcareer",   // BJAK (SEA / Malaysia)
		"notion",       // Notion
		"perplexity",   // Perplexity
		"kraken",       // Kraken (remote-first)
		"ramp",         // Ramp
		"anyone-ai",    // Anyone AI
		"10xteam",      // 10x Team
	}

	// Keep empty until you spot an active jobs.lever.co/<slug> company
	leverBoards = []string{}
)

const (
	seenPath         = "seen.json"
	batchSize        = 10
	maxBatchesPerRun = 5
	seenTTL          = 90 * 24 * time.Hour
)

func main() {
	reset := flag.Bool("reset", false, "Clear seen.json history")
	flag.Parse()

	webhookURL := strings.TrimSpace(os.Getenv("DISCORD_WEBHOOK_URL"))
	geminiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	geminiModel := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if geminiModel == "" {
		geminiModel = "gemini-3.8-flash"
	}
	includeStretch := strings.ToLower(os.Getenv("INCLUDE_STRETCH")) != "false"

	seen := loadSeen(seenPath, *reset)
	pruneSeen(seen)

	var allJobs []Job
	allJobs = append(allJobs, fetchRemotive()...)
	allJobs = append(allJobs, fetchHimalayas()...)
	allJobs = append(allJobs, fetchJobicy()...)
	for _, b := range greenhouseBoards {
		allJobs = append(allJobs, fetchGreenhouse(b)...)
	}
	for _, b := range ashbyBoards {
		allJobs = append(allJobs, fetchAshby(b)...)
	}
	for _, b := range leverBoards {
		allJobs = append(allJobs, fetchLever(b)...)
	}

	fmt.Printf("Fetched %d total listings across all sources.\n", len(allJobs))

	var candidates []Job
	var matches []Job
	nowStr := time.Now().UTC().Format(time.RFC3339)

	for _, j := range allJobs {
		if j.URL == "" || seen[j.URL] != "" {
			continue
		}
		ok, matched := stage1Filter(j)
		if !ok {
			seen[j.URL] = nowStr
			continue
		}
		j.MatchedTech = matched
		candidates = append(candidates, j)
	}

	rand.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})

	fmt.Printf("Stage-1 survivors: %d new jobs to triage.\n", len(candidates))

	llmCalls := 0
	if geminiKey == "" {
		for _, j := range candidates {
			seen[j.URL] = nowStr
			j.Verdict = "APPLY"
			j.Reason = "Passed Stage-1 keyword & blocker filter"
			matches = append(matches, j)
		}
	} else {
		for i := 0; i < len(candidates) && llmCalls < maxBatchesPerRun; i += batchSize {
			end := i + batchSize
			if end > len(candidates) {
				end = len(candidates)
			}
			batch := candidates[i:end]

			if llmCalls > 0 {
				time.Sleep(5 * time.Second)
			}
			llmCalls++

			results, quotaHit, err := triageBatchWithGemini(geminiKey, geminiModel, batch)
			if err != nil {
				fmt.Printf("Gemini batch %d failed: %v\n", llmCalls, err)
				if quotaHit {
					fmt.Println("Daily quota exhausted — stopping further Gemini calls for this run.")
					break
				}
				continue
			}

			for idx, j := range batch {
				res, ok := results[idx]
				if !ok {
					continue
				}
				seen[j.URL] = nowStr
				j.Verdict = strings.ToUpper(strings.TrimSpace(res.Verdict))
				j.Reason = strings.TrimSpace(res.Reason)
				if j.Verdict == "APPLY" || (includeStretch && j.Verdict == "STRETCH") {
					matches = append(matches, j)
				}
			}
		}
	}

	saveSeen(seenPath, seen)
	fmt.Printf("Finished triage: %d matches to send (LLM calls: %d).\n", len(matches), llmCalls)

	if len(matches) == 0 {
		fmt.Println("No new matches today. Skipping Discord ping.")
		return
	}

	if webhookURL == "" {
		fmt.Println("DISCORD_WEBHOOK_URL not set. Printing matches to stdout:")
		for _, m := range matches {
			fmt.Printf("[%s] %s — %s (%s)\n  %s\n  %s\n\n", m.Verdict, m.Company, m.Title, m.Location, m.Reason, m.URL)
		}
		return
	}

	if err := sendDiscordDigest(webhookURL, matches); err != nil {
		fmt.Printf("Discord delivery failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Discord digest sent successfully.")
}

func stage1Filter(j Job) (bool, []string) {
	titleLower := strings.ToLower(j.Title)
	locLower := strings.ToLower(j.Location)
	descLower := strings.ToLower(cleanText(j.Description))
	combined := " " + titleLower + "\n" + locLower + "\n" + descLower + " "

	hasRole := false
	for _, kw := range roleKeywords {
		if strings.Contains(titleLower, kw) {
			hasRole = true
			break
		}
	}
	if !hasRole {
		return false, nil
	}

	for _, bad := range titleBlockers {
		if strings.Contains(titleLower, bad) {
			return false, nil
		}
	}

	for _, bad := range globalBlockers {
		if strings.Contains(combined, bad) {
			return false, nil
		}
	}

	var matched []string
	seenTech := map[string]bool{}
	for _, tech := range stackKeywords {
		if strings.Contains(combined, tech) {
			clean := strings.TrimSpace(tech)
			if !seenTech[clean] {
				seenTech[clean] = true
				matched = append(matched, clean)
			}
		}
	}
	if len(matched) == 0 {
		return false, nil
	}

	return true, matched
}

func triageBatchWithGemini(apiKey, model string, batch []Job) (map[int]TriageResult, bool, error) {
	var jobsBlock strings.Builder
	for idx, j := range batch {
		desc := cleanText(j.Description)
		if len(desc) > 2500 {
			desc = desc[:2500]
		}
		fmt.Fprintf(&jobsBlock, "--- JOB %d ---\nCompany: %s\nTitle: %s\nLocation: %s\nDescription: %s\n\n",
			idx, j.Company, j.Title, j.Location, desc)
	}

	prompt := fmt.Sprintf(`Evaluate each job below for a remote-eligible Full-Stack / Backend Software Engineer based in Indonesia (UTC+7):
- Experience: ~2-3 years building software (production since 2024), CS undergrad graduating mid-2027.
- Core stack: TypeScript, JavaScript, Next.js, React, Node.js, Go, PHP/Laravel, PostgreSQL, MySQL, Redis, Docker.
- Work hours: Willing to work ANY timezone hours (including US/EU night shifts) if legal remote hiring from Indonesia is allowed.
- Compensation: Must be PAID (full-time, part-time, contract, or paid internship).

Strict classification rules:
- SKIP if unpaid, volunteer, equity-only, or academic-credit-only.
- SKIP if it requires legal residency, work authorization, or physical presence in a specific non-Indonesia country (e.g., US-only, EU-only, UK-only, Philippines-only, hybrid/on-site outside Indonesia). Requiring "overlap with EST/PST/CET hours" WITHOUT a residency lock is ALLOWED.
- SKIP if it requires 4+ years of production experience, Senior/Staff/Lead level, or fluency in a non-English language (Mandarin, Thai, Japanese, Korean, German, etc.).
- APPLY if it's a paid junior/mid (0-3 YoE) Full-Stack/Backend/SWE role that allows remote work from Indonesia (worldwide/APAC/contractor-friendly) and fits the stack.
- STRETCH if stack & pay look good, but remote eligibility or experience level (e.g., 3-4 YoE) is slightly ambiguous.

Return ONLY a JSON array with one object per job:
[{"id": 0, "verdict": "APPLY"|"STRETCH"|"SKIP", "reason": "max 15 words covering pay/location/YoE fit"}]

%s`, jobsBlock.String())

	reqBody := map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]string{{"text": prompt}}},
		},
		"generationConfig": map[string]any{
			"responseMimeType": "application/json",
			"thinkingConfig": map[string]any{
				"thinkingLevel": "LOW",
			},
		},
	}

	payload, _ := json.Marshal(reqBody)
	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", model, apiKey)

	var body []byte
	var lastErr error
	backoffs := []time.Duration{4 * time.Second, 10 * time.Second, 20 * time.Second}

	for attempt := 0; attempt <= len(backoffs); attempt++ {
		req, err := http.NewRequest("POST", endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := geminiClient.Do(req)
		if err != nil {
			lastErr = err
		} else {
			body, _ = io.ReadAll(resp.Body)
			resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				lastErr = nil
				break
			}
			bodyStr := string(body)
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, bodyStr)

			// Daily quota exhausted: stop immediately instead of burning retries
			if resp.StatusCode == http.StatusTooManyRequests &&
				(strings.Contains(bodyStr, "PerDay") || strings.Contains(bodyStr, "per day")) {
				return nil, true, lastErr
			}
			// Non-transient client errors: don't retry
			if resp.StatusCode != 429 && resp.StatusCode != 500 && resp.StatusCode != 502 && resp.StatusCode != 503 && resp.StatusCode != 504 {
				return nil, false, lastErr
			}
		}

		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	if lastErr != nil {
		return nil, false, lastErr
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, false, err
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return nil, false, fmt.Errorf("empty response from Gemini")
	}

	rawJSON := strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text)
	rawJSON = strings.TrimPrefix(rawJSON, "```json")
	rawJSON = strings.TrimPrefix(rawJSON, "```")
	rawJSON = strings.TrimSuffix(rawJSON, "```")
	rawJSON = strings.TrimSpace(rawJSON)

	var list []TriageResult
	if err := json.Unmarshal([]byte(rawJSON), &list); err != nil {
		return nil, false, fmt.Errorf("invalid JSON (%s): %w", rawJSON, err)
	}

	out := make(map[int]TriageResult, len(list))
	for _, r := range list {
		out[r.ID] = r
	}
	return out, false, nil
}

// --- Discord Delivery ---

type DiscordEmbed struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Color       int    `json:"color"`
}

func sendDiscordDigest(webhookURL string, jobs []Job) error {
	dateLabel := time.Now().In(time.FixedZone("WIB", 7*3600)).Format("Mon, 02 Jan 2006")

	// Discord allows up to 10 embeds per webhook message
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
				loc = "Remote / Unspecified"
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
		resp, err := client.Do(req)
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

// --- Job Source Fetchers ---

func fetchRemotive() []Job {
	body, err := getBytes("https://remotive.com/api/remote-jobs?category=software-dev&limit=100")
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title       string `json:"title"`
			Company     string `json:"company_name"`
			URL         string `json:"url"`
			Location    string `json:"candidate_required_location"`
			Description string `json:"description"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		out = append(out, Job{
			Source: "Remotive", Company: it.Company, Title: it.Title,
			Location: it.Location, URL: it.URL, Description: it.Description,
		})
	}
	return out
}

func fetchHimalayas() []Job {
	body, err := getBytes("https://himalayas.app/jobs/api?limit=100")
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title        string   `json:"title"`
			Company      string   `json:"companyName"`
			Link         string   `json:"applicationLink"`
			GUID         string   `json:"guid"`
			Restrictions []string `json:"locationRestrictions"`
			Seniority    []string `json:"seniority"`
			Description  string   `json:"description"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		u := it.Link
		if u == "" {
			u = it.GUID
		}
		loc := "Worldwide"
		if len(it.Restrictions) > 0 {
			loc = strings.Join(it.Restrictions, ", ")
		}
		title := it.Title
		if len(it.Seniority) > 0 {
			title += " (" + strings.Join(it.Seniority, "/") + ")"
		}
		out = append(out, Job{
			Source: "Himalayas", Company: it.Company, Title: title,
			Location: loc, URL: u, Description: it.Description,
		})
	}
	return out
}

func fetchJobicy() []Job {
	body, err := getBytes("https://jobicy.com/api/v2/remote-jobs?count=50&industry=dev")
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title       string `json:"jobTitle"`
			Company     string `json:"companyName"`
			URL         string `json:"url"`
			Geo         string `json:"jobGeo"`
			Level       string `json:"jobLevel"`
			Description string `json:"jobDescription"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		title := it.Title
		if it.Level != "" && strings.ToLower(it.Level) != "any" {
			title += " (" + it.Level + ")"
		}
		out = append(out, Job{
			Source: "Jobicy", Company: it.Company, Title: title,
			Location: it.Geo, URL: it.URL, Description: it.Description,
		})
	}
	return out
}

func fetchGreenhouse(board string) []Job {
	body, err := getBytes(fmt.Sprintf("https://boards-api.greenhouse.io/v1/boards/%s/jobs?content=true", board))
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title    string `json:"title"`
			URL      string `json:"absolute_url"`
			Content  string `json:"content"`
			Location struct {
				Name string `json:"name"`
			} `json:"location"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		out = append(out, Job{
			Source: "Greenhouse", Company: board, Title: it.Title,
			Location: it.Location.Name, URL: it.URL, Description: it.Content,
		})
	}
	return out
}

func fetchAshby(board string) []Job {
	body, err := getBytes(fmt.Sprintf("https://api.ashbyhq.com/posting-api/job-board/%s", board))
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title       string `json:"title"`
			Location    string `json:"location"`
			IsRemote    bool   `json:"isRemote"`
			JobURL      string `json:"jobUrl"`
			Description string `json:"descriptionPlain"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		locLower := strings.ToLower(it.Location)
		if !it.IsRemote && !strings.Contains(locLower, "remote") && !strings.Contains(locLower, "global") && !strings.Contains(locLower, "anywhere") {
			continue
		}
		out = append(out, Job{
			Source: "Ashby", Company: board, Title: it.Title,
			Location: it.Location, URL: it.JobURL, Description: it.Description,
		})
	}
	return out
}

func fetchLever(board string) []Job {
	body, err := getBytes(fmt.Sprintf("https://api.lever.co/v0/postings/%s?mode=json", board))
	if err != nil {
		return nil
	}
	var items []struct {
		Title         string `json:"text"`
		URL           string `json:"hostedUrl"`
		Description   string `json:"descriptionPlain"`
		WorkplaceType string `json:"workplaceType"`
		Categories    struct {
			Location string `json:"location"`
		} `json:"categories"`
	}
	if json.Unmarshal(body, &items) != nil {
		return nil
	}
	var out []Job
	for _, it := range items {
		locLower := strings.ToLower(it.Categories.Location)
		if strings.ToLower(it.WorkplaceType) != "remote" && !strings.Contains(locLower, "remote") {
			continue
		}
		out = append(out, Job{
			Source: "Lever", Company: board, Title: it.Title,
			Location: it.Categories.Location, URL: it.URL, Description: it.Description,
		})
	}
	return out
}

// --- Utilities ---

func getBytes(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; PersonalJobRadar/1.0)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func cleanText(s string) string {
	s = html.UnescapeString(s)
	s = htmlTagRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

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
