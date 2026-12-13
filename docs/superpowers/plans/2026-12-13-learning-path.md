# Learning Paths You Come Back To: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A local Go web service that turns a developer's skills and goal into a learning path of ~20-minute steps, with a daily one-card loop. Each step comes with an LLM-written check, and every LLM feature degrades gracefully when the LLM fails.

**Architecture:** The pure domain package (`internal/learn`) handles the gap, ordering, recompute, diffs and replanning rules, with no I/O.
`internal/coach` is the agent feature: each LLM job validates the model's structured output and falls back to seed data on any failure.
`internal/app` orchestrates the store, coach and domain per use case. `internal/web` is a thin `net/http` + `html/template` + htmx layer.
SQLite persists everything, including generated content, so content generated once never needs the LLM again.

**Tech Stack:**
- Go, latest stable version (needs ≥ 1.22 for method/path routing)
- `net/http`, `html/template`, `embed`, `log/slog`
- htmx 2.x, vendored
- SQLite through `modernc.org/sqlite`
- Claude through `github.com/anthropics/anthropic-sdk-go/v2`

**Spec:** `docs/superpowers/specs/2026-12-13-learning-path-design.md`. Read §5–§7 before any task. The challenge rules are in `docs/CHALLENGE.md`, which is created in Task 1.

## Global Constraints

- Only these external Go deps: `github.com/anthropics/anthropic-sdk-go/v2` and `modernc.org/sqlite`. No router, ORM, CSS framework or JS build.
- `gofmt -l .` prints nothing, and `go vet ./...` and `go test ./...` pass before every commit.
- No secrets anywhere: no API key in code, tests, logs, the DB, fixtures or commits. `.env*` and `*.db` are gitignored.
- Every commit that carries out a logged decision ends with a trailer line `Decision: Dn`, with one line per decision. The decision's
  entry in `.worklog/README.md` is in that commit or an earlier one. Never squash, rebase, amend pushed commits or force-push.
- Skill IDs are `int`: positive for `skills.json` skills, negative for custom skills.
- Levels: `0 none · 1 basics · 2 working · 3 strong`. The default target level is `2`, and a prerequisite's target level is `1`.
- `learn.StepMinutes = 20`. A gap skill expands to 3–6 steps.
- The recap shows when the last activity was ≥ 3 calendar days ago (local time).
- LLM call timeouts are 20 s (smart tier) and 10 s (fast tier). The SDK's built-in retry is set to `option.WithMaxRetries(1)`. Don't write retry loops.
- Default models are `claude-opus-5-5` (smart tier: parsing, targets, outlines, content, review, recap) and `claude-haiku-5-5`
  (fast tier: grading). They can be overridden by `LLM_MODEL` / `LLM_FAST_MODEL`.
- The check never blocks: every check UI offers "Skip check" and every non-`right` result offers "Mark done anyway".
- Env config: `ADDR` (default `:8080`), `DB_PATH` (default `learnpath.db`), `LLM_MODE` (`claude` | `off`, default `claude`),
  `LLM_FAIL_RATE` (0–1, default 0), `LLM_MODEL`, `LLM_FAST_MODEL`, `DEMO` (`1` shows the "advance a day" control).

## Review Focus

1. **A slow LLM on the daily card.** The card renders immediately. Content loads into it, and a hung call gives fallback content after the timeout instead of a spinner that never ends. *(Test in Task 8: `TestStepContentTimesOutToFallback`.)*
2. **The goal is already met, or every gap skill was removed.** The path is empty and Today shows "You've reached your goal" instead of erroring or panicking. *(Test in Task 9: `TestTodayWithEmptyPath`.)*
3. **Profile names with different case or whitespace.** `"Ana"` and `" ana "` pick the same profile, and an empty name is rejected. *(Test in Task 6: `TestCreateUserNormalizesName`.)*
4. **An empty or huge check answer.** An empty answer is rejected inline without calling the LLM, and an answer over 2000 chars is truncated before grading. *(Test in Task 9: `TestSubmitAnswerValidatesInput`.)*
5. **A step ID that belongs to another user or doesn't exist, and double-submitted Done.** These return 404, never a panic, and a second "accept" on an already-done step changes nothing. *(Tests in Task 9: `TestStepOwnership`, `TestAcceptDoneIsIdempotent`; Task 12: `TestForeignStepIs404`.)*

---

## File Structure

```
main.go                     wiring: config from env, open store, build llm client, coach, app, web; ListenAndServe
embed.go                    //go:embed data → var dataFS embed.FS
data/skills.json            copied from starter kit (unchanged)
data/overrides.json         grouping parents, inverted links, name aliases
data/presets.json           goal presets (fallback for goal → targets)
data/outlines.json          per-skill fallback outlines + generic outline
data/docs.json              skill name → official docs URL
internal/graph/graph.go     load skills + overrides; prerequisites; lookup by name/alias
internal/learn/types.go     domain types and constants
internal/learn/gap.go       Gap()
internal/learn/path.go      BuildPath(), Estimate(), Next()
internal/learn/progress.go  Recompute(), InsertAfter(), AfterCheck(), NeedsRecap()
internal/store/store.go     Open, migrations (embedded schema.sql), users/profile/targets/exclusions
internal/store/steps.go     outlines, steps, content, attempts, events, settings
internal/store/schema.sql
internal/llm/llm.go         Client interface, Request, Tier, ErrUnavailable, Off, Fake, Flaky
internal/llm/claude.go      Claude implementation
internal/coach/coach.go     Coach, Source, seeds loading
internal/coach/jobs.go      one method per LLM job + validation + fallback
internal/app/app.go         Service: use cases
internal/web/server.go      routes, handlers, cookie, template rendering
internal/web/templates/*.html
internal/web/static/htmx.min.js, app.css
CLAUDE.md, README.md, .gitignore, .worklog/README.md, docs/CHALLENGE.md
```

---

### Task 1: Toolchain, repo and skeleton server

**Files:**
- Create: `.gitignore`, `go.mod`, `main.go`, `embed.go`, `data/skills.json`, `docs/CHALLENGE.md`, `.worklog/README.md`, `CLAUDE.md`, `README.md`

**Interfaces:**
- Produces: `dataFS embed.FS` (package `main`), which contains `data/*.json`; a server answering `GET /healthz` → `200 ok`.

- [ ] **Step 1: Install Go.** Run `brew install go`, then `go version`. Expected: `go version go1.2x.x darwin/...` with x ≥ 22.
- [ ] **Step 2: Ask the user for the GitHub repo URL** they will publish to. Use `github.com/<owner>/<repo>` as the module path. Don't invent one.
- [ ] **Step 3: Init the repo.** `git init`. Copy from `/private/tmp/claude-501/s/241728261949/scratchpad/starter/repo`:
  `skills.json` → `data/skills.json`, `.worklog/README.md` → `.worklog/README.md`, `README.md` → `docs/CHALLENGE.md`.
  If the scratchpad copy is gone, re-clone `proxify-hackathons/go-beyond-your-stack-starter` there first.
  The design doc `docs/superpowers/` is already in the folder.
