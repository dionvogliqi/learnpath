# learnpath: agent instructions

A Go web service that turns a developer's skills and goal into a learning path of ~20-minute steps, with a daily one-card loop.
It is built for Proxify's "Go beyond your stack" challenge. The rules are in `docs/CHALLENGE.md`.

- Spec: `docs/superpowers/specs/2026-12-13-learning-path-design.md`
- Plan: `docs/superpowers/plans/2026-12-13-learning-path.md`

## Idiomatic Go

- Use the standard library first: `net/http` routing, `html/template`, `embed`, `log/slog`, `database/sql`.
- Return errors as values, wrapped with `fmt.Errorf("...: %w", err)`. Never panic in handlers or library code.
- Keep interfaces small and define them where they are consumed.
- Write table-driven tests. Use `httptest` for handlers. Never call the real LLM in tests; use `llm.Fake` or `llm.Off`.
- `gofmt -l .` must print nothing, and `go vet ./...` and `go test ./...` must pass before every commit.

## Project rules

- The only external Go deps are `github.com/anthropics/anthropic-sdk-go/v2` and `modernc.org/sqlite`.
- Every LLM call goes through `internal/coach` and has a validated fallback. The app must never show an error because an LLM call failed.
- The check never blocks: always offer "Skip check" and "Mark done anyway".
- Skill IDs are `int`: positive for `skills.json` skills, negative for custom skills.
- Levels: `0 none, 1 basics, 2 working, 3 strong`. The default target level is 2, and a prerequisite's target level is 1.
- A step is 20 minutes. Show the recap when the last activity was 3 or more calendar days ago.
- LLM timeouts are 20 s (smart tier) and 10 s (fast tier). The SDK's retry is set to 1. Don't write hand-made retry loops.
- **No secrets** in code, tests, logs, the DB or commits. Credentials come from `ANTHROPIC_API_KEY` or `ant auth login`.

## Commits and the decision log

- Log each decision in `.worklog/README.md` as D1, D2, and so on, in the same commit as its first code or an earlier one.
- Every commit that carries out a decision ends with one trailer line per decision: `Decision: Dn`.
- Never squash, rebase, amend or force-push.
