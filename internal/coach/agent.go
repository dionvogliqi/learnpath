package coach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dionvogliqi/learnpath/internal/llm"
)

const (
	// MaxTurns is the most model turns one run may take.
	MaxTurns = 6
	// RunDeadline is the most time one run may take.
	RunDeadline = 90 * time.Second

	maxReplyRunes = 600
)

// AgentTool is a tool the coach may call: what the model sees, and the function that runs it.
// Run returns a one-line result, or an error that means nothing changed.
type AgentTool struct {
	llm.Tool
	Run func(ctx context.Context, input json.RawMessage) (string, error)
}

// EventKind says what an Event is.
type EventKind string

const (
	EventAction EventKind = "action" // a tool changed the path
	EventNotice EventKind = "notice" // something to know while waiting, such as a retry
)

// Event is something to show while a run works.
type Event struct {
	Kind EventKind
	Text string
}

// Outcome is how a run ended.
type Outcome string

const (
	OutcomeDone        Outcome = "done"        // Claude answered
	OutcomeUnavailable Outcome = "unavailable" // Claude could not be reached; nothing changed
	OutcomeFailed      Outcome = "failed"      // Claude stopped answering partway
	OutcomeRefused     Outcome = "refused"     // Claude declined
	OutcomeCutOff      Outcome = "cut_off"     // Claude's reply was cut off
	OutcomeTurnLimit   Outcome = "turn_limit"  // MaxTurns used up
	OutcomeStopped     Outcome = "stopped"     // the learner pressed Stop
	OutcomeTimedOut    Outcome = "timed_out"   // RunDeadline passed
	OutcomeCrashed     Outcome = "crashed"     // a tool failed in a way it should not
)

// RunResult is what a run did. Actions lists every change, in order; each one is complete on its own.
type RunResult struct {
	Outcome Outcome
	Reply   string
	Actions []string
	Changed bool
}

const agentSystem = `You are the coach in a learning app. The learner's path is a list of ~20-minute steps, grouped by skill.
The learner tells you, in one message, what they want changed. Use the tools to do exactly that, then reply.
Rules:
- Only act on what the learner asked. If the request is unclear, change nothing and say what you would need.
- Use only step IDs and skill names from the snapshot or from tool results. Never invent them.
- A tool error means nothing changed. Read it, and either fix the call or explain the problem.
- Prerequisites always come first; a skill you move to the front still waits for them.
- The learner cannot answer you: do not ask questions back.
- Reply in one or two short sentences of plain text. No markdown.`

// Run asks Claude to carry out one message from the learner with tools, reporting each action and
// notice as it happens. It never returns an error: every failure is an Outcome, and the actions done
// before it stay done.
func (c *Coach) Run(ctx context.Context, snapshot, message string, tools []AgentTool, report func(Event)) (res RunResult) {
	ctx, cancel := context.WithTimeout(ctx, RunDeadline)
	defer cancel()
	ctx = llm.WithRetryNotice(ctx, func(reason string) {
		report(Event{Kind: EventNotice, Text: reason + ". Trying once more…"})
	})
	start := time.Now()
	turn := 0
	defer func() {
		if p := recover(); p != nil {
			c.log.Error("coach run: tool panicked", "panic", fmt.Sprint(p))
			res.Outcome, res.Reply = OutcomeCrashed, ""
		}
		c.log.Info("coach run", "outcome", res.Outcome, "turns", turn, "actions", len(res.Actions),
			"ms", time.Since(start).Milliseconds())
	}()

	specs := make([]llm.Tool, len(tools))
	byName := make(map[string]AgentTool, len(tools))
	for i, t := range tools {
		specs[i] = t.Tool
		byName[t.Name] = t
	}
	chat := c.chat.NewChat(agentSystem, specs)
	reply, err := chat.Send(ctx, "Path snapshot:\n"+snapshot+"\n\nThe learner says:\n"+message)
	for turn = 1; ; turn++ {
		if err != nil {
			res.Outcome = c.failure(ctx, err, turn)
			return res
		}
		switch reply.Stop {
		case llm.StopDone:
			res.Outcome, res.Reply = OutcomeDone, finalReply(reply.Text, res.Changed)
			return res
		case llm.StopRefused:
			res.Outcome = OutcomeRefused
			return res
		case llm.StopCutOff:
			res.Outcome = OutcomeCutOff
			return res
		}
		if turn >= MaxTurns {
			res.Outcome = OutcomeTurnLimit
			return res
		}
		results := make([]llm.ToolResult, 0, len(reply.Calls))
		for _, call := range reply.Calls {
			if ctx.Err() != nil {
				break // stopped or out of time: run nothing more
			}
			results = append(results, c.runTool(ctx, byName, call, &res, report))
		}
		reply, err = chat.SendResults(ctx, results)
	}
}

// runTool runs one call. An unknown tool or a failed call goes back to the model as an error.
func (c *Coach) runTool(ctx context.Context, tools map[string]AgentTool, call llm.ToolCall, res *RunResult, report func(Event)) llm.ToolResult {
	t, ok := tools[call.Name]
	if !ok {
		return llm.ToolResult{CallID: call.ID, Content: "There is no tool called " + call.Name + ". Nothing changed.", IsError: true}
	}
	out, err := t.Run(ctx, call.Input)
	if err != nil {
		c.log.Info("coach tool refused", "tool", call.Name, "err", err)
		return llm.ToolResult{CallID: call.ID, Content: err.Error() + ". Nothing changed.", IsError: true}
	}
	res.Actions = append(res.Actions, out)
	res.Changed = true
	report(Event{Kind: EventAction, Text: out})
	return llm.ToolResult{CallID: call.ID, Content: out}
}

// failure names why a turn failed: Stop, the deadline, or Claude itself.
func (c *Coach) failure(ctx context.Context, err error, turn int) Outcome {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return OutcomeStopped
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return OutcomeTimedOut
	case turn == 1:
		c.log.Info("coach: using fallback", "job", "agent", "err", err)
		return OutcomeUnavailable
	default:
		return OutcomeFailed
	}
}

func finalReply(text string, changed bool) string {
	text = strings.TrimSpace(text)
	if text == "" {
		if changed {
			return "Done."
		}
		return "I didn't change anything."
	}
	return truncate(text, maxReplyRunes)
}
