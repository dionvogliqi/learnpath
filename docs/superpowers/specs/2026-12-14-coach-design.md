# Coach with tools: design

Extension to `2026-12-13-learning-path-design.md`. Owner's call: build option A below, with the agent's picks for
everything else.

## Why

The agent feature is scored on how well it works, including when an LLM call fails. Today Claude writes and grades
steps but never acts on the path. The winning entry's coach could change the app through tools, with a turn limit,
a Stop button and a visible notice while it retried. This closes that gap without breaking the daily one-card design.

## Approaches

- **A. One line under Today's card (picked).** You tell the coach what you want; it changes the path through tools and
  shows what it did. It fits the anti-goal "a cluttered daily screen", and it's short to show in the video.
- **B. A chat panel on every page,** like the winning entry. More flexible, but more screen and more code, and it
  works against the one-card design.
- Not considered further: a keyword command parser (brittle, and not an agent), and running the loop inside the
  request (no Stop button, no progress while it works).

## What you see

```
Tell your coach  [ I already know Docker basics, and do Go first ] [Send]

Coach is working…                                        [Stop]
- Removed Docker from your path (4 steps)
- Claude was busy (429). Trying once more…
- Moved Go to the front of your path

Coach: Docker is off your path and Go is next. Your path is about 3 weeks shorter.
```

The box sits under the card on Today, outside the part of the page that shows the path. While a run works, the box
asks for its state every second and shows each action and notice as it happens. When the run changed the path, the
progress line and the card reload. The page never waits on Claude.

## Tools

All tools act for the signed-in learner only. The app checks every input; the model's word is never trusted.

| Tool | Input | Does |
|---|---|---|
| `skip_step` | `step_id` | Skips one upcoming step |
| `mark_done` | `step_id` | Marks an upcoming step done |
| `remove_skill` | `skill` (name) | Removes a skill from the gap, with the prerequisites only it needed |
| `add_skill` | `skill` (name from the skill graph) | Adds a skill to the gap |
| `prioritize_skill` | `skill` (name) | Moves a skill to the front. Its prerequisites stay ahead of it, and the result says so |
| `set_pace` | `steps_per_week` (1–14) | Changes the pace, and so the time estimate |

There is no read tool: the first message carries a snapshot (goal, pace, today's step, the next 15 steps with their
IDs, the skills on the path). Each tool returns a one-line result, or an error that changes nothing.

## The loop

- Claude Opus 5.5 at low effort, with server-side refusal fallbacks, through the SDK's beta Messages API with
  `strict` tools and `tool_choice: auto`. The conversation is replayed with `BetaMessage.ToParam()`, so thinking
  blocks go back unchanged.
- At most 6 model turns and 90 seconds per run. Each call keeps the 20 s timeout and the SDK's one retry.
- One run per learner at a time. Runs live in memory and are forgotten 10 minutes after they end.

## When it fails

| Failure | Behaviour |
|---|---|
| Claude unreachable on the first turn (no key, `LLM_MODE=off`, any API error) | "The coach can't reach Claude right now, so nothing changed." Plus the same actions by hand: Skip this step, Change your pace, Add or remove skills |
| Busy or server error (429, 5xx) | The SDK retries once; a middleware sees the second attempt and the box shows "Claude was busy (429). Trying once more…" No retry loop of our own |
| Fails after a tool ran | Stops. Lists what was done; each tool's change is complete on its own |
| Refusal or cut-off reply | No tool from that turn runs. "Claude declined that request." or "The reply was cut off." Plus what was done |
| Invalid tool input (unknown skill, someone else's step, pace out of range) | Sent back to Claude as an error. Nothing changes |
| Turn limit or deadline | Stops and lists what was done |
| Stop pressed | Cancels the run's context. Lists what was done before Stop |
| A tool panics | Recovered. "The coach stopped unexpectedly. Your path is safe." Plus what was done |
| Empty message | Inline "Tell the coach what you'd like to change." No run starts |

## Code

- `internal/llm`: a chat with tools beside the JSON call: `Chatter.NewChat(system, tools) Chat`, `Chat.Send` and
  `Chat.SendResults` returning a `Reply` (text, tool calls, stop reason). `Off`, `Fake` and `Flaky` implement it too.
  The retry notice comes from an SDK middleware and a reporter carried in the context.
- `internal/coach/agent.go`: the loop, the caps and the outcome. It takes tools as values (spec plus a function), so
  it knows nothing of the app.
- `internal/app`: the six tools bound to a learner, plus `PrioritizeSkill` and `SetPace`.
- `internal/web`: `POST /coach` starts a run, `GET /coach/runs/{id}` returns its state, `POST /coach/runs/{id}/stop`
  stops it.

## Non-goals

Minutes per day (a step stays 20 minutes), a conversation that continues across runs, the coach on other pages, and
streaming replies.
