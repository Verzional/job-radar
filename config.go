package main

var (
	// Accuracy-first ladder (separate RPD buckets; override via GEMINI_MODELS for Lite-first)
	defaultGeminiModels = []string{
		"gemini-3.8-flash",
		"gemini-4-hydrogen",
		"gemini-3.5-flash-lite",
		"gemini-3.1-flash-lite",
		"gemini-3.6-flash",
	}

	// Target role keywords (must match at least one in the title)
	roleKeywords = []string{
		"full stack", "fullstack", "full-stack",
		"backend", "back end", "back-end",
		"software engineer", "software developer",
		"web developer", "product engineer", "founding engineer",
		"typescript developer", "javascript developer",
		"golang developer", "go developer",
		"node.js developer", "nodejs developer",
		"react developer", "next.js developer",
	}

	// Core stack (case-insensitive; standalone "Go" is matched case-sensitively in filter.go)
	stackKeywords = []string{
		"typescript", "node.js", "nodejs", "react", "next.js", "nextjs",
		"golang", "laravel", "php", "postgres", "postgresql", "mysql",
	}

	titleBlockers = []string{
		"senior", "sr.", "sr ", "staff", "principal", "lead", "architect",
		"manager", "director", "head of", "vp ", "chief", "(pm)",
		"devops", "sre", "site reliability", "platform engineer", "cloud engineer",
		"ios", "android", "mobile", "flutter", "react native",
		"qa ", "quality assurance", "sdet", "test engineer",
		"data scientist", "data engineer", "machine learning", "ml engineer",
		"security engineer", "embedded", "firmware", "blockchain", "web3", "solidity",
		"ruby", "rails", "(java)", "java ", "spring", "kotlin",
		"c++", "c#", ".net", "(rust)", "rust ", "scala", "elixir",
		"salesforce", "sap ", "servicenow", "wordpress", "drupal",
		"sales", "marketing", "designer", "recruiter", "support",
	}

	globalBlockers = []string{
		"5+ years", "at least 5 years", "minimum 5 years", "minimum of 5 years",
		"5-7 years", "5-8 years", "5-10 years",
		"6+ years", "at least 6 years", "minimum 6 years",
		"7+ years", "at least 7 years", "8+ years", "10+ years",
		"unpaid", "volunteer", "academic credit only", "no compensation",
		"equity only", "equity-only", "commission only",
		"product management experience",
		"mandarin", "chinese speaking", "fluent in thai", "thai and english",
		"fluent in japanese", "jlpt", "fluent in korean", "fluent in german", "fluent in french",
		"us only", "u.s. only", "usa only", "united states only", "us residents only",
		"must reside in the us", "must reside in the united states", "must be located in the us",
		"based in the us", "based in the united states", "anywhere in the united states",
		"based anywhere in the united states or canada", "united states & canada",
		"authorized to work in the united states", "work authorization in the us", "us work authorization",
		"remote - us", "remote (us", "remote: united states", "north america only", "americas only",
		"uk only", "must reside in the uk", "right to work in the uk", "based in the uk", "remote - uk", "remote (uk",
		"eu only", "europe only", "emea only", "eu residents only", "based in europe",
		"anywhere in europe", "remote - europe", "remote (eu", "remote - germany", "remote - ireland", "remote - poland",
		"canada only", "based in canada", "remote - canada", "remote (canada", "remote: canada",
		"australia only", "based in australia", "remote - australia", "oceania only",
		"india only", "latam only", "latin america only", "africa only", "remote - mexico",
		"based in thailand", "thailand only",
		"remote from the philippines", "philippines only",
		"right to work in malaysia", "singapore only", "based in singapore", "remote - singapore",
		"on-site only", "onsite only",
	}

	greenhouseBoards = []BoardConfig{
		{Slug: "gitlab", AllRemote: true},
		{Slug: "remotecom", AllRemote: true},
		{Slug: "automatticcareers", AllRemote: true},
		{Slug: "grafanalabs", AllRemote: false},
		{Slug: "netlify", AllRemote: true},
		{Slug: "planetscale", AllRemote: false},
		{Slug: "mattermost", AllRemote: true},
		{Slug: "sourcegraph91", AllRemote: true},
		{Slug: "webflow", AllRemote: false},
		{Slug: "bitwarden", AllRemote: true},
		{Slug: "tailscale", AllRemote: false},
	}

	ashbyBoards = []string{
		"supabase",
		"railway",
		"resend",
		"Linear",
		"n8n",
		"triggerdev",
		"buffer",
		"zapier",
		"duck-duck-go",
		"clerk",
		"circle",
		"deel",
		"clickhouse",
		"elevenlabs",
		"Mintlify",
		"convex-dev",
		"inngest",
		"wynd-labs",
		"dash0",
		"duna",
		"dtact",
		"10xteam",
		"tailor",
		"g2i",
		"firecrawl",
		"Sanity",
		"Neon",
		"modal",
		"trust-wallet",
		"coder",
		"workos",
		"retell-ai",
	}

	// Remote-first / contractor-friendly Workable boards (fetched sequentially to respect WAF)
	workableBoards = []string{
		"pearltalent",
		"stackbuilders",
		"robusta",
	}

	// Remote-friendly Recruitee boards
	recruiteeBoards = []string{
		"curotec",
		"spro",
		"resourcefultalentgroup",
	}

	// Add verified global-remote jobs.lever.co/<slug> boards here anytime
	leverBoards = []string{}
)