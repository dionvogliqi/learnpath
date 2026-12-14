# Agent decisions

The coding agent (Claude Code on Claude Opus 5.5) built the plan in
`docs/superpowers/plans/2026-12-13-learning-path.md` task by task, test first, keeping a ledger as it went. Where
the plan was silent or wrong it decided on its own and wrote a ruling: what it decided, why, and what it costs if
the call was wrong. This file publishes those rulings, the final review, and the findings it chose not to fix.
The decisions the owner made are in [.worklog/README.md](../.worklog/README.md).

## How the build ran

1. Brainstorm with the owner, then a design doc (`docs/superpowers/specs/`), read first by a fresh agent acting as
   the builder, to find what it could not build from.
2. A plan of 13 tasks, each with its tests and exact interfaces.
3. Execution in one session: each task's test watched failing first, then passing, then committed. A task counts as
   done only when its test command passes and the result is in the ledger.
4. One review of the whole branch by a fresh agent on the most capable model. Critical and Important findings were
   fixed in one pass, each with a test that failed first. Minor findings were deferred and listed below.

## Rulings during the build

| Task | Ruling | Why | Cost if wrong |
|---|---|---|---|
| Pre-flight | A gap skill's display name falls back from the target's name to the graph's | Custom skills have no graph name | Cheap |
| Pre-flight | Every coach prompt carries a `[job:<name>]` marker | Later tests route fake answers by job | None |
| 1 | Module path picked from the signed-in GitHub account instead of asking | The owner said to proceed; a rename is one sed | It was the wrong (work) account and was moved to `github.com/dionvogliqi/learnpath` |
| 1 | Manual checks on port 8090; the default stays 8080 | Docker held 8080 on the build machine | None |
| 3 | Removing a skill from the gap also drops the prerequisites it pulled in | Otherwise they stay behind on the path | Low |
| 7 | Live test against the real Claude API deferred | No credentials on the machine | A parameter the API rejects is found late; the fix stays inside `internal/llm/claude.go` |
| 9 | Only Claude-written step text is cached; fallback text is rebuilt on the next visit | Caching fallbacks would freeze offline content forever | One extra call per visit while Claude is down |
| 9 | Today and the path view carry the goal | The progress line needs it ("Go backend path") | None |
| 10 | `web.New` returns an error | Template parsing can fail at start-up; better than a panic | None |
| 10 | The profile form takes skill names, not IDs | No JavaScript needed, and custom skills work the same way | None |
| 10 | Stopped its own leftover server from Task 1 | Its own process, still holding the port | None |
| 11 | Adding a gap skill also takes a name | Same pattern as the profile form; an unknown name is a 400 | None |
| 12 | Manual pass done offline only | No credentials | The live tests passed on 2026-12-14; the app's own prompts have still not been tried by hand against the real model |
| 13 | Session-log export held for the owner | Publishing logs is outward-facing, and the session was not over | Logs missing until the owner said go |
| 13 | "Looking back" fields left to the owner | They are the author's own reflections | None |
| 13 | Visual check in headless Chrome at 500 px, not 375 px | The browser extension was not connected | Small risk on very narrow phones |

## The final review

Verdict: "With fixes". No Critical findings, 5 Important, 19 Minor.

| Finding | Fix | Test (failed first, then passed) |
|---|---|---|
| I1: offline, the challenge's own example goal said "You've reached your goal" | The offline fallback reads the goal's wording for skill names; with no targets, Today asks you to pick skills | `TestTargetsFallbackReadsGoalWording`, `TestTodayWithoutTargetsAsksForSkills` |
| I2: onboarding wrote outlines one after another | Parallel, at most 6 at a time | `TestOutlinesAreWrittenInParallel` |
| I3: the "Welcome back" recap made the page wait on Claude | Today makes no call; the recap loads after the card | `TestTodayMakesNoLLMCall` |
| I4: Done and Check could regenerate content and freeze a click for 20 s | They read the cached step only and grade against what was shown | `TestDoneDoesNotRegenerateContent` |
| I5: the Claude client had no offline tests | A local fake API checks the request shape and every failure | `TestClaudeRequestShape`, `TestClaudeFailuresAreUnavailable` (passed on the first run, so the agent broke the client on purpose to prove the tests catch it) |

