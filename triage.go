package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type TriageClient struct {
	apiKey     string
	models     []string
	exhausted  map[string]bool
	httpClient *http.Client
}

func newTriageClient(apiKey string, models []string) *TriageClient {
	return &TriageClient{
		apiKey:     apiKey,
		models:     models,
		exhausted:  make(map[string]bool),
		httpClient: &http.Client{Timeout: 45 * time.Second},
	}
}

func (tc *TriageClient) allModelsExhausted() bool {
	for _, m := range tc.models {
		if !tc.exhausted[m] {
			return false
		}
	}
	return true
}

func (tc *TriageClient) TriageBatch(batch []Job) (map[int]TriageResult, string, bool, error) {
	prompt := buildTriagePrompt(batch)

	var (
		body      []byte
		usedModel string
		lastErr   error
	)

	for _, model := range tc.models {
		if tc.exhausted[model] {
			continue
		}
		b, quotaHit, err := tc.callGeminiModel(model, prompt)
		if err == nil {
			body = b
			usedModel = model
			lastErr = nil
			break
		}
		lastErr = err
		if quotaHit {
			tc.exhausted[model] = true
			fmt.Printf("  Model %s daily quota exhausted — failing over to next model.\n", model)
		}
	}

	if lastErr != nil {
		return nil, "", tc.allModelsExhausted(), lastErr
	}

	results, err := parseTriageResponse(body)
	if err != nil {
		return nil, usedModel, false, err
	}
	return results, usedModel, false, nil
}

func buildTriagePrompt(batch []Job) string {
	var jobsBlock strings.Builder
	for idx, j := range batch {
		desc := cleanText(j.Description)
		if len(desc) > maxDescChars {
			desc = desc[:maxDescChars]
		}
		fmt.Fprintf(&jobsBlock, "--- JOB %d ---\nCompany: %s\nTitle: %s\nLocation: %s\nDescription: %s\n\n",
			idx, j.Company, j.Title, j.Location, desc)
	}

	return fmt.Sprintf(`Evaluate each job below for a remote-eligible Full-Stack / Backend Software Engineer based in Indonesia (Asia / Southeast Asia / APAC, UTC+7):
- Experience: ~2-3 years building software (production since 2024), CS undergrad graduating mid-2027.
- Core stack: TypeScript, JavaScript, Next.js, React, Node.js, Go, PHP/Laravel, PostgreSQL, MySQL, Redis, Docker.
- Work hours: Willing to work ANY timezone hours (including US/EU night shifts) if legal remote hiring from Indonesia is allowed.
- Compensation: Must be PAID (full-time, part-time, contract, or paid internship).

Strict classification rules:
- SKIP ONLY if:
1. Unpaid, volunteer, equity-only, or academic-credit-only.
2. Explicitly restricts hiring/residency/work-authorization to specific countries/regions excluding Indonesia (e.g., US-only, EU-only, UK-only, Canada-only, Australia-only, India-only, Japan-only, Thailand-only, Philippines-only, hybrid/on-site outside Indonesia). Do NOT skip "Asia Only", "APAC", or "Southeast Asia" roles—Indonesia is included.
3. Explicitly requires 5+ years of experience, Senior/Staff/Lead/Principal level, or fluency in a non-English language. Do NOT skip roles asking for 3-4 or 4+ years of experience—mark those STRETCH instead.
4. Core role is unrelated (mobile-only, DevOps/SRE-only, ML/data-only, Python-only, Ruby/Java/C#/.NET-only) or is primarily Product Management (writing specs/roadmaps) or QA rather than hands-on software engineering.
- APPLY if paid, 0-3 YoE (or no strict YoE floor), fits TypeScript/React/Next.js/Node.js/Go/Laravel/SQL, and explicitly allows worldwide, global, Asia, Southeast Asia, APAC, or Indonesia remote work.
- STRETCH if paid and fits the stack, and EITHER says "Remote" without specifying country eligibility OR asks for 3-4 or 4+ years of experience without requiring 5+ years or Senior/Staff/Lead level (or EST/PST/CET timezone overlap without a residency lock).

Return ONLY a JSON array with one object per job:
[{"id": 0, "verdict": "APPLY"|"STRETCH"|"SKIP", "reason": "max 15 words covering pay/location/YoE fit"}]

%s`, jobsBlock.String())
}

func (tc *TriageClient) callGeminiModel(model, prompt string) ([]byte, bool, error) {
	useThinking := !strings.Contains(strings.ToLower(model), "lite")
	body, quotaHit, err := tc.postGemini(model, prompt, useThinking)
	// If a model rejects thinkingConfig with 400, retry once without it
	if err != nil && useThinking && strings.Contains(err.Error(), "HTTP 400") && strings.Contains(strings.ToLower(err.Error()), "thinking") {
		return tc.postGemini(model, prompt, false)
	}
	return body, quotaHit, err
}

func (tc *TriageClient) postGemini(model, prompt string, includeThinking bool) ([]byte, bool, error) {
	genConfig := map[string]any{
		"responseMimeType": "application/json",
	}
	if includeThinking {
		genConfig["thinkingConfig"] = map[string]any{
			"thinkingLevel": "LOW",
		}
	}

	reqBody := map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]string{{"text": prompt}}},
		},
		"generationConfig": genConfig,
	}
	payload, _ := json.Marshal(reqBody)

	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", model, tc.apiKey)
	backoffs := []time.Duration{3 * time.Second, 8 * time.Second}
	var lastErr error

	for attempt := 0; attempt <= len(backoffs); attempt++ {
		req, err := http.NewRequest("POST", endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := tc.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("[%s] %w", model, err)
		} else {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return body, false, nil
			}
			bodyStr := string(body)
			lastErr = fmt.Errorf("[%s] HTTP %d: %s", model, resp.StatusCode, bodyStr)

			if resp.StatusCode == http.StatusTooManyRequests &&
				(strings.Contains(bodyStr, "PerDay") || strings.Contains(bodyStr, "per day")) {
				return nil, true, lastErr
			}
			// Fail over immediately on 400/401/403/404
			if resp.StatusCode != 429 && resp.StatusCode != 500 && resp.StatusCode != 502 && resp.StatusCode != 503 && resp.StatusCode != 504 {
				return nil, false, lastErr
			}
		}

		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	return nil, false, lastErr
}

func parseTriageResponse(body []byte) (map[int]TriageResult, error) {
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
		return nil, err
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("empty response from Gemini")
	}

	rawJSON := strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text)
	rawJSON = strings.TrimPrefix(rawJSON, "```json")
	rawJSON = strings.TrimPrefix(rawJSON, "```")
	rawJSON = strings.TrimSuffix(rawJSON, "```")
	rawJSON = strings.TrimSpace(rawJSON)

	var list []TriageResult
	if err := json.Unmarshal([]byte(rawJSON), &list); err != nil {
		return nil, fmt.Errorf("invalid JSON (%s): %w", rawJSON, err)
	}

	out := make(map[int]TriageResult, len(list))
	for _, r := range list {
		out[r.ID] = r
	}
	return out, nil
}
