package coach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dionvogliqi/learnpath/internal/llm"
)

// skipTool records the steps it skipped. Step 99 is not on the path.
type skipTool struct {
	skipped []int
	onRun   func() // runs before each skip, to cancel a context or panic mid-run
}

func (s *skipTool) tool() AgentTool {
	return AgentTool{
		Tool: llm.Tool{
			Name: "skip_step", Description: "Skip one upcoming step.",
			Properties: map[string]any{"step_id": map[string]any{"type": "integer"}}, Required: []string{"step_id"},
		},
		Run: func(ctx context.Context, input json.RawMessage) (string, error) {
			var in struct {
				StepID int `json:"step_id"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return "", err
			}
			if in.StepID == 99 {
				return "", errors.New("step 99 is not on your path")
			}
			if s.onRun != nil {
				s.onRun()
			}
			s.skipped = append(s.skipped, in.StepID)
			return fmt.Sprintf("Skipped step %d.", in.StepID), nil
		},
	}
}

func skip(id int) llm.Reply {
	return llm.Reply{Stop: llm.StopTools, Calls: []llm.ToolCall{
		{ID: fmt.Sprintf("c%d", id), Name: "skip_step", Input: json.RawMessage(fmt.Sprintf(`{"step_id":%d}`, id))},
	}}
}

func done(text string) llm.Reply { return llm.Reply{Stop: llm.StopDone, Text: text} }

// turns answers turn n with replies[n], or ErrUnavailable past the end.
func turns(replies ...llm.Reply) func(int, llm.ChatInput) (llm.Reply, error) {
	return func(n int, _ llm.ChatInput) (llm.Reply, error) {
		if n < len(replies) {
			return replies[n], nil
		}
		return llm.Reply{}, llm.ErrUnavailable
	}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name        string
		turn        func(int, llm.ChatInput) (llm.Reply, error)
		wantOutcome Outcome
		wantSkipped []int
		wantReply   string
	}{
		{"acts, then answers", turns(skip(3), done("Skipped it.")), OutcomeDone, []int{3}, "Skipped it."},
		{"answers without acting", turns(done("Nothing to change.")), OutcomeDone, nil, "Nothing to change."},
		{"no words after acting: a summary stands in", turns(skip(3), done("  ")), OutcomeDone, []int{3}, "Done."},
		{"bad input goes back as an error", turns(skip(99), done("That step isn't on your path.")), OutcomeDone, nil, "That step isn't on your path."},
		{"Claude unreachable from the start", nil, OutcomeUnavailable, nil, ""},
		{"Claude fails after a tool ran", turns(skip(3)), OutcomeFailed, []int{3}, ""},
		{"refused at once", turns(llm.Reply{Stop: llm.StopRefused}), OutcomeRefused, nil, ""},
		{"refused after a tool ran", turns(skip(3), llm.Reply{Stop: llm.StopRefused}), OutcomeRefused, []int{3}, ""},
		{"cut off", turns(llm.Reply{Stop: llm.StopCutOff}), OutcomeCutOff, nil, ""},
		{"turn limit", func(n int, _ llm.ChatInput) (llm.Reply, error) { return skip(n + 1), nil },
			OutcomeTurnLimit, []int{1, 2, 3, 4, 5}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newCoach(t, &llm.Fake{Turn: tt.turn})
			st := &skipTool{}
			var events []Event
			res := c.Run(ctx, "snapshot", "skip step 3", []AgentTool{st.tool()}, func(e Event) { events = append(events, e) })
			if res.Outcome != tt.wantOutcome || !slices.Equal(st.skipped, tt.wantSkipped) || res.Reply != tt.wantReply {
				t.Errorf("got %+v, skipped %v", res, st.skipped)
			}
			if len(res.Actions) != len(tt.wantSkipped) || res.Changed != (len(tt.wantSkipped) > 0) {
				t.Errorf("actions = %v, changed = %v", res.Actions, res.Changed)
			}
			var shown int
			for _, e := range events {
				if e.Kind == EventAction {
					shown++
				}
			}
			if shown != len(tt.wantSkipped) {
				t.Errorf("%d action events for %d actions", shown, len(tt.wantSkipped))
			}
		})
	}
}

func TestRunSendsSnapshotAndToolErrors(t *testing.T) {
	fake := &llm.Fake{Turn: turns(llm.Reply{Stop: llm.StopTools, Calls: []llm.ToolCall{
		{ID: "a", Name: "skip_step", Input: json.RawMessage(`{"step_id":99}`)},
		{ID: "b", Name: "delete_everything", Input: json.RawMessage(`{}`)},
	}}, done("ok"))}
	c, _ := newCoach(t, fake)
	c.Run(ctx, "Goal: Go backend", "please help", []AgentTool{(&skipTool{}).tool()}, func(Event) {})

	first := fake.Inputs[0]
	if !strings.Contains(first.Text, "Goal: Go backend") || !strings.Contains(first.Text, "please help") || first.Tools[0].Name != "skip_step" {
		t.Errorf("first input = %+v", first)
	}
	results := fake.Inputs[1].Results
	if len(results) != 2 || !results[0].IsError || !results[1].IsError || results[0].CallID != "a" || results[1].CallID != "b" {
		t.Errorf("results = %+v; a bad input and an unknown tool both answer with an error", results)
	}
}

// ctxChatter hands each turn its context, so a test can retry, stop or time out mid-run.
type ctxChatter struct {
	turn func(ctx context.Context, n int) (llm.Reply, error)
}

func (c *ctxChatter) NewChat(string, []llm.Tool) llm.Chat { return &ctxChat{c: c} }

// JSON makes ctxChatter an llm.Client too, so it can be passed to New.
func (c *ctxChatter) JSON(context.Context, llm.Request) ([]byte, error) {
	return nil, llm.ErrUnavailable
}

type ctxChat struct {
	c *ctxChatter
	n int
}

func (ch *ctxChat) Send(ctx context.Context, _ string) (llm.Reply, error) { return ch.next(ctx) }
func (ch *ctxChat) SendResults(ctx context.Context, _ []llm.ToolResult) (llm.Reply, error) {
	return ch.next(ctx)
}
func (ch *ctxChat) next(ctx context.Context) (llm.Reply, error) {
	if err := ctx.Err(); err != nil {
		return llm.Reply{}, errors.Join(llm.ErrUnavailable, err)
	}
	n := ch.n
	ch.n++
	return ch.c.turn(ctx, n)
}

func TestRunShowsRetryNotices(t *testing.T) {
	ch := &ctxChatter{turn: func(ctx context.Context, n int) (llm.Reply, error) {
		llm.NoticeRetry(ctx, "Claude is busy (429)")
		return done("ok"), nil
	}}
	c, _ := newCoach(t, ch)
	var events []Event
	c.Run(ctx, "s", "m", nil, func(e Event) { events = append(events, e) })
	if len(events) != 1 || events[0].Kind != EventNotice || events[0].Text != "Claude is busy (429). Trying once more…" {
		t.Errorf("events = %+v", events)
	}
}

func TestRunStopped(t *testing.T) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := &ctxChatter{turn: func(_ context.Context, n int) (llm.Reply, error) { return skip(n + 1), nil }}
	c, _ := newCoach(t, ch)
	st := &skipTool{}
	st.onRun = func() {
		if len(st.skipped) == 1 {
			cancel() // Stop pressed while the second skip runs
		}
	}
	res := c.Run(runCtx, "s", "m", []AgentTool{st.tool()}, func(Event) {})
	if res.Outcome != OutcomeStopped || len(res.Actions) != 2 {
		t.Errorf("got %+v; the tool that was running finishes, nothing after it starts", res)
	}
}

func TestRunTimesOut(t *testing.T) {
	runCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	ch := &ctxChatter{turn: func(ctx context.Context, n int) (llm.Reply, error) {
		if n == 0 {
			return skip(1), nil
		}
		<-ctx.Done()
		return llm.Reply{}, errors.Join(llm.ErrUnavailable, ctx.Err())
	}}
	c, _ := newCoach(t, ch)
	res := c.Run(runCtx, "s", "m", []AgentTool{(&skipTool{}).tool()}, func(Event) {})
	if res.Outcome != OutcomeTimedOut || len(res.Actions) != 1 {
		t.Errorf("got %+v", res)
	}
}

func TestRunSurvivesAPanickingTool(t *testing.T) {
	c, _ := newCoach(t, &llm.Fake{Turn: turns(skip(1), skip(2), done("x"))})
	st := &skipTool{}
	st.onRun = func() {
		if len(st.skipped) == 1 {
			panic("tool bug")
		}
	}
	res := c.Run(ctx, "s", "m", []AgentTool{st.tool()}, func(Event) {})
	if res.Outcome != OutcomeCrashed || len(res.Actions) != 1 {
		t.Errorf("got %+v", res)
	}
}

func TestRunWithLLMOff(t *testing.T) {
	c, _ := newCoach(t, llm.Off{})
	if res := c.Run(ctx, "s", "m", nil, func(Event) {}); res.Outcome != OutcomeUnavailable || res.Changed {
		t.Errorf("got %+v", res)
	}
}
