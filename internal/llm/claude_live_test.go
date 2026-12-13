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
