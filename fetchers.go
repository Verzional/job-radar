package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var httpClient = &http.Client{Timeout: 20 * time.Second}

func sourcePriority(src string) int {
	switch src {
	case "Greenhouse", "Ashby", "Workable", "Recruitee", "Lever":
		return 2 // Prefer direct ATS boards over aggregators
	default:
		return 1
	}
}

func normalizeKeyPart(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func dedupeKey(company, title string) string {
	if strings.EqualFold(strings.TrimSpace(company), "HN Startup") {
		return ""
	}
	c := normalizeKeyPart(company)
	t := normalizeKeyPart(title)
	if c == "" || t == "" {
		return ""
	}
	return c + "|" + t
}

func fetchAllSources() ([]Job, map[string]*SourceStat) {
	type task func() []Job
	var tasks []task

	// Aggregators & community feeds
	tasks = append(tasks,
		fetchRemotive,
		fetchHimalayas,
		fetchJobicy,
		fetchWeWorkRemotely,
		fetchRemoteOK,
		fetchWorkingNomads,
		fetchHNHiring,
		fetchJobgether,
	)

	// Direct ATS boards
	for _, b := range greenhouseBoards {
		board := b
		tasks = append(tasks, func() []Job { return fetchGreenhouse(board) })
	}
	for _, s := range ashbyBoards {
		slug := s
		tasks = append(tasks, func() []Job { return fetchAshby(slug) })
	}
	for _, s := range recruiteeBoards {
		slug := s
		tasks = append(tasks, func() []Job { return fetchRecruitee(slug) })
	}
	for _, s := range leverBoards {
		slug := s
		tasks = append(tasks, func() []Job { return fetchLever(slug) })
	}
	// Run all Workable boards sequentially inside one task so its WAF never sees bursts
	if len(workableBoards) > 0 {
		tasks = append(tasks, func() []Job {
			var out []Job
			for i, slug := range workableBoards {
				if i > 0 {
					time.Sleep(1 * time.Second)
				}
				out = append(out, fetchWorkable(slug)...)
			}
			return out
		})
	}

	// Bounded concurrency pool (8 workers)
	const workers = 8
	ch := make(chan task, len(tasks))
	for _, t := range tasks {
		ch <- t
	}
	close(ch)

	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		allJobs []Job
		seenURL = make(map[string]bool)
		byKey   = make(map[string]int)
		stats   = make(map[string]*SourceStat)
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for fn := range ch {
				jobs := fn()
				if len(jobs) == 0 {
					continue
				}
				mu.Lock()
				for _, j := range jobs {
					u := strings.TrimSpace(j.URL)
					if u == "" || seenURL[u] {
						continue
					}
					seenURL[u] = true
					j.URL = u

					if key := dedupeKey(j.Company, j.Title); key != "" {
						if idx, exists := byKey[key]; exists {
							if sourcePriority(j.Source) > sourcePriority(allJobs[idx].Source) {
								stats[allJobs[idx].Source].Fetched--
								allJobs[idx] = j
								if stats[j.Source] == nil {
									stats[j.Source] = &SourceStat{}
								}
								stats[j.Source].Fetched++
							}
							continue
						}
						byKey[key] = len(allJobs)
					}

					allJobs = append(allJobs, j)
					if stats[j.Source] == nil {
						stats[j.Source] = &SourceStat{}
					}
					stats[j.Source].Fetched++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	return allJobs, stats
}

func isRemoteLocation(loc string) bool {
	l := strings.ToLower(loc)
	return strings.Contains(l, "remote") ||
		strings.Contains(l, "global") ||
		strings.Contains(l, "worldwide") ||
		strings.Contains(l, "anywhere") ||
		strings.Contains(l, "apac") ||
		strings.Contains(l, "distributed")
}

// --- Aggregators & Community Sources ---

func fetchRemotive() []Job {
	body, err := getBytes("https://remotive.com/api/remote-jobs?category=software-dev&limit=100")
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title           string          `json:"title"`
			Company         string          `json:"company_name"`
			URL             string          `json:"url"`
			Location        string          `json:"candidate_required_location"`
			Description     string          `json:"description"`
			PublicationDate json.RawMessage `json:"publication_date"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		if isTooOld(it.PublicationDate) {
			continue
		}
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
			Title        string          `json:"title"`
			Company      string          `json:"companyName"`
			Link         string          `json:"applicationLink"`
			GUID         string          `json:"guid"`
			Restrictions []string        `json:"locationRestrictions"`
			Seniority    []string        `json:"seniority"`
			Description  string          `json:"description"`
			PubDate      json.RawMessage `json:"pubDate"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		if isTooOld(it.PubDate) {
			continue
		}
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
			Title       string          `json:"jobTitle"`
			Company     string          `json:"companyName"`
			URL         string          `json:"url"`
			Geo         string          `json:"jobGeo"`
			Level       string          `json:"jobLevel"`
			Description string          `json:"jobDescription"`
			PubDate     json.RawMessage `json:"pubDate"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		if isTooOld(it.PubDate) {
			continue
		}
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

func fetchWeWorkRemotely() []Job {
	feeds := []string{
		"https://weworkremotely.com/categories/remote-full-stack-programming-jobs.rss",
		"https://weworkremotely.com/categories/remote-back-end-programming-jobs.rss",
	}

	var out []Job
	for _, feedURL := range feeds {
		body, err := getBytes(feedURL)
		if err != nil {
			continue
		}
		var rss struct {
			Channel struct {
				Items []struct {
					Title       string `xml:"title"`
					Link        string `xml:"link"`
					Region      string `xml:"region"`
					PubDate     string `xml:"pubDate"`
					Description string `xml:"description"`
				} `xml:"item"`
			} `xml:"channel"`
		}
		if xml.Unmarshal(body, &rss) != nil {
			continue
		}
		for _, it := range rss.Channel.Items {
			if isTooOldString(it.PubDate) {
				continue
			}
			company, title, found := strings.Cut(it.Title, ":")
			if !found {
				company = "WeWorkRemotely"
				title = it.Title
			}
			loc := strings.TrimSpace(it.Region)
			if loc == "" {
				loc = "Remote"
			}
			out = append(out, Job{
				Source:      "WWR",
				Company:     strings.TrimSpace(company),
				Title:       strings.TrimSpace(title),
				Location:    loc,
				URL:         strings.TrimSpace(it.Link),
				Description: it.Description,
			})
		}
	}
	return out
}

func fetchRemoteOK() []Job {
	body, err := getBytes("https://remoteok.com/api")
	if err != nil {
		return nil
	}
	var items []struct {
		Company     string          `json:"company"`
		Position    string          `json:"position"`
		Location    string          `json:"location"`
		URL         string          `json:"url"`
		ApplyURL    string          `json:"apply_url"`
		Description string          `json:"description"`
		Tags        []string        `json:"tags"`
		Date        json.RawMessage `json:"date"`
		Epoch       json.RawMessage `json:"epoch"`
	}
	if json.Unmarshal(body, &items) != nil {
		return nil
	}
	var out []Job
	for _, it := range items {
		// Element 0 is RemoteOK's legal metadata object (empty Position/URL)
		if it.Position == "" || (it.URL == "" && it.ApplyURL == "") {
			continue
		}
		if isTooOld(it.Epoch) || isTooOld(it.Date) {
			continue
		}
		u := it.URL
		if u == "" {
			u = it.ApplyURL
		}
		loc := it.Location
		if loc == "" {
			loc = "Worldwide"
		}
		desc := it.Description
		if len(it.Tags) > 0 {
			desc += "\nTags: " + strings.Join(it.Tags, ", ")
		}
		out = append(out, Job{
			Source: "RemoteOK", Company: it.Company, Title: it.Position,
			Location: loc, URL: u, Description: desc,
		})
	}
	return out
}

func fetchWorkingNomads() []Job {
	body, err := getBytes("https://www.workingnomads.com/api/exposed_jobs/")
	if err != nil {
		return nil
	}
	var items []struct {
		Title       string          `json:"title"`
		Company     string          `json:"company_name"`
		Category    string          `json:"category_name"`
		Location    string          `json:"location"`
		Tags        string          `json:"tags"`
		URL         string          `json:"url"`
		Description string          `json:"description"`
		PubDate     json.RawMessage `json:"pub_date"`
	}
	if json.Unmarshal(body, &items) != nil {
		return nil
	}
	var out []Job
	for _, it := range items {
		if !strings.Contains(strings.ToLower(it.Category), "dev") {
			continue
		}
		if isTooOld(it.PubDate) {
			continue
		}
		desc := it.Description
		if it.Tags != "" {
			desc += "\nTags: " + it.Tags
		}
		out = append(out, Job{
			Source: "WorkingNomads", Company: it.Company, Title: it.Title,
			Location: it.Location, URL: it.URL, Description: desc,
		})
	}
	return out
}

func fetchHNHiring() []Job {
	searchBody, err := getBytes("https://hn.algolia.com/api/v1/search_by_date?tags=ask_hn,author_whoishiring&hitsPerPage=10")
	if err != nil {
		return nil
	}
	var searchResp struct {
		Hits []struct {
			ObjectID   string          `json:"objectID"`
			Title      string          `json:"title"`
			CreatedAtI json.RawMessage `json:"created_at_i"`
		} `json:"hits"`
	}
	if json.Unmarshal(searchBody, &searchResp) != nil {
		return nil
	}

	var storyID string
	for _, h := range searchResp.Hits {
		if strings.Contains(strings.ToLower(h.Title), "who is hiring") {
			if isTooOld(h.CreatedAtI) {
				continue
			}
			storyID = h.ObjectID
			break
		}
	}
	if storyID == "" {
		return nil
	}

	itemBody, err := getBytes("https://hn.algolia.com/api/v1/items/" + storyID)
	if err != nil {
		return nil
	}
	var story struct {
		Children []struct {
			ID         int             `json:"id"`
			Text       string          `json:"text"`
			CreatedAtI json.RawMessage `json:"created_at_i"`
		} `json:"children"`
	}
	if json.Unmarshal(itemBody, &story) != nil {
		return nil
	}

	var out []Job
	for _, c := range story.Children {
		if c.Text == "" || isTooOld(c.CreatedAtI) {
			continue
		}
		plain := cleanText(c.Text)

		plainLower := strings.ToLower(plain)
		if !strings.Contains(plainLower, "remote") {
			continue
		}
		if strings.HasPrefix(plainLower, "location:") ||
			strings.Contains(plainLower, "seeking freelance") ||
			strings.Contains(plainLower, "seeking work") ||
			strings.Contains(plainLower, "willing to relocate:") ||
			strings.Contains(plainLower, "résumé/cv:") ||
			strings.Contains(plainLower, "resume/cv:") {
			continue
		}

		// HN job ads put "Company | Role | Location | REMOTE" before the first <p>
		firstPara, _, _ := strings.Cut(c.Text, "<p>")
		header := cleanText(firstPara)
		headerLower := strings.ToLower(header)
		if (strings.Contains(headerLower, "onsite") ||
			strings.Contains(headerLower, "on-site") ||
			strings.Contains(headerLower, "hybrid")) &&
			!strings.Contains(headerLower, "or remote") &&
			!strings.Contains(headerLower, "remote or") &&
			!strings.Contains(headerLower, "remote ok") &&
			!strings.Contains(headerLower, "remote/onsite") &&
			!strings.Contains(headerLower, "onsite/remote") {
			continue
		}

		parts := strings.Split(header, "|")
		company := "HN Startup"
		title := header
		if len(parts) >= 2 {
			company = strings.TrimSpace(parts[0])
			title = strings.TrimSpace(strings.Join(parts[1:], " | "))
		}
		company = truncateRunes(company, 60)
		title = truncateRunes(title, 140)
		out = append(out, Job{
			Source:      "HN",
			Company:     company,
			Title:       title,
			Location:    "Remote (HN)",
			URL:         fmt.Sprintf("https://news.ycombinator.com/item?id=%d", c.ID),
			Description: plain,
		})
	}
	return out
}

// --- Direct ATS Fetchers ---

func fetchGreenhouse(board BoardConfig) []Job {
	body, err := getBytes(fmt.Sprintf("https://boards-api.greenhouse.io/v1/boards/%s/jobs?content=true", board.Slug))
	if err != nil {
		return nil
	}
	var resp struct {
		Jobs []struct {
			Title          string          `json:"title"`
			URL            string          `json:"absolute_url"`
			Content        string          `json:"content"`
			UpdatedAt      json.RawMessage `json:"updated_at"`
			FirstPublished json.RawMessage `json:"first_published"`
			Location       struct {
				Name string `json:"name"`
			} `json:"location"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		if t, ok := parseRawTime(it.UpdatedAt); ok {
			if time.Since(t) > maxJobAge {
				continue
			}
		} else if isTooOld(it.FirstPublished) {
			continue
		}
		if !board.AllRemote && !isRemoteLocation(it.Location.Name) {
			continue
		}
		out = append(out, Job{
			Source: "Greenhouse", Company: board.Slug, Title: it.Title,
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
			Title              string `json:"title"`
			Location           string `json:"location"`
			SecondaryLocations []struct {
				Location string `json:"location"`
			} `json:"secondaryLocations"`
			IsRemote      bool            `json:"isRemote"`
			IsListed      *bool           `json:"isListed"`
			WorkplaceType string          `json:"workplaceType"`
			PublishedAt   json.RawMessage `json:"publishedAt"`
			JobURL        string          `json:"jobUrl"`
			Description   string          `json:"descriptionPlain"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Jobs {
		if it.IsListed != nil && !*it.IsListed {
			continue
		}
		if isTooOld(it.PublishedAt) {
			continue
		}
		wt := strings.ToLower(strings.TrimSpace(it.WorkplaceType))
		if wt != "" && wt != "remote" {
			continue
		}

		var locs []string
		if s := strings.TrimSpace(it.Location); s != "" {
			locs = append(locs, s)
		}
		for _, sec := range it.SecondaryLocations {
			if s := strings.TrimSpace(sec.Location); s != "" {
				locs = append(locs, s)
			}
		}
		fullLoc := strings.Join(locs, " / ")

		if wt != "remote" && !it.IsRemote && !isRemoteLocation(fullLoc) {
			continue
		}
		out = append(out, Job{
			Source: "Ashby", Company: board, Title: it.Title,
			Location: fullLoc, URL: it.JobURL, Description: it.Description,
		})
	}
	return out
}

func fetchWorkable(board string) []Job {
	body, err := getBytes(fmt.Sprintf("https://apply.workable.com/api/v1/widget/accounts/%s?details=true", board))
	if err != nil {
		return nil
	}
	var resp struct {
		Name string `json:"name"`
		Jobs []struct {
			Title         string          `json:"title"`
			Shortcode     string          `json:"shortcode"`
			URL           string          `json:"url"`
			City          string          `json:"city"`
			Country       string          `json:"country"`
			Telecommuting bool            `json:"telecommuting"`
			Description   string          `json:"description"`
			PublishedOn   json.RawMessage `json:"published_on"`
			CreatedAt     json.RawMessage `json:"created_at"`
		} `json:"jobs"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	company := resp.Name
	if company == "" {
		company = board
	}
	// Workable repeats shortcodes across locations; deduplicate by shortcode
	byCode := make(map[string]Job)
	var order []string
	for _, it := range resp.Jobs {
		if !it.Telecommuting {
			continue
		}
		if t, ok := parseRawTime(it.PublishedOn); ok {
			if time.Since(t) > maxJobAge {
				continue
			}
		} else if isTooOld(it.CreatedAt) {
			continue
		}
		locParts := []string{}
		if it.City != "" {
			locParts = append(locParts, it.City)
		}
		if it.Country != "" {
			locParts = append(locParts, it.Country)
		}
		loc := "Remote"
		if len(locParts) > 0 {
			loc = "Remote (" + strings.Join(locParts, ", ") + ")"
		}
		if existing, ok := byCode[it.Shortcode]; ok {
			if !strings.Contains(existing.Location, loc) {
				existing.Location += " / " + loc
				byCode[it.Shortcode] = existing
			}
			continue
		}
		order = append(order, it.Shortcode)
		byCode[it.Shortcode] = Job{
			Source: "Workable", Company: company, Title: it.Title,
			Location: loc, URL: it.URL, Description: it.Description,
		}
	}
	out := make([]Job, 0, len(order))
	for _, code := range order {
		out = append(out, byCode[code])
	}
	return out
}

func fetchRecruitee(board string) []Job {
	body, err := getBytes(fmt.Sprintf("https://%s.recruitee.com/api/offers", board))
	if err != nil {
		return nil
	}
	var resp struct {
		Offers []struct {
			Title        string          `json:"title"`
			CareersURL   string          `json:"careers_url"`
			Location     string          `json:"location"`
			Remote       bool            `json:"remote"`
			Description  string          `json:"description"`
			Requirements string          `json:"requirements"`
			PublishedAt  json.RawMessage `json:"published_at"`
			CreatedAt    json.RawMessage `json:"created_at"`
		} `json:"offers"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	var out []Job
	for _, it := range resp.Offers {
		if !it.Remote && !isRemoteLocation(it.Location) {
			continue
		}
		if t, ok := parseRawTime(it.PublishedAt); ok {
			if time.Since(t) > maxJobAge {
				continue
			}
		} else if isTooOld(it.CreatedAt) {
			continue
		}
		out = append(out, Job{
			Source:      "Recruitee",
			Company:     board,
			Title:       it.Title,
			Location:    it.Location,
			URL:         it.CareersURL,
			Description: it.Description + "\n" + it.Requirements,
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
		Title         string          `json:"text"`
		URL           string          `json:"hostedUrl"`
		Description   string          `json:"descriptionPlain"`
		WorkplaceType string          `json:"workplaceType"`
		CreatedAt     json.RawMessage `json:"createdAt"`
		Categories    struct {
			Location string `json:"location"`
		} `json:"categories"`
	}
	if json.Unmarshal(body, &items) != nil {
		return nil
	}
	var out []Job
	for _, it := range items {
		if isTooOld(it.CreatedAt) {
			continue
		}
		if strings.ToLower(it.WorkplaceType) != "remote" && !isRemoteLocation(it.Categories.Location) {
			continue
		}
		out = append(out, Job{
			Source: "Lever", Company: board, Title: it.Title,
			Location: it.Categories.Location, URL: it.URL, Description: it.Description,
		})
	}
	return out
}

func fetchJobgether() []Job {
	keywords := []string{
		"typescript",
		"node.js",
		"react",
		"next.js",
		"golang",
		"laravel",
	}

	seenID := make(map[string]bool)
	var out []Job

	for i, kw := range keywords {
		if i > 0 {
			time.Sleep(1 * time.Second)
		}

		params := url.Values{}
		params.Set("keyword", kw)
		params.Set("locations", "anywhere,indonesia")
		params.Set("experience", "entry-level-graduate,junior-1-2-years,mid-level-2-5-years")
		params.Set("remoteType", "full-remote")
		params.Set("sort", "date")
		params.Set("limit", "25")

		body, err := getBytes("https://jobgether.com/api/v1/jobs?" + params.Encode())
		if err != nil {
			continue
		}

		var resp struct {
			Jobs []struct {
				ID           string   `json:"id"`
				Title        string   `json:"title"`
				Company      string   `json:"company"`
				URL          string   `json:"url"`
				Location     string   `json:"location"`
				Remote       string   `json:"remote"`
				ContractType string   `json:"contractType"`
				Experience   string   `json:"experience"`
				JobFunctions []string `json:"jobFunctions"`
				PostedAt     string   `json:"postedAt"`
			} `json:"jobs"`
		}
		if json.Unmarshal(body, &resp) != nil {
			continue
		}

		for _, it := range resp.Jobs {
			if it.ID == "" || seenID[it.ID] || it.URL == "" {
				continue
			}
			// Jobgether listings must have a valid recent timestamp
			if t, ok := parseTimeString(it.PostedAt); !ok || time.Since(t) > maxJobAge {
				continue
			}
			seenID[it.ID] = true

			desc := fmt.Sprintf(
				"Functions: %s | Experience: %s | Contract: %s | Remote: %s | Posted: %s | Matched query: %s (Summary-only listing from Jobgether API; full JD on link.)",
				strings.Join(it.JobFunctions, ", "),
				it.Experience,
				it.ContractType,
				it.Remote,
				it.PostedAt,
				kw,
			)

			out = append(out, Job{
				Source:      "Jobgether",
				Company:     it.Company,
				Title:       it.Title,
				Location:    it.Location,
				URL:         it.URL,
				Description: desc,
			})
		}
	}

	return out
}

// --- Freshness & HTTP Helpers ---

func parseTimeString(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		return unixToTime(int64(f)), true
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05 MST",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02",
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		time.RFC822Z,
		time.RFC822,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseRawTime(raw json.RawMessage) (time.Time, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return time.Time{}, false
	}
	if strings.HasPrefix(s, "\"") {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return time.Time{}, false
		}
		return parseTimeString(str)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		return unixToTime(int64(f)), true
	}
	return time.Time{}, false
}

func unixToTime(ts int64) time.Time {
	if ts > 1_000_000_000_000 {
		ts /= 1000 // normalize milliseconds to seconds
	}
	return time.Unix(ts, 0).UTC()
}

func isTooOld(raw json.RawMessage) bool {
	t, ok := parseRawTime(raw)
	return ok && time.Since(t) > maxJobAge
}

func isTooOldString(s string) bool {
	t, ok := parseTimeString(s)
	return ok && time.Since(t) > maxJobAge
}

func getBytes(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; PersonalJobRadar/2.0)")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}