- [ ] **Step 4: Write `.gitignore`.** It must cover `*.db`, `*.db-*`, `.env*`, `/learnpath` (the binary) and `.DS_Store`.
- [ ] **Step 5: Write `CLAUDE.md`.** Project conventions for coding agents:
  - idiomatic Go rules (std lib first, errors as values wrapped with `%w`, no panics in handlers, small interfaces at the consumer, table-driven tests)
  - the Global Constraints above, verbatim
  - "every LLM call goes through `internal/coach` and has a fallback"
  - the commit trailer rule
  - a pointer to the spec and this plan
- [ ] **Step 6: Write `main.go` and `embed.go`.** `go mod init <module>`. In `main.go`, read `ADDR`, serve `GET /healthz` with `ok`, log with `slog`, and shut down gracefully
  on SIGINT using `http.Server.Shutdown`.
- [ ] **Step 7: Verify.** Run `go vet ./... && go build ./... && (go run . &) && sleep 1 && curl -s localhost:8080/healthz; kill %1`. Expected: `ok`.
- [ ] **Step 8: Start the work log and README.**
  - **`.worklog/README.md`:** delete the example, fill in the "About your build" table (Stack: Go; Interface: web UI; Coding agent: Claude Code + model; LLM: Claude Opus 5.5 / Haiku 5.5), and add **D1 Go as the stack** (options: Go/Kotlin/Java; why: idiomatic-score clarity, small stdlib web stack, explicit error handling for the failure path) and **D2 Server-rendered UI with html/template + htmx** (options: Go+htmx / terminal UI with Bubble Tea / Go API + React; see spec §4).
  - **`README.md`:** a stub naming the stack (Go) and the `go run .` command. Task 13 finishes it.
- [ ] **Step 9: Commit.**

```bash
git add -A
git commit -m "Bootstrap Go module, starter data and work log

Decision: D1
Decision: D2"
```

---

### Task 2: Skill graph with prerequisite overrides

**Files:**
- Create: `internal/graph/graph.go`, `internal/graph/graph_test.go`, `data/overrides.json`
- Modify: `.worklog/README.md` (add D7)

**Interfaces:**
- Produces:
  - `type Skill struct { ID int; Name string; ParentID int }` (`ParentID` 0 = root)
  - `func Load(fsys fs.FS) (*Graph, error)`, which reads `data/skills.json` and `data/overrides.json`. It fails if an override names an unknown skill.
  - `func (g *Graph) Skill(id int) (Skill, bool)`
  - `func (g *Graph) All() []Skill`, sorted by name
  - `func (g *Graph) Find(name string) (Skill, bool)`: case-insensitive, trims spaces, also matches aliases
  - `func (g *Graph) Prerequisites(id int) []int`: direct prerequisites only, ascending
  - `func (g *Graph) Name(id int) string`: `""` if unknown
  - `func (g *Graph) Index(id int) int`: the position in `skills.json`, or `math.MaxInt` if unknown, used for tie-breaks

`data/overrides.json` shape and required content:

```json
{
  "grouping": ["DevOps", "Project Management", "QA", "Mobile", "Design", "API", "MS 365", "Data Analytics", "AI"],
  "inverted": ["Kotlin"],
  "aliases": {"Go": "Golang", "React": "React.js", "Node": "Node.js", "Postgres": "PostgreSQL",
              "K8s": "Kubernetes", "TS": "TypeScript", "JS": "JavaScript", "Vue": "Vue.js", "Express": "Express.js"}
}
```

Semantics: a child whose parent is in `grouping` has no prerequisite from that link. A child named in `inverted` is a
prerequisite *of* its parent instead (Kotlin → Android). Every other parent link is a prerequisite of the child.

- [ ] **Step 1: Write the failing tests** (`Load(os.DirFS("../.."))`):

```go
func TestPrerequisites(t *testing.T) {
	g := mustLoad(t)
	id := func(n string) int { s, ok := g.Find(n); if !ok { t.Fatalf("missing %q", n) }; return s.ID }
	tests := []struct{ skill string; want []int }{
		{"Laravel", []int{id("PHP")}},
		{"Kubernetes", nil},              // DevOps is grouping-only
		{"REST API", nil},                // API is grouping-only
		{"Android", []int{id("Kotlin")}}, // inverted link
		{"Kotlin", nil},
		{"Azure DevOps", []int{id("Azure")}},
		{"Next.js", []int{id("Node.js")}},
		{"SQL", nil},
	}
	for _, tt := range tests { /* compare g.Prerequisites(id(tt.skill)) with tt.want */ }
}
func TestFindAliasesAndCase(t *testing.T) // Find(" go ") → Golang; Find("react") → React.js; Find("nope") → false
func TestLoadRejectsUnknownOverride(t *testing.T) // fstest.MapFS with grouping ["Nope"] → error
```

