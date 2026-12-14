package llm

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
)

func TestOffAlwaysUnavailable(t *testing.T) {
	_, err := Off{}.JSON(context.Background(), Request{Prompt: "hi"})
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}

func TestFakeRecordsCalls(t *testing.T) {
	f := &Fake{Respond: func(r Request) ([]byte, error) { return []byte(`{"ok":true}`), nil }}
	out, err := f.JSON(context.Background(), Request{Tier: TierFast, Prompt: "p"})
	if err != nil || string(out) != `{"ok":true}` {
		t.Fatalf("JSON = %s, %v", out, err)
	}
	if len(f.Calls) != 1 || f.Calls[0].Prompt != "p" || f.Calls[0].Tier != TierFast {
		t.Errorf("Calls = %+v", f.Calls)
	}
	if _, err := (&Fake{}).JSON(context.Background(), Request{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Fake without Respond should be unavailable, got %v", err)
	}
}

func TestFlaky(t *testing.T) {
	next := &Fake{Respond: func(Request) ([]byte, error) { return []byte(`{}`), nil }}
	always := Flaky{Next: next, FailRate: 1, Rand: rand.New(rand.NewPCG(1, 2))}
	for range 5 {
		if _, err := always.JSON(context.Background(), Request{}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("FailRate 1 err = %v", err)
		}
	}
	if len(next.Calls) != 0 {
		t.Errorf("Next called %d times", len(next.Calls))
	}
	never := Flaky{Next: next, FailRate: 0, Rand: rand.New(rand.NewPCG(1, 2))}
	if _, err := never.JSON(context.Background(), Request{}); err != nil || len(next.Calls) != 1 {
		t.Errorf("FailRate 0: err %v calls %d", err, len(next.Calls))
	}
}

var skipTool = Tool{
	Name: "skip_step", Description: "Skip one step.",
	Properties: map[string]any{"step_id": map[string]any{"type": "integer"}}, Required: []string{"step_id"},
}

func TestOffChatAlwaysUnavailable(t *testing.T) {
	chat := Off{}.NewChat("sys", []Tool{skipTool})
	if _, err := chat.Send(context.Background(), "hi"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Send err = %v", err)
	}
	if _, err := chat.SendResults(context.Background(), []ToolResult{{CallID: "1", Content: "ok"}}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("SendResults err = %v", err)
	}
}

func TestFakeChatRecordsInputs(t *testing.T) {
	f := &Fake{Turn: func(n int, in ChatInput) (Reply, error) {
		if n == 0 {
			return Reply{Stop: StopTools, Calls: []ToolCall{{ID: "c1", Name: "skip_step", Input: []byte(`{"step_id":3}`)}}}, nil
		}
		return Reply{Stop: StopDone, Text: "Done."}, nil
	}}
	chat := f.NewChat("sys", []Tool{skipTool})
	r, err := chat.Send(context.Background(), "skip it")
	if err != nil || r.Stop != StopTools || r.Calls[0].Name != "skip_step" {
		t.Fatalf("first = %+v, %v", r, err)
	}
	r, err = chat.SendResults(context.Background(), []ToolResult{{CallID: "c1", Content: "Skipped."}})
	if err != nil || r.Text != "Done." {
		t.Fatalf("second = %+v, %v", r, err)
	}
	if len(f.Inputs) != 2 || f.Inputs[0].Text != "skip it" || f.Inputs[0].System != "sys" || f.Inputs[0].Tools[0].Name != "skip_step" ||
		f.Inputs[1].Results[0].Content != "Skipped." {
		t.Errorf("inputs = %+v", f.Inputs)
	}
	if _, err := (&Fake{}).NewChat("", nil).Send(context.Background(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a Fake without Turn should be unavailable, err = %v", err)
	}
}

func TestFlakyChat(t *testing.T) {
	next := &Fake{Turn: func(int, ChatInput) (Reply, error) { return Reply{Stop: StopDone}, nil }}
	always := &Flaky{Next: next, FailRate: 1, Rand: rand.New(rand.NewPCG(1, 2))}
	if _, err := always.NewChat("", nil).Send(context.Background(), "x"); !errors.Is(err, ErrUnavailable) || len(next.Inputs) != 0 {
		t.Errorf("FailRate 1: err %v, inputs %d", err, len(next.Inputs))
	}
	never := &Flaky{Next: next, FailRate: 0, Rand: rand.New(rand.NewPCG(1, 2))}
	if _, err := never.NewChat("", nil).Send(context.Background(), "x"); err != nil || len(next.Inputs) != 1 {
		t.Errorf("FailRate 0: err %v, inputs %d", err, len(next.Inputs))
	}
}