### Rulings on the review

| Ruling | Why | Cost if wrong |
|---|---|---|
| The recap runs on the fast tier (Haiku); the plan said the smart tier | A 3-bullet summary is cheap, and the 10 s timeout suits a page element | Slightly plainer recaps |
| No sign-in; the cookie names a profile (reviewer set it aside) | The spec makes accounts a non-goal for a local tool | Anyone on the same machine can switch profiles, as designed |
| No CSRF tokens | Local single-user tool; the `SameSite=Lax` cookie blocks cross-site posts | A malicious page could at most nudge a local demo |
| Prompt injection through the intro text | All model output is schema-checked, clamped and HTML-escaped | Odd steps for the person who wrote the injection |
| Docs links written by Claude can 404 | `https` only and escaped; seeded skills use `data/docs.json` | An occasional dead link |
| Unicode folding and inner spaces in names | Beyond the plan's trim-and-case rule | "Ana  B" and "Ana B" are two profiles |
| One SQLite connection | Local single-user tool | None at this scale |
| The I4 fix landed inside the I5 commit (`4b6b899`): a failed gofmt check skipped its own commit, and a chained shell command then committed both, unformatted | Fixed forward in `6ec6de4`, which formats the file and says what `4b6b899` carries. No history rewrite, per `CLAUDE.md` | The history reads less cleanly |

## Rulings while building the coach

The owner picked option A (one line under the card) and left the rest to the agent.

| Ruling | Why | Cost if wrong |
|---|---|---|
| The path snapshot goes in the first message; there is no read tool | Saves a turn on every run, and each tool's result already says what changed | A long path is cut to its next 15 steps; the coach can't see step 16 onwards by ID |
| The loop takes tools as values (spec plus a function), so `internal/coach` knows nothing of `internal/app` | Keeps the import direction, and the loop is tested with fake tools | None |
| A `Coach` uses chat only if its client can chat (`llm.Chatter`), else it is always unavailable | No signature change for the existing jobs and their tests | A client that can't chat silently gets the offline coach |
| Moving a skill first sets its outline priority below every other skill's, then replans | The planner already orders by prerequisites first and priority second, so the prerequisites hold with no new code | The last skill moved always wins; there is no "move back" tool |
| Setting the pace saves the profile without replanning | Pace changes only the estimate, not the steps | None |
| Adding a skill you already know is an error, so the run reports that nothing changed | It is honest about the result | The target is still saved, so the skill shows on Gap as known |
| A run uses a background context, not the request's | The request that starts it ends at once; Stop and the 90 s deadline end the run | Runs still working when the server stops are dropped |
| The live tool test was written before there were credentials | No credentials on the machine at the time | Run on 2026-12-14 after the owner signed in: `TestClaudeLive` and `TestClaudeLiveChat` pass against the real API (strict tool, tool call, replayed turn, final reply) |

## Deferred minors

Not fixed. Each is small and none blocks the five capabilities.

- Two outline steps with the same title collapse into one when the path is rebuilt.
- An outline written by the fallback stays until the path is rebuilt, even after Claude is back.
- A failed request to our own server leaves the "Writing today's step…" line on screen.
- Repeated "off" answers stack review steps, and grading ignores the step's state.
- After a replan, a review step can move ahead of the lesson it reviews.
- Gap and Path don't mark which skills came from the fallback.
- Offline, the progress line shows the whole intro paragraph as the goal.
- Timestamps are stored as text and can sort wrong within one second.
- No per-user lock: two tabs editing at once can race.
- Go nits: `template.Must` at start-up, a loop that could be `slices.ContainsFunc`, a helper that loads more than it needs, an ignored error in the clock, an untrimmed goal length.
- A whitespace-only name gets a bare 400 page.
- A second "skip the rest" click leaves the card with no buttons.
- ~~The README said Go 1.22+ while `go.mod` says 1.27.5~~ (fixed later).
