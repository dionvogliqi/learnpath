# Learning paths you come back to: design

Date: 2026-12-13 · Status: approved 2026-12-13

Calls made by Claude (not discussed with the user) are marked **[call]**.

## 1. Intent

A hackathon entry for Proxify's "Go beyond your stack" challenge. It is a service that takes a developer's current
skills and a goal (a role, a project or a new stack) and gives back a personal learning path they work through step by step.

**What sets it apart: how simple it is to come back to, day after day.** The daily loop is the product. You open the app,
see one ~20-minute step written for what you already know, do it, answer one quick check question, and close it. Setup
only has to be quick enough to get out of the way. Missing days never punishes you.

The judges score three things: (1) all five core capabilities shown working in a 3-minute screen-recorded video,
(2) how idiomatic the code is in the chosen stack, and (3) how well the agent feature works, **including when an LLM
call fails**.

## 2. Goals, non-goals, anti-goals

**Goals**
- All five core capabilities work and are easy to show on screen: skill profile, gap analysis, learning path,
  progress check, agent feature.
- The daily screen is one card: today's step, progress, and three actions.
- The LLM does real work in the daily loop, not only at setup. It writes each step in terms of what you already
  know, writes and grades a check question, and changes the path based on the results.
- Every LLM feature has a fallback that works without the LLM. The app never shows an error screen because an LLM call failed.
- The Go code reads as idiomatic: standard library first, small packages, errors returned as values, table-driven tests.

**Non-goals**
- Auth, passwords, accounts, email. A profile is picked by name.
- Deploying it anywhere. It runs locally (`go run`).
- A curated course library or a store of hand-written lesson content.
- A single-page app or any significant JavaScript beyond htmx.
- Mobile app or push notifications (possible extension, see §10).

**Anti-goals (a failure even if it technically works)**
- A cluttered daily screen, or a dashboard you have to read before you can start.
- Guilt mechanics: overdue piles, broken streaks, red counters.
- A check that blocks you. It must always be skippable, and you can always mark a step done anyway.
- The app breaking or going blank when the LLM is slow, down, or returns garbage.
- Any secret (API key, `.env` value) in the repo, logs, or the database.

## 3. Constraints (from the challenge rules)

- **Stack: Go.** It is one of the assigned medium-tier stacks (Java, Kotlin, Go). Anything significant in another language risks
  disqualification, so the UI is Go templates plus htmx (a vendored JS library, not our code).
- Solo, built with coding agents. Agent config (CLAUDE.md, `.claude/`) and session logs ship in the repo, with personal
  paths, emails and account IDs removed.
- Own new public repo. The first commit comes after setup. Copy in `skills.json` and `.worklog/README.md` from the starter kit,
  and keep the kit's README as `docs/CHALLENGE.md`.
- **Decision log** in `.worklog/README.md`: IDs D1, D2…, each logged in or before the first commit that carries it out,
  with a `Decision: Dn` trailer on every such commit. It grows over the days and stays under 200 lines.
- No squash, rebase or force-push.
- The README names the stack and explains how to run it locally.
- Demo video ≤ 3 minutes showing all five capabilities, including an LLM failure being handled.
- Timebox: 5 working days. The README's 9 Dec deadline has passed, and the user said to ignore it. **[call]** All submission
  rules (decision log, commit trailers, scrubbed session logs, no history rewrites) are still followed, as if
  submitting. They cost little, and they keep the entry ready to submit.

## 4. Approaches considered

**Interface**
- **A. Go-served web app (chosen):** `net/http` plus `html/template` plus htmx, SQLite, one binary. It is the most idiomatic Go,
  needs almost no JS, and a one-card daily screen looks good on video. Trade-off: less slick than a React UI.
  That's acceptable, since simplicity is the pitch.
- B. Terminal UI (Bubble Tea). Very Go-native and dev-friendly, but editing a profile or skill list is clumsy, the
  full path is hard to show, and it reads as less simple.
- Rejected: a Go API with a React/TS frontend. Half the code would be in the home stack, which dilutes the idiomatic-Go
  score and doubles the moving parts.

**Where the brains live**
- **A. Deterministic core plus LLM layer (chosen):** plain Go walks the skill graph, computes the gap, orders the path
  and tracks progress. The LLM adds understanding and content through structured output that the code validates.
  Fallback behaviour comes built in and the core is testable. Trade-off: ordering is less clever than a free-form planner.
