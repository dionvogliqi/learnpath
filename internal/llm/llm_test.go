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
