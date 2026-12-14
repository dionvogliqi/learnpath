# learnpath

Learning paths you come back to every day. Tell it what you know and where you want to go: a role, a project or a
new stack. It finds the skills you're missing and builds a path of ~20-minute steps. Each day it shows you one step,
written in terms of what you already know, followed by a quick check question.

**Stack:** Go (standard library `net/http` + `html/template`, htmx, SQLite through `modernc.org/sqlite`, Claude through
`anthropic-sdk-go`). It was built for Proxify's "Go beyond your stack" challenge; the rules are in [docs/CHALLENGE.md](docs/CHALLENGE.md).

## Run it locally

You need Go 1.27.5 or newer, as `go.mod` says.

```bash
ant auth login            # or: export ANTHROPIC_API_KEY=...
go run .
# open http://localhost:8080
```

No credentials? Run it with the LLM switched off. Every screen still works with simpler content:

```bash
LLM_MODE=off go run .
```

To try the "coming back after a few days" flow, start with `DEMO=1`. A button in the footer then moves the clock forward one day:

```bash
DEMO=1 go run .
```

Run the tests (they never call the real API):

```bash
go test ./...
```

## Settings

| Variable | Default | What it does |
|---|---|---|
| `ADDR` | `:8080` | Address to listen on |
| `DB_PATH` | `learnpath.db` | SQLite file |
| `LLM_MODE` | `claude` | `claude` or `off` |
| `LLM_FAIL_RATE` | `0` | Make this fraction (0–1) of LLM calls fail on purpose, to see the fallbacks |
| `LLM_MODEL` | `claude-opus-5-5` | Model that writes profiles, outlines and steps |
| `LLM_FAST_MODEL` | `claude-haiku-5-5` | Model that grades check answers |
| `DEMO` | off | `1` shows the "advance one day" control |

## Where each capability lives

| Capability | Screen | Code |
|---|---|---|
| Skill profile | `/intro` (one sentence in) and `/profile` (edit skills, levels, years, goal) | `internal/coach` (parsing), `internal/store` |
| Gap analysis | `/gap`: missing skills from the skill graph, with what you already know that helps; add or remove skills | `internal/learn/gap.go`, `internal/graph` |
| Learning path | `/path`: ordered steps, time estimate, history of changes | `internal/learn/path.go` |
| Progress check | `/`: today's step, Done → quick check, what's next, a banner whenever the path changes | `internal/learn/progress.go`, `internal/app` |
| Agent feature | Claude reads your intro, picks target skills, writes outlines and steps for what you know, grades your answers, adds review steps and writes recaps. Every job has a fallback | `internal/coach`, `internal/llm` |

## When the AI fails

The app never shows an error because a Claude call failed. Every call goes through `internal/coach`, which checks the
model's answer and, if anything is wrong, uses a fallback built from the seed data in `data/`. When a step was written
by the fallback, the card says "Offline mode". To see the fallbacks while Claude is up, set `LLM_FAIL_RATE=0.5`.

| # | Failure | What happens | Tests |
|---|---|---|---|
| 1 | No credentials, or `LLM_MODE=off` | Every job uses its fallback. The intro sentence turns into a "pick your skills" form with your sentence kept; the goal's wording still picks target skills; steps come from seed outlines; Done marks the step done without a question | `TestOffAlwaysUnavailable`, `TestOnboardingWithLLMOff`, `TestIntroFallbackShowsPicker`, `TestTargetsFallbackReadsGoalWording`, `TestCheckFlowLLMDown` |
| 2 | Key rejected or request refused (400, 401, 403) | Not retried. Fallback | `TestClaudeHTTPErrorsAreUnavailable` |
| 3 | Rate limit or server error (429, 500, 529) | The SDK retries once (`WithMaxRetries(1)`, no retry loop of our own), then fallback | `TestClaudeHTTPErrorsAreUnavailable` |
| 4 | Slow model | 20 s timeout for writing (Opus), 10 s for grading and recaps (Haiku), then fallback. Pages never wait on Claude: Today makes no call, and the step text and the recap load after the card is on screen | `TestClaudeFailuresAreUnavailable/hangs_past_the_timeout`, `TestStepContentTimesOutToFallback`, `TestTodayMakesNoLLMCall`, `TestTodayCardLoadsContentLazily` |
| 5 | Connection refused | Fallback | `TestClaudeConnectionRefusedIsUnavailable` |
| 6 | Refusal | On writing jobs the API answers with a fallback model instead (server-side `fallbacks`). If that refuses too, or on a grading job, fallback | `TestClaudeRequestShape`, `TestClaudeFailuresAreUnavailable/refusal` |
| 7 | Cut-off, empty or non-JSON reply | Fallback | `TestClaudeFailuresAreUnavailable`, `TestClaudeHTTPErrorsAreUnavailable/200_that_is_not_JSON`, `TestMalformedAnswerFallsBack` |
| 8 | Valid JSON, wrong content | Each job checks the answer: unknown skill names are dropped, levels are clamped, an outline needs at least 3 steps, a verdict must be right, close or off, a link must be `https`. What can't be repaired falls back | `TestParseProfile`, `TestTargets`, `TestOutline`, `TestStepContent`, `TestGrade` |
| 9 | The check can't be graded | The check never blocks: "Skip check" and "Mark done anyway" are always there, and Done still moves you on | `TestCheckFlowRight`, `TestCheckFlowCloseOffersMarkDone`, `TestCheckFlowLLMDown` |
| 10 | Slow model during onboarding | Outlines for all gap skills are written in parallel, 6 at a time, so a slow model costs one wait, not one per skill | `TestOutlinesAreWrittenInParallel` |
| 11 | Claude comes back | Fallback step text is never cached, so the next visit asks Claude again. Claude's text is cached, so Done and Check never call it again | `TestContentIsCachedOnlyFromLLM`, `TestDoneDoesNotRegenerateContent` |

Known gaps: an outline written by the fallback stays until the path is rebuilt, and Gap and Path don't mark which
skills came from the fallback. A failed request to our own server (not to Claude) leaves the "Writing today's step…"
line on screen.

## How it's built

- `internal/learn`: the domain, with no I/O: gap, ordering, recompute, diffs, replanning rules.
- `internal/graph`: the skill graph from `data/skills.json`, plus `data/overrides.json`. The overrides say which parent links are real prerequisites, which are only categories, and which are reversed.
- `internal/coach`: the seven LLM jobs. Each one validates the model's output and falls back to seed data in `data/`.
- `internal/llm`: the Claude client (structured outputs, timeouts), plus offline, fake and flaky clients.
- `internal/app`: the use cases. `internal/store`: SQLite. `internal/web`: handlers and templates.

Decisions and why they were made: [.worklog/README.md](.worklog/README.md).

## How the agent worked

Built with Claude Code. The rules it followed are in [CLAUDE.md](CLAUDE.md); the design and the plan are in
`docs/superpowers/`.

- [docs/agent-decisions.md](docs/agent-decisions.md): every call the agent made on its own, with its cost if wrong,
  the final review and the minors it deferred.
- `.claude/settings.json`: a hook runs `gofmt` on every Go file the agent edits, and another copies each session's
  transcript to the ignored `.session-logs/raw` when the session ends.
- `go run ./tools/scrublogs` turns those copies into [agent-logs/](agent-logs/), with paths, emails, keys, account
  IDs and images removed.
- `.github/workflows/ci.yml` runs the same gate as `CLAUDE.md`: gofmt, vet, tests with `-race`, and a check for keys.