- B. The LLM plans everything with tool calls. Most impressive, but when the LLM fails there is no path at all, results are
  non-deterministic and hard to test. That is wrong for a rubric that scores failure handling.

The user picked A + A.

## 5. The experience

### 5.1 First visit (setup, ~1 minute)
1. **Who are you?** Pick an existing profile by name or create one. A cookie remembers the choice. No passwords.
2. **Tell it about yourself:** one free-text box. *"5 yrs TypeScript/React, some Postgres. I want to be a backend dev in Go."*
3. **Your profile:** the LLM turns the text into skills (matched to `skills.json` IDs where possible, custom
   otherwise), a level per skill, years of experience, and a goal (type `role | project | stack`, plus a short description).
   Shown as editable chips, so you tap to fix a level or remove or add a skill.
   *Fallback:* a skill picker built from the graph, with a level selector and goal fields.
4. **Your gap:** the skills you're missing for the goal (see §6.2), each with one line on why it's needed and, where
   relevant, what you already know that helps ("You know Express → net/http will feel familiar").
   You can remove a gap skill or add one from the graph.
5. **Your path:** the ordered steps, the total estimate ("14 steps · ~5 h · ~3 weeks at 5 sessions/week") and a button
   to start today's step.

### 5.2 Daily loop (the product)

```
┌─────────────────────────────────────────┐
│ Go backend path · 5 of 14 · ~3 wks left │
│                                         │
│ Today (≈20 min)                         │
│ Errors as values                        │
│ You know try/catch in TS. In Go, errors │
│ come back as a second return value...   │
│ [link to official docs]                 │
│                                         │
│ [Done]   [Too easy, skip]   [Not today] │
└─────────────────────────────────────────┘
```

- The home page opens straight to today's step: the first step that is not done or skipped.
- **Step content** is generated on first open and cached. It contains a title, a short explanation framed around
  what the user already knows, a small task to do, a docs link, and the check question.
  *Fallback:* the title, the step's one-line goal, and a docs link for the skill.
- **Done → Quick check:** one question, short free-text answer, graded by the LLM as `right | close | off` with one line of
  feedback.
  - right → "Nice. Next up: …"; the step is marked **verified**.
  - close → a one-line hint; you can try once more or accept anyway.
  - off → "Worth 5 more minutes?" with a pointer back to the step; you can still mark it done.
  - "Skip check" is always available → the step is marked **self-reported**.
  - *LLM failure while grading:* "Couldn't check right now. Mark as done?" → **self-reported**, flagged `check_pending`
    (shown subtly; it can be re-checked later).
- **Too easy, skip** → the step is marked **skipped**, and the path changes as described in §6.4 (single-skip rule).
- **Not today** → closes the card. Nothing is recorded and nothing nags.
- **Coming back after a gap:** if the last activity was ≥ 3 days ago, a short recap card comes before today's step
  (3 bullets recapping the last completed steps). *Fallback:* the titles of the last 3 completed steps.
  There are no streaks and no overdue counts.
- The **full path** is one click away: a list of steps with their states (done ✓ / verified ✓✓ / skipped / next / upcoming),
  estimates, and the history of path changes.

## 6. How it works

### 6.1 Skill graph
`skills.json` holds 100 skills `{id, name, parent_id}`, with 40 roots and a maximum depth of 2. It is loaded at startup and embedded
with `embed`. Custom skills from the LLM or the user have no parent.

**[call] Prerequisites:** a parent is not always something you learn first. Some parents are broad categories
(DevOps → Kubernetes, QA → Postman, API → REST API, Mobile → Firebase), and one link is inverted (Android → Kotlin).
So the code treats each parent link in one of three ways, set by a small embedded overrides file:
- **Prerequisite** (default): the parent is learned first, for example PHP → Laravel, Python → Django, JavaScript → TypeScript,
  Node.js → Express.js, SQL → PostgreSQL.
- **Grouping only:** the parent is a category, used for display grouping and never added to the gap. This covers DevOps, Project
  Management, QA, Mobile, Design, API, MS 365, Data Analytics, AI.
- **Inverted:** Android → Kotlin is read as Kotlin → Android.

### 6.2 Gap analysis
1. **Goal → target skills:** the LLM maps the goal to a set of target skills (graph IDs and, rarely, custom ones) with a
   required level each. The output is validated: unknown IDs are dropped, and an empty result triggers the fallback.
   *Fallback:* a small set of goal presets in a seed file (for example "Go backend developer", "Kotlin Android developer",
   "Data engineer"), matched by keywords in the goal text, or else the user picks target skills from the graph.
