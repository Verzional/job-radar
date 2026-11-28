package main

import (
	"html"
	"math/rand"
	"regexp"
	"strings"
)

var (
	htmlTagRe = regexp.MustCompile(`<[^>]*>`)
	spaceRe   = regexp.MustCompile(`\s+`)
)

func cleanText(s string) string {
	s = html.UnescapeString(s)
	s = htmlTagRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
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
	// HN comments sometimes place the role in the body rather than the header line
	if !hasRole && j.Source == "HN" {
		for _, kw := range roleKeywords {
			if strings.Contains(descLower, kw) {
				hasRole = true
				break
			}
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
	seenTech := make(map[string]bool)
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

// prioritizeCandidates orders global/APAC + multi-stack matches first while
// shuffling inside each tier so no single company hogs early batches.
func prioritizeCandidates(candidates []Job) []Job {
	var tier1, tier2, tier3 []Job

	for _, j := range candidates {
		loc := strings.ToLower(j.Location)
		explicitGlobal := strings.Contains(loc, "worldwide") ||
			strings.Contains(loc, "global") ||
			strings.Contains(loc, "anywhere") ||
			strings.Contains(loc, "apac") ||
			strings.Contains(loc, "asia") ||
			strings.Contains(loc, "indonesia")

		switch {
		case explicitGlobal && len(j.MatchedTech) >= 2:
			tier1 = append(tier1, j)
		case explicitGlobal || len(j.MatchedTech) >= 2:
			tier2 = append(tier2, j)
		default:
			tier3 = append(tier3, j)
		}
	}

	shuffle := func(s []Job) {
		rand.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
	}
	shuffle(tier1)
	shuffle(tier2)
	shuffle(tier3)

	out := make([]Job, 0, len(candidates))
	out = append(out, tier1...)
	out = append(out, tier2...)
	out = append(out, tier3...)
	return out
}