# job-radar

[![Go](https://img.shields.io/github/go-mod/go-version/Verzional/job-radar?style=flat-square&color=00ADD8)](go.mod)
[![Last Commit](https://img.shields.io/github/last-commit/Verzional/job-radar?style=flat-square&color=blue)](https://github.com/Verzional/job-radar/commits/main)

Zero-dependency Go job aggregator and **Gemini AI** triage pipeline for remote engineering roles.

![Job Radar Discord digest](assets/preview.svg)

## Quick Start

Requires **Go 1.22+** (standard library only).

### Dry Run (Stage-1 Filters Only)

```sh
go run . -dry-run -reset
```

### Dry Run with Gemini Triage

```sh
GEMINI_API_KEY="your-key" go run . -dry-run -reset
```

### Production Run (Triage + Discord + Persist State)

```sh
export GEMINI_API_KEY="your-key"
export DISCORD_WEBHOOK_URL="[https://discord.com/api/webhooks/](https://discord.com/api/webhooks/)..."
go run .
```

## Configuration

### CLI Flags

| Flag       | Default | Behavior                                                                |
| :--------- | :------ | :---------------------------------------------------------------------- |
| `-dry-run` | `false` | Logs verdicts to stdout without mutating `seen.json` or calling Discord |
| `-reset`   | `false` | Ignores existing `seen.json` history for the current run                |

### Environment Variables

| Variable              | Default            | Behavior                                                               |
| :-------------------- | :----------------- | :--------------------------------------------------------------------- |
| `GEMINI_API_KEY`      | _(unset)_          | Enables Stage-2 AI triage; if unset, Stage-1 survivors pass as `APPLY` |
| `DISCORD_WEBHOOK_URL` | _(unset)_          | Target webhook for color-coded `APPLY` / `STRETCH` embeds              |
| `GEMINI_MODELS`       | _(default ladder)_ | Comma-separated failover order overriding `defaultGeminiModels`        |
| `INCLUDE_STRETCH`     | `true`             | Set to `false` to send only `APPLY` verdicts to Discord                |

### GitHub Actions

Add `GEMINI_API_KEY` and `DISCORD_WEBHOOK_URL` under **Settings > Secrets and variables > Actions**. Run `go run .` on a cron schedule and commit only `seen.json` back to the branch between runs.

## Pipeline

| Stage                | Implementation          | Behavior                                                                                                 |
| :------------------- | :---------------------- | :------------------------------------------------------------------------------------------------------- |
| **Fetch & Dedupe**   | `fetchers.go`           | 8-worker pool across 12 sources; drops listings >45d old; dedupes `(company, title)` favoring direct ATS |
| **Stage-1 Filter**   | `filter.go`             | Local location, seniority, CJK, and stack checks (`\bGo\b` case-sensitive); prioritizes global/APAC      |
| **Stage-2 Triage**   | `triage.go`             | Batches 10 jobs (max 5 batches/run) with head+tail JD slices (`1800`+`1400` runes) and `responseSchema`  |
| **Model Failover**   | `config.go`             | `3.8-flash` -> `4-hydrogen` -> `3.5-flash-lite` -> `3.1-flash-lite` -> `3.6-flash` on 429/503/404        |
| **State & Delivery** | `state.go`, `notify.go` | Caches only triaged URLs in `seen.json` (90d TTL); sends Discord embeds + `$GITHUB_STEP_SUMMARY` table   |

## Sources

| Category                    | Feeds                                                                                                      |
| :-------------------------- | :--------------------------------------------------------------------------------------------------------- |
| **Aggregators & Community** | Remotive, Himalayas, Jobicy, We Work Remotely (RSS), RemoteOK, Working Nomads, HN Who is Hiring, Jobgether |
| **Direct ATS APIs**         | Greenhouse, Ashby, Workable (sequential), Recruitee, Lever                                                 |

## Customization

Edit `config.go` for target roles, stack keywords, blockers, and ATS board slugs; `filter.go` for location rules; `triage.go` (`buildTriagePrompt`) for candidate profile and rubric; `types.go` for batch size, freshness cutoff, and TTL.