- [ ] **Step 2: Run** `go test ./internal/graph/`. Expected: FAIL (package doesn't compile).
- [ ] **Step 3: Implement `internal/graph/graph.go`.** Decode `parent_id` with `*int`. Build a reverse map for inverted links when the graph loads.
- [ ] **Step 4: Run** `go test ./internal/graph/`. Expected: PASS.
- [ ] **Step 5: Add D7 to the work log** (prerequisite / grouping-only / inverted parent links; spec §6.1 calls this out). Then commit with trailer `Decision: D7`.

---

### Task 3: Domain types and gap analysis

**Files:**
- Create: `internal/learn/types.go`, `internal/learn/gap.go`, `internal/learn/gap_test.go`
- Modify: `.worklog/README.md` (D3, D8)

**Interfaces:**
- Produces (`package learn`):

```go
const StepMinutes = 20
type Level int // LevelNone=0, LevelBasics=1, LevelWorking=2, LevelStrong=3
type GoalKind string // GoalRole="role", GoalProject="project", GoalStack="stack"
type Goal struct { Kind GoalKind; Text string }
type UserSkill struct { SkillID int; Name string; Level Level }
type Profile struct { UserID int64; Name string; Years int; Skills []UserSkill; Goal Goal; PacePerWeek int }
type Target struct { SkillID int; Name string; Level Level; Source string } // Source: "llm" | "preset" | "user" | "prereq"
type GapSkill struct { SkillID int; Name string; Have, Need Level; Note string }
type StepDraft struct { Title, Goal string; LikelyKnown bool }
type Outline struct { SkillID int; Note string; Priority int; Steps []StepDraft } // Priority 1 (first) .. 5
type StepState string // StateUpcoming, StateDone, StateVerified, StateSkipped
type StepKind string  // KindLesson="lesson", KindReview="review"
type Step struct {
	ID int64; SkillID int; SkillName string; Position int; Kind StepKind
	Title, Goal string; LikelyKnown bool; State StepState; CheckPending bool; CompletedAt time.Time
}
type Content struct { Body, Task, DocsURL, Question string }
type Verdict string // VerdictRight, VerdictClose, VerdictOff, VerdictUnchecked
type Grade struct { Verdict Verdict; Feedback string }
type Attempt struct { StepID int64; SkillID int; Verdict Verdict; At time.Time }
type Diff struct { Added, Removed, MinutesBefore, MinutesAfter int }
type PathEvent struct { At time.Time; Reason string; Diff Diff }
type SkillGraph interface { Prerequisites(id int) []int; Name(id int) string; Index(id int) int }
```

- `func Gap(p Profile, targets []Target, g SkillGraph, excluded map[int]bool) []GapSkill`:
  - Expand targets with the transitive prerequisites from `g`, each with `Need: LevelBasics`, unless that skill is already a target with a higher need.
  - Drop excluded skills.
  - Keep the skills where the user's level (0 if absent) < need.
  - Sort by `g.Index`, then `SkillID`.
  - `Note` is left empty; the coach fills it.

- [ ] **Step 1: Write the failing tests** using a tiny fake graph (`fakeGraph` map: Laravel(4) → PHP(1); custom −1 has no prereqs):

```go
func TestGap(t *testing.T) {
	tests := []struct {
		name     string
		skills   []UserSkill
		targets  []Target
		excluded map[int]bool
		want     []GapSkill // compare SkillID, Have, Need only
	}{
		{"adds prerequisite at basics", nil, []Target{{SkillID: 4, Level: 2}}, nil,
			[]GapSkill{{SkillID: 1, Have: 0, Need: 1}, {SkillID: 4, Have: 0, Need: 2}}},
		{"known prerequisite drops out", []UserSkill{{SkillID: 1, Level: 2}}, []Target{{SkillID: 4, Level: 2}}, nil,
			[]GapSkill{{SkillID: 4, Have: 0, Need: 2}}},
		{"explicit higher target beats prereq level", nil, []Target{{SkillID: 4, Level: 2}, {SkillID: 1, Level: 3}}, nil,
			[]GapSkill{{SkillID: 1, Need: 3}, {SkillID: 4, Need: 2}}},
		{"excluded skill removed", nil, []Target{{SkillID: 4, Level: 2}}, map[int]bool{1: true},
			[]GapSkill{{SkillID: 4, Need: 2}}},
		{"level met means no gap", []UserSkill{{SkillID: 4, Level: 3}}, []Target{{SkillID: 4, Level: 2}}, map[int]bool{1: true}, nil},
		{"custom skill passes through", nil, []Target{{SkillID: -1, Name: "htmx", Level: 2}}, nil,
			[]GapSkill{{SkillID: -1, Need: 2}}},
	}
	// run Gap and compare
}
```

- [ ] **Step 2: Run** `go test ./internal/learn/`. Expected: FAIL.
- [ ] **Step 3: Implement** `types.go` (types, constants, `String()` not needed) and `gap.go`.
- [ ] **Step 4: Run** `go test ./internal/learn/`. Expected: PASS.
- [ ] **Step 5: Add D3 and D8 to the work log.**
  - **D3:** deterministic core + LLM layer (spec §4).
  - **D8:** a single `learn` domain package instead of separate gap/path/progress packages. They share every type, and splitting them would only add import noise. This is a deliberate adjustment to spec §7.

  Commit with trailers `Decision: D3` and `Decision: D8`.

---

### Task 4: Path building, ordering and estimate

**Files:**
- Create: `internal/learn/path.go`, `internal/learn/path_test.go`

**Interfaces:**
- Consumes: Task 3 types.
- Produces:
  - `func BuildPath(gap []GapSkill, outlines map[int]Outline, g SkillGraph) []Step`. One `KindLesson` step per outline draft, in
    draft order. All steps are `StateUpcoming` with `Position` 0..n−1. A gap skill with no outline is skipped; the caller always supplies one.
  - `type Estimate struct { Steps, Minutes, Weeks int }`
  - `func EstimateOf(steps []Step, perWeek int) Estimate`. It counts upcoming steps only: `Minutes = n*StepMinutes`,
    `Weeks = ceil(n/perWeek)`. A `perWeek` ≤ 0 is treated as 5.
  - `func Next(steps []Step) (Step, bool)`: the first `StateUpcoming` step by `Position`.

**The ordering algorithm** (the tests don't fully determine it): Kahn's topological sort over gap skills. Edges come from
`g.Prerequisites`, restricted to skills in the gap. When several skills are ready, pick the lowest `Outline.Priority`, then the lowest
`g.Index`, then the lowest `SkillID`. All steps of a skill stay together. If there's a cycle (it shouldn't happen), append the rest in tie-break order.

- [ ] **Step 1: Write the failing tests:**

```go
func TestBuildPathOrdersPrerequisitesFirst(t *testing.T)   // Laravel(prio 1) + PHP(prio 5) → PHP steps before Laravel steps
func TestBuildPathTieBreaksByPriorityThenIndex(t *testing.T) // two unrelated skills: prio 1 first; equal prio → lower Index first
func TestBuildPathPositionsAndState(t *testing.T)          // positions 0..n-1 contiguous, all upcoming, kind lesson, titles in draft order
func TestEstimateOf(t *testing.T) // 14 upcoming + 3 done, perWeek 5 → {Steps:14, Minutes:280, Weeks:3}; perWeek 0 → Weeks 3; none → zeros
func TestNext(t *testing.T)       // skips done/verified/skipped; returns false when none upcoming
```

- [ ] **Step 2: Run** `go test ./internal/learn/`. Expected: FAIL.
- [ ] **Step 3: Implement** `path.go`.
- [ ] **Step 4: Run** `go test ./internal/learn/`. Expected: PASS.
- [ ] **Step 5: Commit** with trailer `Decision: D3`.

---

### Task 5: Recompute, diff and replanning rules

**Files:**
- Create: `internal/learn/progress.go`, `internal/learn/progress_test.go`

**Interfaces:**
- Produces:
  - `func Recompute(current, fresh []Step) ([]Step, Diff)`:
    - **Kept:** every non-upcoming step of `current`, in its existing order.
    - **Then:** the `fresh` steps whose `(SkillID, Title)` doesn't match a kept step.
    - **Upcoming review steps** in `current`: carried over and placed just before the first fresh step with the same `SkillID`. They're dropped if that skill no longer has fresh steps.
    - Each carried-over step keeps its `ID`. A fresh step whose `(SkillID, Title)` matches an upcoming step in `current` takes that step's `ID`, so cached content survives.
    - Renumber `Position`.
    - **Diff:** `Added` = upcoming steps in the result whose key wasn't upcoming in `current`. `Removed` = the reverse. Minutes are upcoming × 20, before and after.
  - `func InsertAfter(steps []Step, afterID int64, s Step) []Step`: inserts `s` (upcoming) right after `afterID` and renumbers.
    If `afterID` isn't found, `s` is appended.
  - `type Followup int`: `FollowupNone`, `FollowupReview`, `FollowupOfferSkipSkill`
  - `func AfterCheck(prior []Attempt, current Attempt) Followup`:
    - `off` → `FollowupReview`.
    - `right`, and the most recent prior attempt for the same skill (on a different step) was also `right` → `FollowupOfferSkipSkill`.
    - Otherwise → `FollowupNone`.
  - `func NeedsRecap(lastActive, now time.Time) bool`: false if `lastActive` is zero, otherwise ≥ 3 calendar days apart in `now.Location()`.

- [ ] **Step 1: Write the failing tests:**

```go
func TestRecomputeKeepsHistoryAndDiffs(t *testing.T)
// current: A1 done, A2 upcoming, B1 upcoming; fresh: A1, A2, C1 → result: A1(done, same ID), A2(same ID), C1; Diff{Added:1, Removed:1, MinutesBefore:40, MinutesAfter:40}
func TestRecomputeCarriesReviewStep(t *testing.T)
// current has upcoming review R for skill A; fresh has A2 → R placed right before A2; skill A gone from fresh → R dropped
func TestRecomputeNoChange(t *testing.T) // identical → Diff{Added:0, Removed:0} and IDs preserved
func TestInsertAfter(t *testing.T)
func TestAfterCheck(t *testing.T) // table: off→Review; right after right(other step, same skill)→OfferSkip; right after close→None; right after right on another skill→None; first right→None
func TestNeedsRecap(t *testing.T)
// zero→false; Mon 23:00 → Thu 07:00 (3 calendar days)→true; Mon 08:00 → Wed 22:00→false
```

- [ ] **Step 2: Run** `go test ./internal/learn/`. Expected: FAIL.
- [ ] **Step 3: Implement** `progress.go`.
- [ ] **Step 4: Run** `go test ./internal/learn/`. Expected: PASS.
- [ ] **Step 5: Commit** with trailer `Decision: D3`.

---

### Task 6: SQLite store

**Files:**
- Create: `internal/store/store.go`, `internal/store/steps.go`, `internal/store/schema.sql`, `internal/store/store_test.go`
- Modify: `.worklog/README.md` (D4)

**Interfaces:**
- Consumes: `learn` types.
- Produces (`*store.Store`, every method takes `ctx context.Context` first; "not found" is returned as `store.ErrNotFound`):

```go
func Open(path string) (*Store, error) // ":memory:" allowed; sets PRAGMA foreign_keys=ON, busy_timeout=5000; runs schema.sql (CREATE ... IF NOT EXISTS)
func (s *Store) Close() error
func (s *Store) CreateOrGetUser(ctx, name string) (int64, error) // trims, case-insensitive unique; "" → ErrInvalidName
func (s *Store) Users(ctx) ([]learn.Profile, error)                // ID + Name only, by name
func (s *Store) Profile(ctx, uid int64) (learn.Profile, error)
func (s *Store) SaveProfile(ctx, p learn.Profile) error           // replaces skills; PacePerWeek 0 → 5
func (s *Store) AddCustomSkill(ctx, uid int64, name string) (int, error) // returns negative ID; same name twice → same ID
func (s *Store) SaveTargets(ctx, uid int64, ts []learn.Target) error   // replaces
func (s *Store) Targets(ctx, uid int64) ([]learn.Target, error)
func (s *Store) SetExcluded(ctx, uid int64, skillID int, excluded bool) error
func (s *Store) Excluded(ctx, uid int64) (map[int]bool, error)
func (s *Store) SaveOutline(ctx, uid int64, o learn.Outline, source string) error
func (s *Store) Outlines(ctx, uid int64) (map[int]learn.Outline, error)
func (s *Store) ReplaceSteps(ctx, uid int64, steps []learn.Step) ([]learn.Step, error) // one tx: update ID≠0, insert ID==0, delete user's steps not present; returns with IDs
func (s *Store) Steps(ctx, uid int64) ([]learn.Step, error)        // by Position
func (s *Store) Step(ctx, uid, stepID int64) (learn.Step, error)   // ErrNotFound if not this user's
func (s *Store) UpdateStep(ctx, uid int64, st learn.Step) error
func (s *Store) SaveContent(ctx, stepID int64, c learn.Content, source string) error
func (s *Store) Content(ctx, stepID int64) (c learn.Content, source string, err error) // ErrNotFound if none
func (s *Store) AddAttempt(ctx, uid int64, a learn.Attempt, answer, feedback string) error
func (s *Store) Attempts(ctx, uid int64, skillID int) ([]learn.Attempt, error) // chronological
func (s *Store) AddEvent(ctx, uid int64, e learn.PathEvent) error
func (s *Store) Events(ctx, uid int64) ([]learn.PathEvent, error)  // newest first
func (s *Store) TouchActivity(ctx, uid int64, at time.Time) error
func (s *Store) LastActivity(ctx, uid int64) (time.Time, error)    // zero if never
func (s *Store) ClockOffsetDays(ctx) (int, error)
func (s *Store) SetClockOffsetDays(ctx, days int) error
```

The schema has these tables: `users`, `user_skills`, `custom_skills`, `targets`, `exclusions`, `outlines` (JSON column for steps),
`steps`, `step_content`, `check_attempts`, `path_events`, `settings`. Store times as RFC 3339 UTC text.

- [ ] **Step 1: Add the dependency.** Run `go get modernc.org/sqlite`.
- [ ] **Step 2: Write the failing tests** (each test uses `Open(filepath.Join(t.TempDir(), "t.db"))`):

```go
func TestCreateUserNormalizesName(t *testing.T) // "Ana" and " ana " → same ID; "" and "   " → ErrInvalidName
func TestProfileRoundTrip(t *testing.T)         // save skills/levels/years/goal/pace → Profile equals input; pace 0 saved as 5
func TestCustomSkillIDsAreNegativeAndStable(t *testing.T)
func TestReplaceStepsKeepsIDs(t *testing.T)     // insert 3; replace with [s0(ID kept), s2(ID kept), new] → s1 deleted, new gets ID, order by Position
func TestStepOwnership(t *testing.T)            // user B asking for user A's step → ErrNotFound
func TestContentAttemptsEvents(t *testing.T)    // round-trips; Attempts filtered by skill, chronological; Events newest first
func TestActivityAndClockOffset(t *testing.T)
```

- [ ] **Step 3: Run** `go test ./internal/store/`. Expected: FAIL.
- [ ] **Step 4: Implement** `store.go`, `steps.go` and `schema.sql` (embed `schema.sql`).
- [ ] **Step 5: Run** `go test ./internal/store/`. Expected: PASS.
- [ ] **Step 6: Add D4 to the work log** (SQLite through the pure-Go driver: no cgo, single file, `go run` works anywhere). Commit with trailer `Decision: D4`.

---

### Task 7: LLM client

**Files:**
- Create: `internal/llm/llm.go`, `internal/llm/claude.go`, `internal/llm/llm_test.go`, `internal/llm/claude_live_test.go`
- Modify: `.worklog/README.md` (D5)

**Interfaces:**
- Produces:

```go
var ErrUnavailable = errors.New("llm unavailable")
type Tier int // TierSmart, TierFast
type Request struct {
	Tier      Tier
	System    string
	Prompt    string
	Schema    map[string]any // JSON Schema of the expected object
	MaxTokens int64          // 0 → 4096
}
type Client interface {
	// JSON returns a JSON object that matches req.Schema, or an error.
	// Every failure (timeout, HTTP error, refusal, max_tokens, empty output) wraps ErrUnavailable.
	JSON(ctx context.Context, req Request) ([]byte, error)
}
type Off struct{}                                           // always ErrUnavailable
type Fake struct { mu sync.Mutex; Respond func(Request) ([]byte, error); Calls []Request } // records calls
type Flaky struct { Next Client; FailRate float64; Rand *rand.Rand } // fails with ErrUnavailable at FailRate
type ClaudeConfig struct { Model, FastModel string; SmartTimeout, FastTimeout time.Duration }
func NewClaude(cfg ClaudeConfig) *Claude // anthropic.NewClient(option.WithMaxRetries(1)); picks up ANTHROPIC_API_KEY or `ant auth login`
```

**Claude implementation decisions:**
- Wrap each call in `context.WithTimeout` (smart 20 s, fast 10 s).
- Use the model for the request's tier.
- Ask for JSON through **structured outputs** (`output_config.format` with a JSON-schema format built from `req.Schema`). The Go field names aren't in our reference: write the call first and let the compiler point to the right `OutputConfig` types.
- Set effort `low` through `OutputConfig.Effort`.
- Don't set `Thinking` (adaptive is the default on these models).
- On the smart tier (`claude-opus-5-5`), send the server-side refusal fallback: the beta `server-side-fallback-2026-07-01` plus `anthropic.BetaFallbacksParamOfDefault()`, through `client.Beta.Messages.New`. Don't send it on the fast tier: Haiku 5.5 has no server-side fallback and rejects it.
- Check `StopReason` before reading content. `refusal` and `max_tokens` both return `fmt.Errorf("%w: stop reason %s", ErrUnavailable, ...)`.
- Classify API errors with `errors.As(err, &apierr *anthropic.Error)` and log `StatusCode` with `slog`. Never log the key or the prompt body at Info level.

- [ ] **Step 1: Add the dependency.** Run `go get github.com/anthropics/anthropic-sdk-go/v2`.
- [ ] **Step 2: Write the failing tests:**

```go
func TestOffAlwaysUnavailable(t *testing.T) // errors.Is(err, ErrUnavailable)
func TestFakeRecordsCalls(t *testing.T)
func TestFlaky(t *testing.T) // FailRate 1 → always ErrUnavailable, Next never called; FailRate 0 → passes through
```

  `claude_live_test.go` runs only when `LLM_LIVE=1`; otherwise it calls `t.Skip`. It makes one real smart-tier call with a 1-field schema and asserts
  valid JSON. It also makes one call with a 1 ms timeout and asserts `errors.Is(err, ErrUnavailable)`.
- [ ] **Step 3: Run** `go test ./internal/llm/`. Expected: FAIL.
- [ ] **Step 4: Implement** `llm.go` and `claude.go`.
- [ ] **Step 5: Run** `go test ./internal/llm/` (PASS). Then run `LLM_LIVE=1 go test ./internal/llm/ -run Live -v`. If no credential is
  set up, ask the user to run `! ant auth login` (or export `ANTHROPIC_API_KEY`) and wait. Expected: PASS.
- [ ] **Step 6: Add D5 to the work log.**
  - Claude through the official SDK.
  - Opus 5.5 for generation, Haiku 5.5 for grading (latency).
  - Structured outputs.
  - The SDK's own retry, set to 1.
  - Server-side refusal fallback.

  Commit with trailer `Decision: D5`.

---

### Task 8: Coach: the agent feature with fallbacks

**Files:**
- Create: `internal/coach/coach.go`, `internal/coach/jobs.go`, `internal/coach/coach_test.go`, `data/presets.json`, `data/outlines.json`, `data/docs.json`
- Modify: `.worklog/README.md` (D6)

**Interfaces:**
- Consumes: `llm.Client`, `*graph.Graph`, `learn` types.
- Produces:

```go
type Source string // SourceLLM = "llm", SourceFallback = "fallback"
type Preset struct { Name string; Keywords []string; Targets []string; Level learn.Level }
type Seeds struct {
	Presets        []Preset
	Outlines       map[string][]learn.StepDraft // by skill name
	GenericOutline []learn.StepDraft            // titles/goals contain "%s" for the skill name
	Docs           map[string]string            // skill name → https URL
}
func LoadSeeds(fsys fs.FS) (Seeds, error)
func New(c llm.Client, g *graph.Graph, s Seeds, log *slog.Logger) *Coach
func (c *Coach) ParseProfile(ctx context.Context, text string) (learn.Profile, Source)
func (c *Coach) Targets(ctx context.Context, p learn.Profile) ([]learn.Target, Source)
func (c *Coach) Outline(ctx context.Context, p learn.Profile, gs learn.GapSkill) (learn.Outline, Source)
func (c *Coach) StepContent(ctx context.Context, p learn.Profile, s learn.Step) (learn.Content, Source)
func (c *Coach) Grade(ctx context.Context, s learn.Step, ct learn.Content, answer string) (learn.Grade, Source)
func (c *Coach) ReviewStep(ctx context.Context, s learn.Step, ct learn.Content, answer string) (learn.StepDraft, Source)
func (c *Coach) Recap(ctx context.Context, done []learn.Step) ([]string, Source)
```

**Validation and fallback rules.** Any `llm` error, or output that fails validation, gives the fallback. There is no second LLM retry, because the SDK already retried.

| Job | Valid when | After validation | Fallback |
|---|---|---|---|
| ParseProfile | ≥1 skill or non-empty goal text | skill names → `graph.Find` (unmatched → custom: `SkillID 0`, `Name` kept; the app assigns IDs); levels clamped 0–3; unknown goal kind → `role`; years clamped 0–50 | `Profile{Goal: {Kind: role, Text: text}}` + `SourceFallback` (UI shows the manual picker) |
| Targets | ≥1 name resolves through `graph.Find` | unresolved names dropped; `Source:"llm"`; level clamped 1–3, default 2 | first preset whose keyword appears (case-insensitive) in goal text, targets resolved through Find; none → `nil` |
| Outline | 3–6 steps, each with a non-empty title | >6 → first 6; priority clamped 1–5 (default 3); note ≤ 200 chars | `Seeds.Outlines[name]`, else `GenericOutline` formatted with the name; priority 3; no note |
| StepContent | non-empty body and question | DocsURL must start with `https://`, else `Seeds.Docs[skill]` or `""` | `Content{Body: step.Goal, DocsURL: Seeds.Docs[skill]}` (no question → app skips the check) |
| Grade | verdict ∈ {right, close, off} | feedback ≤ 300 chars | `Grade{Verdict: unchecked}` |
| ReviewStep | non-empty title | — | `StepDraft{Title: "Review: " + s.Title, Goal: s.Goal}` |
| Recap | 1–3 non-empty bullets | — | titles of the last ≤ 3 `done` steps |

Prompts and schemas are the builder's call (spec §12). Every prompt that writes content must include the user's known skills, so the
LLM frames new ideas in terms of what they already know (spec §5.2). The graph's skill names go into the Targets prompt.
Seed files need at least: 3 presets ("Go backend developer", "Kotlin Android developer", "Data engineer"), outlines for
Golang, Docker and PostgreSQL, the generic 4-step outline from spec §6.3, and docs links for every skill used by the presets.

- [ ] **Step 1: Write the failing tests.** They use `llm.Fake` and the real graph and seeds loaded from `os.DirFS("../..")`. Each job gets a valid-output case, an invalid-output case and an `llm.Off` case:

```go
func TestParseProfile(t *testing.T)   // valid JSON: "Go" → Golang ID, "htmx" → custom (SkillID 0), level 7 → 3; Off → fallback w/ Goal.Text=input
func TestTargets(t *testing.T)        // unknown names dropped; all unknown → preset match on "backend developer in Go"; nothing matches → nil
func TestOutline(t *testing.T)        // 8 steps → 6; 2 steps → fallback; Golang fallback uses seed outline; unknown skill → generic with name substituted
func TestStepContent(t *testing.T)    // "javascript:alert(1)" docs URL replaced; Off → fallback with docs link
func TestGrade(t *testing.T)          // "maybe" verdict → unchecked fallback; valid "close" passes through
func TestReviewStepAndRecap(t *testing.T)
func TestStepContentTimesOutToFallback(t *testing.T)
// Fake.Respond blocks until ctx.Done() and returns ctx.Err() wrapped in ErrUnavailable; ctx with 50ms deadline →
// returns fallback within 1s
```

- [ ] **Step 2: Run** `go test ./internal/coach/`. Expected: FAIL.
- [ ] **Step 3: Write the seed files.** Implement `coach.go` (`New`, `LoadSeeds`) and `jobs.go`.
- [ ] **Step 4: Run** `go test ./internal/coach/`. Expected: PASS.
- [ ] **Step 5: Add D6 to the work log** (every LLM job has a validated fallback; the check never blocks; failures degrade to self-report). Commit with trailer `Decision: D6`.

---

### Task 9: App service (use cases)

**Files:**
- Create: `internal/app/app.go`, `internal/app/app_test.go`

**Interfaces:**
- Consumes: `*store.Store`, `*coach.Coach`, `*graph.Graph`, `learn`.
- Produces:

```go
type Service struct { /* store, coach, graph, now func() time.Time */ }
func New(st *store.Store, co *coach.Coach, g *graph.Graph, now func() time.Time) *Service
func (s *Service) Now(ctx context.Context) time.Time // now() + ClockOffsetDays
func (s *Service) Login(ctx, name string) (int64, error)
func (s *Service) ParseIntro(ctx, text string) (learn.Profile, coach.Source)            // not saved
func (s *Service) SaveProfile(ctx, p learn.Profile) (learn.Diff, error)
func (s *Service) Replan(ctx, uid int64, reason string) (learn.Diff, error)
func (s *Service) GapView(ctx, uid int64) ([]learn.GapSkill, error)                    // with Note from cached outlines
func (s *Service) RemoveGapSkill(ctx, uid int64, skillID int) (learn.Diff, error)
func (s *Service) AddGapSkill(ctx, uid int64, skillID int) (learn.Diff, error)
type Today struct { Step *learn.Step; Done, Total int; Estimate learn.Estimate; Recap []string; RecapSource coach.Source; GoalReached bool }
func (s *Service) Today(ctx, uid int64) (Today, error)
func (s *Service) Content(ctx, uid, stepID int64) (learn.Content, coach.Source, error)
type CheckResult struct { Grade learn.Grade; Followup learn.Followup; Diff *learn.Diff; Next *learn.Step; Accepted bool }
func (s *Service) SubmitAnswer(ctx, uid, stepID int64, answer string) (CheckResult, error)
func (s *Service) AcceptDone(ctx, uid, stepID int64) (*learn.Step, error)              // returns next step
type SkipResult struct { Diff learn.Diff; OfferSkillID int; OfferSkillName string }
func (s *Service) SkipStep(ctx, uid, stepID int64) (SkipResult, error)
func (s *Service) SkipRestOfSkill(ctx, uid int64, skillID int) (learn.Diff, error)
type PathView struct { Steps []learn.Step; Estimate learn.Estimate; Events []learn.PathEvent }
func (s *Service) Path(ctx, uid int64) (PathView, error)
func (s *Service) AdvanceDay(ctx) error
var ErrEmptyAnswer = errors.New("empty answer")
```

**Behaviour the implementation must follow:**
- **SaveProfile:**
  - Custom skills with `SkillID 0` get IDs from `AddCustomSkill`.
  - Save the profile.
  - If the goal text changed, or there are no targets yet: `coach.Targets` → `SaveTargets`.
  - Then `Replan(..., "profile updated")`.
- **Replan:**
  - Run `learn.Gap`.
  - For each gap skill without a cached outline: `coach.Outline` → `SaveOutline`.
  - Run `BuildPath`, then `Recompute` with the current steps, then `ReplaceSteps`.
  - Add a `PathEvent` when the diff is non-zero or no steps existed before.
- **SubmitAnswer:**
  - A trimmed empty answer → `ErrEmptyAnswer`, with no LLM call.
  - Truncate the answer to 2000 runes.
  - Grade it and record the attempt.
  - `right` → state `verified`, plus a followup from `AfterCheck`.
  - `close` → no state change.
  - `off` → no state change, and insert a review step from `coach.ReviewStep` with `InsertAfter`, plus an event.
  - `unchecked` → state `done` with `CheckPending=true`, and `Accepted=true`.
  - Every state change sets `CompletedAt=Now` and calls `TouchActivity`.
- **AcceptDone:** an upcoming step → `done` (self-reported). A step that's already done or verified → no change, no error.
- **SkipStep:**
  - Set the step to `skipped`, with diff `Removed:1` and an event.
  - `OfferSkillID` is set when the skill still has upcoming steps.
- **SkipRestOfSkill:** set the user's level for that skill to the gap's `Need`, then `Replan(..., "skipped rest of <skill>")`.
- **Today:**
  - `Step` = `learn.Next`.
  - If there's no upcoming step and the path isn't empty → `GoalReached`. An empty path is also `GoalReached`.
  - The recap is generated when `NeedsRecap(LastActivity, Now)`.

- [ ] **Step 1: Write the failing tests.** Set up with a temp-file store, the real graph and seeds, `coach.New(fake, ...)`, and a fixed `now`. A helper
  `scriptedFake` answers by inspecting `req.System` for a job marker. Each coach job puts a stable marker such as `[job:outline]` in its system prompt;
  add that to Task 8's prompts.

```go
func TestOnboardingBuildsPath(t *testing.T) // ParseIntro→SaveProfile→Today: Step non-nil, Total = sum of outline steps, one PathEvent
func TestOnboardingWithLLMOff(t *testing.T) // coach on llm.Off + manual profile w/ goal "Go backend developer" → preset targets → generic/seed outlines → path exists
func TestRemoveAndAddGapSkillDiffs(t *testing.T) // remove → Diff.Removed == that skill's steps; add back → Added equal; done steps untouched
func TestSubmitAnswerVerdicts(t *testing.T) // right→verified; close→upcoming; off→review step inserted after it; unchecked→done+CheckPending
func TestSubmitAnswerValidatesInput(t *testing.T) // "  " → ErrEmptyAnswer and fake.Calls unchanged; 5000-rune answer → prompt contains ≤2000 runes of it
func TestTwoRightsOfferSkip(t *testing.T)
func TestSkipStepAndRestOfSkill(t *testing.T) // skip → Removed 1 + offer; SkipRestOfSkill → that skill has no upcoming steps; event recorded
func TestAcceptDoneIsIdempotent(t *testing.T)
func TestStepOwnership(t *testing.T)          // user B: Content/SubmitAnswer/AcceptDone/SkipStep on A's step → store.ErrNotFound
func TestTodayWithEmptyPath(t *testing.T)     // all gap skills removed → GoalReached, Step nil, no error
func TestRecapAfterThreeDays(t *testing.T)    // AcceptDone at day 0; AdvanceDay ×3 → Today.Recap non-empty; with llm.Off → titles
```

- [ ] **Step 2: Run** `go test ./internal/app/`. Expected: FAIL.
- [ ] **Step 3: Implement** `app.go`.
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** with trailers `Decision: D3` and `Decision: D6`.

---

### Task 10: Web: layout, profile picker, intro and profile editing

**Files:**
- Create: `internal/web/server.go`, `internal/web/profile.go`, `internal/web/templates/{layout,who,intro,profile}.html`, `internal/web/static/{htmx.min.js,app.css}`, `internal/web/web_test.go`
- Modify: `main.go` (full wiring from env)

**Interfaces:**
- Consumes: `*app.Service`, `*graph.Graph`.
- Produces: `func New(svc *app.Service, g *graph.Graph, demo bool, log *slog.Logger) http.Handler`. The routes in this task are:

| Route | Behaviour |
|---|---|
| `GET /` | no `uid` cookie → redirect `/who`; profile has no goal → `/intro`; else today card (Task 12) |
| `GET /who` | list profiles + "new name" field |
| `POST /who` | `Login(name)` → set cookie `uid` (HttpOnly, SameSite=Lax, 1 year) → redirect `/` |
| `GET /intro` | one textarea + submit |
| `POST /intro` | `ParseIntro` → render `profile.html` pre-filled (unsaved); fallback → empty picker + note "Couldn't read that automatically, so pick your skills below" |
| `GET /profile` | edit current profile |
| `POST /profile` | parse form (skill id/name + level per row, years, goal kind/text, pace) → `SaveProfile` → redirect `/gap` |

**Decisions:**
- Templates are parsed once at startup from embedded FS: one `layout.html` plus a page per file.
- A helper `render(w, name, data)` returns 500 with a log line on template error. Handlers never panic.
- `app.css` is a small hand-written stylesheet for one calm, centered card with a max width of 36rem. Builder's choice of style, no framework.
- Download htmx 2.x to `static/htmx.min.js`: `curl -sSL https://unpkg.com/htmx.org@2/dist/htmx.min.js -o internal/web/static/htmx.min.js`.
- `main.go`:
  - Reads the env config (Global Constraints).
  - Uses `llm.Off{}` when `LLM_MODE=off`, otherwise `NewClaude`. Wraps it in `Flaky` when `LLM_FAIL_RATE>0`.
  - Logs which mode is active.

- [ ] **Step 1: Write the failing tests** (`httptest`, temp store, coach on `llm.Off`):

```go
func TestRootRedirectsToWhoWithoutCookie(t *testing.T) // 303 Location /who
func TestLoginSetsCookieAndRedirects(t *testing.T)
func TestIntroFallbackShowsPicker(t *testing.T)        // POST /intro with Off → body contains "pick your skills"
func TestSaveProfileRedirectsToGap(t *testing.T)
```

- [ ] **Step 2: Run** `go test ./internal/web/`. Expected: FAIL.
- [ ] **Step 3: Implement** the files above, plus the `main.go` wiring.
- [ ] **Step 4: Run** `go test ./...` (PASS). Then run `LLM_MODE=off go run .` and click through `/who → /intro → /profile` in a browser. Expected: no errors in the log.
- [ ] **Step 5: Commit** with trailer `Decision: D2`.

---

### Task 11: Web: gap and path pages

**Files:**
- Create: `internal/web/path.go`, `internal/web/templates/{gap,path,banner}.html`
- Modify: `internal/web/web_test.go`

**Routes:**

| Route | Behaviour |
|---|---|
| `GET /gap` | gap skills with Have→Need and transfer note; remove button per skill; "add skill" select from `graph.All()`; "See your path" link |
| `POST /gap/remove/{skillID}` | `RemoveGapSkill` → htmx: re-render gap list + `banner.html` with the diff; non-htmx: redirect `/gap` |
| `POST /gap/add` | form `skill_id` → `AddGapSkill` → same as above |
| `GET /path` | estimate line ("14 steps · ~4 h 40 min · ~3 weeks at 5 sessions/week"), steps with state marks (✓ done, ✓✓ verified, skipped, next, upcoming; review steps labelled), path history from `Events` |

`banner.html` is shared with Task 12. It renders `+A steps, −R steps, done steps kept, new estimate ~W weeks` and is
hidden when the diff is all zeros.

- [ ] **Step 1: Write the failing tests:**

```go
func TestRemoveGapSkillShowsBanner(t *testing.T) // HX-Request: true → body contains "−" and "steps", not a redirect
func TestPathPageShowsEstimateAndStates(t *testing.T)
func TestGapRejectsBadSkillID(t *testing.T)      // "/gap/remove/abc" → 400; unknown numeric id → 400 for add
```

- [ ] **Step 2: Run** `go test ./internal/web/`. Expected: FAIL.
- [ ] **Step 3: Implement** the handlers and templates.
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** with trailer `Decision: D2`.

---

### Task 12: Web: daily card, check flow, recap and demo clock

**Files:**
- Create: `internal/web/today.go`, `internal/web/templates/{today,content,check,result,recap,goal}.html`
- Modify: `internal/web/web_test.go`, `.worklog/README.md` (D9, D10)

**Routes:**

| Route | Behaviour |
|---|---|
| `GET /` | `Today`: progress line ("Go backend path · 5 of 14 · ~3 wks left"), recap card if any, step title, and a content placeholder with `hx-get="/steps/{id}/content" hx-trigger="load"`; `GoalReached` → `goal.html` |
| `GET /steps/{id}/content` | `Content` → body, task, docs link; "you probably know this" hint if `LikelyKnown`; buttons **Done**, **Too easy, skip**, **Not today** |
| `POST /steps/{id}/done` | content has a question → `check.html` (question, answer box, **Check**, **Skip check**); no question → `AcceptDone` → `result.html` |
| `POST /steps/{id}/check` | `SubmitAnswer` → `result.html`: right ("Nice. Next up: …" + "Skip the rest of X?" if offered); close (hint + retry box + **Mark done anyway**); off ("Worth 5 more minutes?" + note that a review step was added + **Mark done anyway**); unchecked ("Couldn't check right now, marked as done."). `ErrEmptyAnswer` → re-render check with an inline message |
| `POST /steps/{id}/accept` | `AcceptDone` → result with next step |
| `POST /steps/{id}/skip` | `SkipStep` → banner + "Skip the rest of X too?" button + next step |
| `POST /skills/{id}/skip-rest` | `SkipRestOfSkill` → banner + next step |
| `GET /later` | "See you tomorrow." No state change |
| `POST /demo/advance` | only registered when `DEMO=1` → `AdvanceDay` → redirect `/` |

**Decisions:**
- Content loads lazily with htmx, so the card shows at once and a slow or failed LLM only affects the content area (D9).
- Every page whose data came from `coach.SourceFallback` shows a small "offline mode, using simpler content" pill.
- The demo clock is an offset in days stored in `settings`. It changes only through `/demo/advance`, which is only registered when `DEMO=1` (D10).
- Any `store.ErrNotFound` maps to 404, and a bad `{id}` to 400.

- [ ] **Step 1: Write the failing tests:**

```go
func TestTodayCardLoadsContentLazily(t *testing.T) // GET / contains hx-get="/steps/<id>/content"
func TestCheckFlowRight(t *testing.T)              // scripted fake: done → check form; check "answer" → "Next up"
func TestCheckFlowLLMDown(t *testing.T)            // coach on Off: content has no question → done goes straight to result
func TestEmptyAnswerShowsInlineError(t *testing.T)
func TestSkipShowsOffer(t *testing.T)              // body contains "Skip the rest of"
func TestForeignStepIs404(t *testing.T)            // user B POST /steps/<A's id>/accept → 404
func TestDemoRouteOnlyWithDemoFlag(t *testing.T)   // demo=false → 404/405; demo=true → 303 and Today shows recap after 3 advances
```

- [ ] **Step 2: Run** `go test ./internal/web/`. Expected: FAIL.
- [ ] **Step 3: Implement** the handlers and templates.
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Manual pass, twice.** Run `DEMO=1 go run .` (real LLM) and `DEMO=1 LLM_MODE=off go run .`. Each time, walk the full spec §9 demo script.
  Expected: no 500s, the pill appears only in off mode, and the banner appears on every path change.
- [ ] **Step 6: Add D9 and D10 to the work log.** Commit with trailers `Decision: D9` and `Decision: D10`.

---

### Task 13: README, polish, logs and demo readiness

**Files:**
- Modify: `README.md`, `.worklog/README.md`, `internal/web/static/app.css`, templates as needed
- Create: `agent-logs/` (scrubbed session logs)

- [ ] **Step 1: Finish `README.md`.** It covers:
  - what it is (one paragraph)
  - Stack: Go
  - prerequisites (Go ≥ 1.22)
  - credentials: `ant auth login   # or set ANTHROPIC_API_KEY`
  - `go run .`, then open http://localhost:8080
  - env table (Global Constraints)
  - `LLM_MODE=off` and `DEMO=1` for trying the failure path and the "coming back" flow
  - `go test ./...`
  - a map of the five core capabilities to screens
- [ ] **Step 2: Polish the daily card** against spec §2 anti-goals: no counters in red, no streaks, one primary action. Check it at 375 px width too.
- [ ] **Step 3: Verify.** `gofmt -l .` prints nothing, `go vet ./...` is clean, and `go test ./...` passes. Run `git grep -nI -E 'sk-ant|ANTHROPIC_API_KEY=' -- ':!README.md'`, which should give no hits.
- [ ] **Step 4: Export and scrub the Claude Code session logs** for this project into `agent-logs/`.
  - Replace the home path with `~`, and remove emails and account IDs.
  - Verify with `grep -rnE '/Users/|@[a-z0-9-]+\.[a-z]+|acct_|org_' agent-logs/`, which should give no hits.
  - Show the user the list of files before committing.
- [ ] **Step 5: Finish the work log.** Fill in each decision's **Commits** with `git log --grep="Decision: Dn" --oneline`, plus **Looking back**, and keep it under 200 lines.
  Check that `git log --oneline -- .worklog/README.md` shows the file growing over several commits.
- [ ] **Step 6: Commit.** `git commit -m "Docs, polish and scrubbed agent logs"`, with no trailer unless the commit carries out a decision.
- [ ] **Step 7: Hand off for the video.** Give the user the spec §9 demo script plus the exact commands for each segment.
  Recording it is the user's job.

---

## Extensions (only after Task 13, and each one is shown in the video)

Each extension is its own task with the same test-first steps. They are listed in spec §10 priority order:
1. "Argue with me about the order": `POST /path/argue`, a short exchange. The LLM returns a proposed order as skill IDs, which is validated and applied through `Recompute`, with the banner.
2. `.ics` export of a daily 20-minute slot (`GET /calendar.ics`).
3. Markdown export of the path (`GET /path.md`).
4. Re-check `check_pending` steps when the LLM is available again.
