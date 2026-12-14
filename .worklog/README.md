# Work log

Record the decisions that shaped your solution, and why you made them. Pick real choices you had to weigh, not every small step. Judges and reviewers read this alongside your code, demo and agent files.

Keep it short: a few lines per field is enough. Don't put your name or other personal details in this file.

## Linking decisions to your git history

Every decision must be traceable in your commits. Follow these three rules:

1. **Give each decision an ID**: `D1`, `D2`, `D3`, and so on, in the order you make them.
2. **Log it when you make it.** Add the entry to this file in the same commit as the first code that carries the decision out, or in an earlier commit. Don't write the log at the end.
3. **Tag every commit that carries the decision out** with a trailer on the last line of the commit message:

   ```
   Add retry wrapper for outbound HTTP calls

   Decision: D4
   ```

   A commit that carries out more than one decision gets one trailer line per decision.

Don't squash, rebase or force-push your history, because that removes the link between this log and your code.

Check your links before you submit:

```
git log --grep="Decision: D4" --oneline
git log --oneline -- .worklog/README.md
```

The first command should list the commits for that decision. The second should show this file growing over the five days, not appearing in one commit at the end.

## About your build

| | |
|---|---|
| Stack you built in | Go |
| Interface (API, CLI, UI, other) | Web UI, served by Go (`html/template` + htmx) |
| Coding agent(s) and model(s) | Claude Code (Claude Opus 5.5) |
| LLM used in the agent feature | Claude Opus 5.5 (generation), Claude Haiku 5.5 (grading) |
| Extensions built, if any | A coach with tools under today's card (D12): the design's "argue with me about the order", plus skip, finish, add, remove and pace |

## Decisions

### D1. Build in Go

- **When:** day 1
- **Area:** architecture
- **Context:** my home stack's medium tier offered Java, Kotlin and Go. Judges score how idiomatic the code is and how the agent feature behaves when an LLM call fails.
- **Options considered:** Go; Kotlin (Ktor or Spring Boot); Java (Spring Boot).
- **Choice:** Go.
- **Why:** Go has one conventional way to do most things (gofmt, standard library HTTP, errors as values), so "idiomatic" has a clear bar. The standard library covers a web app without a framework. Errors as return values make the LLM failure path explicit in the code. Trade-off: less built-in structure than Spring, so package boundaries are on me.
- **Agent's role:** I asked the agent to compare the three stacks against the judging criteria; it recommended Go and I agreed.
- **Commits:** `fd90bf3`
- **Looking back:** The standard library covered everything: routing, templates, embedding, logging, SQL. The only two dependencies are the ones `CLAUDE.md` allows. `go test -race` ran on every commit and kept the coach's background runs honest. The language doesn't matter as much these days: with the help of agents, I can build in any language.

### D2. Server-rendered UI with html/template + htmx

- **When:** day 1
- **Area:** interface
- **Context:** the product's angle is a daily loop that is simple to come back to: one card, one step, one check.
- **Options considered:** Go web app with html/template + htmx; terminal UI with Bubble Tea; Go JSON API + React frontend.
- **Choice:** server-rendered pages from Go, htmx for in-place updates, no JS build.
- **Why:** keeps almost all code in Go (React would put half the code in my home stack), one binary, and a one-card screen records well for the demo. A terminal UI makes editing a profile and showing the whole path clumsy. Trade-off: less slick than a SPA.
- **Agent's role:** the agent laid out the three options with trade-offs; I picked its recommendation.
- **Commits:** `fd90bf3`, `442b725`, `bdc8296`
- **Looking back:** It held up when the coach arrived: the progress polling, the Stop button and reloading the card after a change are each a few htmx attributes, with no JavaScript of our own. The cost is that the coach polls every second instead of streaming; server-sent events would be the next step if it mattered.

### D7. Classify parent links as prerequisite, grouping-only or inverted

