package main

import (
	"html"
	"math/rand"
	"regexp"
	"strings"
	"unicode"
)

var (
	htmlTagRe = regexp.MustCompile(`<[^>]*>`)
	spaceRe   = regexp.MustCompile(`\s+`)
	goLangRe  = regexp.MustCompile(`\bGo\b`)
)

func cleanText(s string) string {
	s = html.UnescapeString(s)
	s = htmlTagRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func truncateEllipsis(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}

func headTailRunes(s string, head, tail int) string {
	r := []rune(s)
	if len(r) <= head+tail {
		return s
	}
	return string(r[:head]) + "\n...\n" + string(r[len(r)-tail:])
}

func stage1Filter(j Job) (bool, []string) {
	cleanDesc := cleanText(j.Description)
	rawCombined := j.Title + "\n" + j.Location + "\n" + cleanDesc

	titleLower := strings.ToLower(j.Title)
	locLower := strings.ToLower(j.Location)
	descLower := strings.ToLower(cleanDesc)
	combined := " " + titleLower + "\n" + locLower + "\n" + descLower + " "

	descClaimsGlobal := strings.Contains(descLower, "global remote") ||
		strings.Contains(descLower, "remote globally") ||
		strings.Contains(descLower, "remote worldwide") ||
		strings.Contains(descLower, "work from anywhere") ||
		strings.Contains(descLower, "anywhere in the world")

	if isBlockedLocation(j.Location) && !descClaimsGlobal {
		return false, nil
	}

	if hasCJK(j.Title) {
		return false, nil
	}

	hasRole := false
	for _, kw := range roleKeywords {
		if strings.Contains(titleLower, kw) {
			hasRole = true
			break
		}
	}
	// HN comments sometimes place the role in the body rather than the header line
	if !hasRole && (j.Source == "HN" || j.Source == "Jobgether") {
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
	if !seenTech["golang"] && goLangRe.MatchString(rawCombined) {
		seenTech["go"] = true
		matched = append(matched, "go")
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

func isBlockedLocation(loc string) bool {
	l := strings.ToLower(strings.TrimSpace(loc))
	if l == "" {
		return false
	}
	// Block explicit hybrid/onsite locations outside Indonesia
	if !strings.Contains(l, "indonesia") &&
		(strings.Contains(l, "hybrid") || strings.Contains(l, "on-site") || strings.Contains(l, "onsite")) {
		return true
	}
	// Explicit global/Indonesia-compatible location labels always pass
	if l == "anywhere" {
		return false
	}
	for _, ok := range []string{"worldwide", "global", "anywhere in the world", "indonesia", "apac", "asia"} {
		if strings.Contains(l, ok) {
			return false
		}
	}

	blockedPhrases := []string{
		"united states", "u.s.", "usa", "north america", "americas", "latam", "latin america",
		"canada", "mexico", "brazil", "united kingdom", "europe", "emea",
		"poland", "germany", "france", "spain", "ireland", "netherlands", "israel",
		"egypt", "cairo", "india", "bangalore", "bengaluru", "australia",
		"singapore", "thailand", "philippines", "malaysia",
		"san francisco", "new york", "london", "paris", "berlin", "atlanta",
		"japan", "tokyo", "korea", "seoul", "china", "taiwan", "hong kong",
	}
	for _, bad := range blockedPhrases {
		if strings.Contains(l, bad) {
			return true
		}
	}

	// Whole-word check for short codes so we don't match substrings
	for _, tok := range strings.FieldsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if tok == "us" || tok == "uk" || tok == "eu" {
			return true
		}
	}
	return false
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) ||
			unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) ||
			unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}