2. **Add prerequisites:** walk up prerequisite links (§6.1, not grouping-only ones) and add ancestors as targets,
   with a required level of `1`.
3. **Gap** = target skills where the user's level is below the required level.
4. **Transfer notes (LLM):** for each gap skill, an optional one-liner on what the user already knows that helps, plus
   a "likely known" flag on individual steps (see §6.3).
5. The user can add or remove gap skills. Every change recomputes the path (§6.4).

**Levels** are a 4-point scale: `0 none · 1 basics · 2 working · 3 strong`. Targets default to `2`.

### 6.3 Learning path
- Each gap skill expands into **3–6 steps of about 20 minutes each**. The LLM writes the step outline (titles plus one-line goals)
  for that skill, tailored to the profile, and it is cached per (user, skill).
  *Fallback:* a generic outline (Core concepts → Hands-on basics → Build something small → Idioms & pitfalls), used when there is no outline in
  the seed file.
- **Ordering** is deterministic: a topological order by prerequisite (parent first), then by the LLM's suggested priority
  (falling back to graph order). The rule fits in a single function and has table-driven tests.
- **Estimate:** steps × 20 min. Calendar projection = steps ÷ sessions per week. The profile stores a pace
  setting with a default of 5 per week.
- Steps the LLM flags "likely known" (transfer from another language) are shown with a "you probably know this, skip?"
  hint.

### 6.4 Progress and path changes
- Step states: `upcoming → done | verified | skipped`. A step can also carry `check_pending`.
- "What's next" = the first upcoming step in path order.
- **Path changes**:
  - User adds or removes a gap skill, or changes a level → recompute.
  - **[call] Single skip ("Too easy, skip"):** the step is marked skipped (diff: −1 step, new estimate). The same banner
    offers *"Skip the rest of <skill> too?"*. If you accept, that skill's level is raised to its target level and the path is
    recomputed, which removes its remaining upcoming steps. Both outcomes go through the recompute function, so both are tested.
  - Two `right` checks in a row on the same skill → the same offer: skip that skill's remaining steps.
  - An `off` check → insert one short review step after it. The LLM writes it; the fallback is a generic "Review: <title>" step.
- **Recompute rule:** done, verified and skipped steps are kept as history. Upcoming steps are rebuilt.
- **Every change shows a diff banner:** "+2 steps, −1 step, done steps kept, new estimate ~2.5 weeks", and a record
  goes into the path history. This is the "what happens if the path changes" requirement, made visible.

### 6.5 Agent feature: what the LLM does and how it fails

| Job | Input → output | When it fails |
|---|---|---|
| Parse profile | free text → skills/levels/years/goal (JSON) | manual picker |
| Goal → targets | goal + graph → target skill IDs + levels | presets or manual pick |
| Transfer notes | profile + gap skill → one-liner + likely-known flags | none shown |
| Step outline | profile + skill → 3–6 step titles/goals | generic outline |
| Step content | profile + step → explanation, task, docs link, check question | title + goal + docs link |
| Grade check | question + answer → verdict + feedback | self-reported + `check_pending` |
| Review step | missed question + step → short review step | generic review step |
| Recap | last steps → 3 bullets | step titles |

**Reliability rules (all LLM calls go through one client wrapper):**
- An `LLM` interface in our code, a Claude implementation using Anthropic's official Go SDK
  (`github.com/anthropics/anthropic-sdk-go`), and a fake for tests.
- A timeout per call through `context` (about 20 s for content, 10 s for grading). The SDK's built-in retry is set to one
  attempt (it already retries 429/5xx), with no hand-written retry loop. *(Updated during planning.)*
- Structured outputs (JSON schema) are validated in Go: valid IDs, levels in range, required fields present.
  Invalid output goes straight to the fallback.
- Generated content is cached in SQLite, so a step that has been generated once never depends on the LLM again.
- **The failure path can be shown on purpose for the demo:** with `LLM_MODE=off` (or `LLM_FAIL_RATE=1`) every call fails, and the
  UI shows a subtle "offline mode, using simpler content" marker rather than errors.
- Models are configurable by env. The default is a capable Claude model for generation and a fast one for grading.
- The API key is read from `ANTHROPIC_API_KEY` only. It is never logged, stored, or committed.

## 7. Technical shape