- **When:** day 1
- **Area:** data
- **Context:** `skills.json` gives every skill at most one parent. Some parents are real prerequisites (PHP before Laravel), some are only categories (DevOps above Kubernetes, API above REST API), and one link is backwards (Android is listed as Kotlin's parent).
- **Options considered:** treat every parent as a prerequisite; ignore parents entirely; a small overrides file that classifies the exceptions.
- **Choice:** an embedded `data/overrides.json` naming grouping-only parents, inverted links and name aliases ("Go" → Golang). Every other parent link is a prerequisite.
- **Why:** taking the graph literally would teach "DevOps (4 steps)" before Kubernetes and Android before Kotlin, which looks wrong on screen. Ignoring parents loses real ordering. Trade-off: the overrides list is hand-maintained and has to grow with the graph.
- **Agent's role:** a reviewer agent reading the design flagged the category parents and the Kotlin/Android inversion; I chose the overrides file, and the agent wrote it with tests for each kind of link.
- **Commits:** `301cfe7`
- **Looking back:** The paths look right with Claude on: Linux, then Go, then SQL for a Go backend goal. The weak spot is offline, where the order follows the graph and a Go path starts with SQL. The overrides list is still hand-kept. Next time I would let Claude decide the order, but the file was a nice touch and I would do it again.

### D3. Deterministic core, LLM layer on top

- **When:** day 1
- **Area:** architecture
- **Context:** the LLM has to do real work, and judges also score what happens when an LLM call fails.
- **Options considered:** plain Go computes the gap, path order and progress while the LLM adds understanding and content; or the LLM plans everything through tool calls.
- **Choice:** a pure domain package (no I/O, no LLM) for gap, ordering, recompute and replanning rules. The LLM writes profiles, outlines, step content and checks through validated structured output.
- **Why:** when the LLM is down the app still has a path, only with simpler content, and the core is easy to test with table-driven tests. Trade-off: ordering is rule-based rather than as clever as a free-form planner.
- **Agent's role:** the agent proposed both options; I chose this one. While writing the gap tests, the agent caught that removing a skill must also drop prerequisites that only that skill needed, and added a test for it.
- **Commits:** `eb42c8f`, `d45a21c`, `dfd1017`, `2f4a664`, `20f7e23`
- **Looking back:** This paid off most when building the coach: every tool wraps an action the app already had, and "do SQL first" needed only a priority column, because the planner already ordered by prerequisites. With Claude off, the app still builds a full path.

### D8. One `learn` package for the domain instead of gap/path/progress packages

- **When:** day 1
- **Area:** architecture
- **Context:** the design sketched separate packages for gap analysis, path building and progress.
- **Options considered:** three packages; one domain package with a file per concern.
- **Choice:** one package, `internal/learn`, with `gap.go`, `path.go` and `progress.go`.
- **Why:** all three share every type (steps, outlines, diffs). Separate packages would add import noise and exported names without hiding anything. Idiomatic Go favors fewer, larger packages. Trade-off: the package is bigger.
- **Agent's role:** the agent made this call while planning and flagged it as a deviation from the design.
- **Commits:** `eb42c8f`
- **Looking back:** No problems came from it; the package grew without becoming hard to follow. In hindsight a small decision, not one that shaped the solution.

### D4. SQLite through the pure-Go driver

- **When:** day 1
- **Area:** data
- **Context:** the service has to store profiles, paths, generated content and check attempts, and must run locally with one command.
- **Options considered:** SQLite through `modernc.org/sqlite` (pure Go); SQLite through `mattn/go-sqlite3` (cgo); Postgres in Docker; JSON files.
- **Choice:** `modernc.org/sqlite` behind `database/sql`, schema embedded and applied at startup, one open connection.
- **Why:** no cgo and no external database, so `go run .` works on any machine. Real transactions make "replace the whole path" safe. Caching generated content in the DB means a step generated once never needs the LLM again. Trade-off: a bigger binary and slower than cgo SQLite, which doesn't matter at this scale.
- **Agent's role:** the agent proposed the driver and schema and wrote the store test-first; I checked the ownership checks (a step from another user is "not found").
- **Commits:** `aa55040`
- **Looking back:** `go run .` worked with nothing else installed, and each test gets its own temporary database, so the suite stays fast. Nothing in this project needed more than one connection.

### D5. Claude through the official Go SDK, two model tiers, structured outputs

- **When:** day 1
- **Area:** agent setup
- **Context:** every LLM job returns data the app must trust (skill IDs, verdicts, step lists), and the daily card must not feel slow.
- **Options considered:** free-text answers parsed by hand; forced tool calls; structured outputs (`output_config.format` with a JSON schema). For models: one model for everything; a strong model for writing plus a fast one for grading.
- **Choice:** `anthropic-sdk-go/v2` with structured outputs. Claude Opus 5.5 at low effort writes profiles, outlines and steps; Claude Haiku 5.5 grades check answers. Both can be changed by env. Timeouts are 20 s and 10 s, with the SDK's own retry set to 1. Opus requests turn on the API's server-side refusal fallback.
- **Why:** structured outputs give schema-valid JSON without parsing tricks (forced tool use is rejected by these models anyway). Grading is the moment the user waits on, so it gets the fast model. The SDK already retries 429/5xx, so a hand-written loop would only double the wait. Every failure is mapped to one `ErrUnavailable`, so callers have a single fallback path.
- **Agent's role:** the agent checked the SDK's current API before writing the client and found that forced tool choice is rejected on these models, which is why it used structured outputs. I chose the two-tier split.
- **Commits:** `e40890e`
- **Looking back:** The live run confirmed it: structured outputs on both tiers and a strict tool round trip all worked against the real API. Reading an intro took 2.4 s. Saving a profile took 12.7 s, because Claude picks the target skills and writes an outline for each before the page returns. That is the slowest moment in the app, and the first thing to make faster (in parallel, or lazily like step content).

### D6. Every LLM job has a validated fallback, and the check never blocks

- **When:** day 1
- **Area:** agent setup
- **Context:** judges score how the agent feature behaves when an LLM call fails, and the product promise is a daily loop that is never in your way.
- **Options considered:** show an error and a retry button; retry until it works; validate every answer and fall back to seed data or simpler content.
- **Choice:** the `coach` package runs seven LLM jobs (profile, targets, outline, step content, grading, review step, recap). Each one validates the model's output against hard rules (known skill names, 3–6 steps, a real verdict, an https docs link) and falls back to seed data: goal presets, per-skill outlines, docs links, step titles. A grading failure turns "Done" into a self-reported step flagged for a later check. The check can always be skipped.
- **Why:** the user never sees an LLM error, only simpler content with a small "offline" marker. Validation also protects against well-formed but wrong answers (a made-up skill name, a `javascript:` link). Trade-off: the seed data is small and hand-written.
- **Agent's role:** I set the rule "the check never blocks". The agent wrote the validation table and a test for each fallback, including a hung LLM call that must return the fallback when its deadline passes.
- **Commits:** `a32932f`, `20f7e23`
- **Looking back:** With `LLM_MODE=off` every page still works and the coach says plainly that it can't reach Claude and nothing changed. The seed data is small, so offline paths are plainer and ordered less well.

### D9. Load step content lazily with htmx

- **When:** day 1
- **Area:** interface
- **Context:** writing a step's content takes the LLM several seconds, and the daily card has to feel instant.
- **Options considered:** generate content before rendering the page; generate every step's content up front when the path is built; render the card at once and load the content into it.
- **Choice:** the card (progress, title, time) renders immediately. Its body loads with `hx-get` on page load. Content written by the LLM is cached per step; fallback content is not cached, so the next visit tries again.
- **Why:** a slow or failed call only affects one area of the page, never the whole page. Generating the full path up front would cost dozens of calls for steps the user may skip. Trade-off: the first open of each step shows a short loading line.
- **Agent's role:** I asked for the card to never wait on the LLM; the agent proposed the lazy fragment and decided not to cache fallback content.
- **Commits:** `ee93b48`, `1c24455`, `6ec6de4`
- **Looking back:** The card renders at once and shows "Writing today's step for you…" while Claude works; a failed call only affects that area. Not caching fallback content means the next visit tries Claude again.

### D10. Demo clock instead of real waiting

- **When:** day 1
- **Area:** testing
- **Context:** "coming back after a few days" is the core experience, but a 3-minute video can't wait three days.
- **Options considered:** fake timestamps in the database by hand; an injectable clock plus a demo-only control that moves it.
- **Choice:** the service clock is real time plus a day offset stored in settings. `POST /demo/advance` exists only when `DEMO=1`.
- **Why:** the recap logic runs exactly as it would in real life, and the same injectable clock makes it testable. The route can't be reached in normal runs. Trade-off: one extra setting and route.
- **Agent's role:** the agent proposed it while planning the demo script; I agreed.
- **Commits:** `ee93b48`
- **Looking back:** It made the recap testable with an injected clock. The demo control itself went unused, since there's no video, but the testing benefit alone justifies it.

### D11. The agent setup lives in the repo: hooks, CI and scrubbed session logs

- **When:** day 2
- **Area:** process
- **Context:** the agent files are reviewed too, and the logs must not leak paths, emails or account IDs. Until now the rules lived only in `CLAUDE.md`, and the agent's own record of its judgment calls sat in a gitignored ledger.
- **Options considered:** export and scrub the logs once by hand; keep the rules as prose only; make hooks, CI and a scrubber part of the repo.
- **Choice:** `.claude/settings.json` runs `gofmt` after every edit and copies each session's transcript to an ignored folder when it ends. `go run ./tools/scrublogs` turns those copies into `agent-logs/`: paths, emails, keys and images removed, plus any private terms listed in an ignored file. A GitHub Actions workflow runs the same gate as `CLAUDE.md` (gofmt, vet, tests with `-race`). The agent's rulings and the minors it deferred are published in `docs/agent-decisions.md`.
- **Why:** a rule a hook or CI enforces can't be forgotten, and a scrubber that runs on every export is safer than a one-time hand edit. The scrubber works on decoded JSON strings, so it never cuts an escape sequence in half. Trade-off: a small tool to maintain, outside the app.
- **Agent's role:** the agent proposed this after comparing the repo with the winning entry, and wrote it; I agreed.
- **Commits:** `7ee7e0b`, `c3b91e8`
- **Looking back:** The scrubber earned its place: checking its output found leaks that the first rules missed (a path used as a JSON key, a masked email). On the last day the sign-in output added an org ID, a workspace ID and an org name, which only the private terms list caught. Lesson: check each export, not only the rules. One thing the setup couldn't fix: the first push went to the wrong GitHub account, and the old module path in 9 early commits still names that account, because history can't be rewritten.

### D12. A coach with tools, as one line under Today's card

- **When:** day 2
- **Area:** agent feature
- **Context:** Claude wrote and graded steps but never acted on the path. The agent feature is scored on how well it works when calls fail, and the winning entry's coach changed the app through tools.
- **Options considered:** one line under Today's card; a chat panel on every page; a keyword parser.
- **Choice:** one line under the card. Claude gets six tools (skip a step, mark one done, remove, add or prioritize a skill, set the pace) bound to the signed-in learner, at most 6 turns and 90 s per run, with a Stop button. The run works in the background and the box asks for its state every second.
- **Why:** it keeps the daily screen to one card (an anti-goal in the design), and every tool reuses an action the app already has, with its diff. Trade-off: no free conversation; each message is its own run.
- **Agent's role:** the agent proposed both shapes and recommended A; I told it to go with its picks. Design: `docs/superpowers/specs/2026-12-14-coach-design.md`.
- **Commits:** `d5cd55b`, `ac2f645`, `8c5fa04`, `edce02b`, `c78bd93`, and the README commit after them
- **Looking back:** Live, four messages each took 3–6 s: removing Linux (45 to 39 steps), moving SQL first, setting the pace and skipping in one message, and declining COBOL. It declined COBOL without trying the tool, because it never sees the skill list. That was right this time, but it was a guess. Showing the coach the skill names would fix it.

### D13. The retry notice comes from an SDK middleware, not a retry loop of our own

- **When:** day 2
- **Area:** agent feature
- **Context:** the coach should say when Claude is busy and it is trying again, but `CLAUDE.md` forbids hand-made retry loops: the SDK retries once.
- **Options considered:** our own retry loop with notices; an SDK middleware that sees each attempt.
- **Choice:** a middleware counts attempts per call and, on the second one, tells a reporter carried in the context why the first failed.
- **Why:** the SDK keeps owning retries and back-off, and the notice is still exact. Trade-off: the middleware depends on the SDK calling it once per attempt, which a test pins.
- **Agent's role:** the agent found that the SDK runs middleware per attempt and proposed this. I agreed by delegating the picks.
- **Commits:** `ac2f645`, `8c5fa04`
- **Looking back:** It is pinned by tests that use a fake HTTP server; the live run had no 429 or 5xx errors, so the notice has never shown with the real API. `LLM_FAIL_RATE` exercises the fallbacks but injects failures above the SDK, so it doesn't show this notice either.

## Anything else

- Design and plan: `docs/superpowers/specs/` and `docs/superpowers/plans/`.
- Decision IDs were assigned while planning, so D7 (skill-graph overrides) was carried out before D3.
- Known limitations: the offline fallback orders skills by the graph's order, so an offline "Go backend" path starts with SQL rather than Go. There's no auth: profiles are picked by name, which is fine for a local tool.
