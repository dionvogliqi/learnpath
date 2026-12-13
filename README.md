# learnpath

Learning paths you come back to every day. Tell it what you know and where you want to go: a role, a project or a
new stack. It finds the skills you're missing and builds a path of ~20-minute steps. Each day it shows you one step,
written in terms of what you already know, followed by a quick check question.

**Stack:** Go (standard library `net/http` + `html/template`, htmx, SQLite through `modernc.org/sqlite`, Claude through
`anthropic-sdk-go`). It was built for Proxify's "Go beyond your stack" challenge; the rules are in [docs/CHALLENGE.md](docs/CHALLENGE.md).

## Run it locally

You need Go 1.22 or newer (developed on 1.27).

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

## How it's built

- `internal/learn`: the domain, with no I/O: gap, ordering, recompute, diffs, replanning rules.
- `internal/graph`: the skill graph from `data/skills.json`, plus `data/overrides.json`. The overrides say which parent links are real prerequisites, which are only categories, and which are reversed.
- `internal/coach`: the seven LLM jobs. Each one validates the model's output and falls back to seed data in `data/`.
- `internal/llm`: the Claude client (structured outputs, timeouts), plus offline, fake and flaky clients.
- `internal/app`: the use cases. `internal/store`: SQLite. `internal/web`: handlers and templates.

Decisions and why they were made: [.worklog/README.md](.worklog/README.md).