- **Go**, current stable version. Standard library `net/http` with method and path routing, `html/template`, `embed` for templates,
  static files and `skills.json`, `log/slog` for logging.
- **htmx**, vendored as a static file, for in-place updates (Done → check card → result) without a SPA.
- **SQLite** through `database/sql` with a pure-Go driver (`modernc.org/sqlite`, so no cgo). Schema migrations are embedded
  and run at startup. The tables are roughly: users, user_skills, goals, gap_skills, steps (content cache, state,
  order), check_attempts, path_events (history/diffs), llm_cache.
- **An injectable clock** (`now func() time.Time`), so the "≥ 3 days away" recap is testable. A **demo-only "advance a day"**
  control, shown only when `DEMO=1`, lets the video show coming back after missed days.
- **Package layout** (builder may adjust): `main.go` (wiring); `internal/graph`, `internal/profile`,
  `internal/gap`, `internal/path`, `internal/progress`, `internal/llm`, `internal/store`, `internal/web`.
  The domain packages don't import `web` or `llm` directly. They depend on small interfaces.
- **Tests:** table-driven unit tests for gap, ordering, recompute and replanning. `httptest` for the key handlers. All LLM
  behaviour is tested with the fake, including every fallback. `go vet` and `gofmt` stay clean, and `golangci-lint` is nice to have.
- **Run:** `ANTHROPIC_API_KEY=… go run .` → http://localhost:8080. The README covers this plus `LLM_MODE=off` and `DEMO=1`.

## 8. Repo & process

- `git init` here. Copy in `skills.json` and `.worklog/README.md`, keep the kit README as `docs/CHALLENGE.md`, write a new `README.md`.
- `CLAUDE.md` with project conventions (idiomatic Go rules, commit trailer rule, no secrets, fallback required for every
  LLM call). Committed along with `.claude/` settings.
- Early decision log entries: D1 Go as stack · D2 server-rendered + htmx · D3 deterministic core + LLM layer ·
  D4 SQLite/pure-Go driver · D5 Claude via official SDK · D6 check never blocks. Later decisions are logged as they happen.
- Session logs are exported at the end, with paths, emails and account IDs removed.

## 9. Demo (≤ 3 minutes) script

1. (0:00) The hook: "Learning paths you come back to." Create a profile from one sentence → editable profile. *(Skill profile)*
2. (0:30) Gap with transfer notes. Remove one skill and add one. *(Gap analysis)*
3. (0:55) Path with estimate. Open today's step, written in terms of TypeScript. *(Learning path, Agent)*
4. (1:20) Done → check → `right`. Next step. Skip a "likely known" step → diff banner. Answer a check badly →
   review step inserted. *(Progress check, path change, Agent)*
5. (2:10) "Advance 3 days" → recap card → today's step. *(Coming back)*
6. (2:30) Restart with `LLM_MODE=off`: the same flows still work with simpler content, and grading turns into self-report. *(Failure handling)*
7. (2:50) Extensions, if any.

## 10. Extensions (only after the five core capabilities are solid and demoed)

Candidates, in rough priority order. Each one must be shown in the video:
- "Argue with me about the order": a short chat where the LLM defends or changes step order, with the result applied as a path diff.
- Calendar file (.ics) export of a daily 20-minute slot.
- Export the path as Markdown.
- Re-check `check_pending` steps once the LLM is available again.

## 11. Five-day outline

- **Day 1:** install the Go toolchain (it isn't on this machine yet), repo setup, CLAUDE.md, graph loading, SQLite schema, profile (manual), gap + ordering with tests. Log D1–D4.
- **Day 2:** LLM client wrapper + fake, profile parsing, goal → targets, step outlines. Path page.
- **Day 3:** daily card, step content, check + grading, progress states, recompute + diff banner.
- **Day 4:** replanning rules, recap / advance-a-day, `LLM_MODE=off` pass over every screen, polish the daily card.
- **Day 5:** README, decision log tidy-up, session log export/scrub, record video. Extensions only if time allows.

## 12. Left to the builder

- Product name.
- Exact prompts and JSON schemas for each LLM job.
- Exact table columns and migration tool (hand-rolled is fine).
- Specific Claude model IDs (configurable). Timeouts can be tuned.
- Visual styling, within the "one calm card" direction. Use a small classless or minimal CSS file, no CSS framework build step.
- Contents of the goal-presets and fallback-outline seed file (a handful is enough for the demo).
