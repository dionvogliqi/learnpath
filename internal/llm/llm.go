// Package llm is the narrow interface the service uses to ask a language model for JSON.
package llm

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
)

// ErrUnavailable wraps every failure to get a usable answer: timeouts, HTTP errors,
// refusals, truncated output. Callers fall back when errors.Is(err, ErrUnavailable).
var ErrUnavailable = errors.New("llm unavailable")

// Tier picks the model: TierSmart for writing, TierFast for quick judgments.
type Tier int

const (
	TierSmart Tier = iota
	TierFast
)

// Request asks for one JSON object matching Schema.
type Request struct {
	Tier      Tier
	System    string
	Prompt    string
	Schema    map[string]any // JSON Schema of the expected object
	MaxTokens int64          // 0 means 4096
}

// Client returns a JSON object that matches req.Schema, or an error wrapping ErrUnavailable.
type Client interface {
	JSON(ctx context.Context, req Request) ([]byte, error)
}

// Off is a Client that is never available. It is used with LLM_MODE=off.
type Off struct{}

// JSON always fails with ErrUnavailable.
func (Off) JSON(context.Context, Request) ([]byte, error) { return nil, ErrUnavailable }

// Fake is a scripted Client and Chatter for tests. It records every request and chat input.
type Fake struct {
	mu      sync.Mutex
	Respond func(Request) ([]byte, error)
	Calls   []Request

	Turn   func(n int, in ChatInput) (Reply, error) // answers chat turn n (from 0) of each chat
	Inputs []ChatInput
}

// JSON records req and returns Respond's answer, or ErrUnavailable if Respond is nil.
func (f *Fake) JSON(ctx context.Context, req Request) ([]byte, error) {
	f.mu.Lock()
	f.Calls = append(f.Calls, req)
	respond := f.Respond
	f.mu.Unlock()
	if respond == nil {
		return nil, ErrUnavailable
	}
	return respond(req)
}

// Flaky wraps a Client and fails with ErrUnavailable at FailRate (0–1), to show the fallbacks on purpose.
// If Next is also a Chatter, its chat turns fail at the same rate.
type Flaky struct {
	Next     Client
	FailRate float64
	Rand     *rand.Rand // nil uses the global source

	mu sync.Mutex
}

// JSON fails at FailRate, otherwise asks Next.
func (f *Flaky) JSON(ctx context.Context, req Request) ([]byte, error) {
	if f.fails() {
		return nil, ErrUnavailable
	}
	return f.Next.JSON(ctx, req)
}
