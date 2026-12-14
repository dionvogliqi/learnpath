package llm

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

// Runs only with LLM_LIVE=1; it calls the real Claude API.
func TestClaudeLive(t *testing.T) {
	if os.Getenv("LLM_LIVE") != "1" {
		t.Skip("set LLM_LIVE=1 to call the real API")
	}
	c := NewClaude(ClaudeConfig{})
	schema := map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"capital": map[string]any{"type": "string"}},
		"required":             []string{"capital"},
		"additionalProperties": false,
	}
	for _, tier := range []Tier{TierSmart, TierFast} {
		out, err := c.JSON(context.Background(), Request{Tier: tier, Prompt: "What is the capital of France?", Schema: schema})
		if err != nil {
			t.Fatalf("tier %d: %v", tier, err)
		}
		var v struct{ Capital string }
		if err := json.Unmarshal(out, &v); err != nil || v.Capital == "" {
			t.Errorf("tier %d: output %s (%v)", tier, out, err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := c.JSON(ctx, Request{Prompt: "hi", Schema: schema}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("timeout err = %v", err)
	}
}

// Runs only with LLM_LIVE=1: one real tool round trip, with the conversation replayed.
func TestClaudeLiveChat(t *testing.T) {
	if os.Getenv("LLM_LIVE") != "1" {
		t.Skip("set LLM_LIVE=1 to call the real API")
	}
	tool := Tool{
		Name: "skip_step", Description: "Skip one upcoming step.",
		Properties: map[string]any{"step_id": map[string]any{"type": "integer"}}, Required: []string{"step_id"},
	}
	chat := NewClaude(ClaudeConfig{}).NewChat("You manage a learning path. Use the tools, then reply in one sentence.", []Tool{tool})
	r, err := chat.Send(context.Background(), "Steps: [id 7] Docker basics, [id 8] Go errors. Please skip the Docker one.")
	if err != nil || r.Stop != StopTools || len(r.Calls) != 1 || r.Calls[0].Name != "skip_step" {
		t.Fatalf("first turn = %+v, %v", r, err)
	}
	var in struct {
		StepID int `json:"step_id"`
	}
	if err := json.Unmarshal(r.Calls[0].Input, &in); err != nil || in.StepID != 7 {
		t.Fatalf("input = %s (%v)", r.Calls[0].Input, err)
	}
	r, err = chat.SendResults(context.Background(), []ToolResult{{CallID: r.Calls[0].ID, Content: "Skipped Docker basics."}})
	if err != nil || r.Stop != StopDone || r.Text == "" {
		t.Fatalf("second turn = %+v, %v", r, err)
	}
}
