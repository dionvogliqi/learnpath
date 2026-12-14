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
| Agent feature | The coach box under today's card: tell it "I already know Docker" or "do Go first", and Claude changes your path through six tools (skip or finish a step, remove, add or move a skill, set the pace), showing each action as it happens, with a Stop button. Claude also reads your intro, picks target skills, writes outlines and steps for what you know, grades your answers, adds review steps and writes recaps. Every job has a fallback | `internal/coach/agent.go` (the loop), `internal/app/coach.go` (the tools), `internal/web/coach.go` (runs, Stop), `internal/llm` |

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

### The coach

The coach runs in the background; the box under the card asks for its state every second. A run takes at most 6
Claude turns and 90 seconds. Every tool checks its input and acts only for the signed-in learner.

| # | Failure | What happens | Tests |
|---|---|---|---|
| 12 | Claude unreachable from the start (no key, `LLM_MODE=off`, any API error) | "The coach can't reach Claude right now, so nothing changed", with links to do it by hand | `TestRun/Claude_unreachable_from_the_start`, `TestRunWithLLMOff`, `TestCoachRunWithLLMOff`, `TestCoachOffline` |
| 13 | Busy or server error | The SDK retries once; a middleware sees the second attempt, and the box shows "Claude is busy (429). Trying once more…" | `TestRetryNotice`, `TestRunShowsRetryNotices` |
| 14 | Claude fails after a tool ran | The run stops; what it did is listed and kept, since each tool's change is complete on its own | `TestRun/Claude_fails_after_a_tool_ran` |
| 15 | Refusal, or a reply cut off | No tool from that turn runs. A cut-off turn's tool calls are dropped, since their input may be incomplete | `TestRun/refused_at_once`, `TestRun/cut_off`, `TestClaudeChatStops` |
| 16 | Bad tool input: someone else's step, a step that's done, a skill not on the path or not in the list, a pace outside 1–14, unknown fields, an unknown tool | Sent back to Claude as an error, which says nothing changed. Claude can fix the call or explain | `TestCoachTools`, `TestRunSendsSnapshotAndToolErrors`, `TestRun/bad_input_goes_back_as_an_error` |
| 17 | Turn limit or deadline | Stops and lists what was done | `TestRun/turn_limit`, `TestRunTimesOut` |
| 18 | Stop pressed | The run's context is cancelled: the tool already running finishes, nothing after it starts | `TestRunStopped`, `TestCoachStop` |
| 19 | A tool panics | Recovered. "The coach stopped unexpectedly. Your path is safe." | `TestRunSurvivesAPanickingTool` |
| 20 | A second message while a run works, or another learner's run | The working run is returned; someone else's run is a 404 | `TestCoachOneRunAtATime`, `TestCoachRunIsPrivate` |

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
