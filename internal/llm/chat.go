package llm

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
)

// Tool is a function the model may call. Every property is required and no others are allowed,
// so the model's input always has the shape the tool expects.
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any // JSON Schema of each input property
	Required    []string
}

// ToolCall is the model asking to run a tool.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// ToolResult answers one ToolCall. IsError tells the model the call changed nothing.
type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

// Stop says why the model ended its turn.
type Stop string

const (
	StopDone    Stop = "done"    // it answered
	StopTools   Stop = "tools"   // it wants the tools in Calls run
	StopRefused Stop = "refused" // it declined
	StopCutOff  Stop = "cut_off" // it ran out of tokens
)

// Reply is one model turn. Calls is set only when Stop is StopTools.
type Reply struct {
	Text  string
	Calls []ToolCall
	Stop  Stop
}

// Chat is one conversation with tools. Each call adds to it.
type Chat interface {
	Send(ctx context.Context, text string) (Reply, error)
	SendResults(ctx context.Context, results []ToolResult) (Reply, error)
}

// Chatter starts chats. Every failure to get a turn wraps ErrUnavailable.
type Chatter interface {
	NewChat(system string, tools []Tool) Chat
}

// NewChat returns a chat that is never available.
func (Off) NewChat(string, []Tool) Chat { return offChat{} }

type offChat struct{}

func (offChat) Send(context.Context, string) (Reply, error) { return Reply{}, ErrUnavailable }
func (offChat) SendResults(context.Context, []ToolResult) (Reply, error) {
	return Reply{}, ErrUnavailable
}

// ChatInput is what one Send or SendResults carried, as Fake records it.
type ChatInput struct {
	System  string
	Tools   []Tool
	Text    string
	Results []ToolResult
}

// NewChat returns a chat that records every input in f.Inputs and answers with f.Turn,
// counting turns from 0 within the chat. Without Turn every call is ErrUnavailable.
func (f *Fake) NewChat(system string, tools []Tool) Chat {
	return &fakeChat{f: f, system: system, tools: tools}
}

type fakeChat struct {
	f      *Fake
	system string
	tools  []Tool
	n      int
}

func (c *fakeChat) Send(ctx context.Context, text string) (Reply, error) {
	return c.turn(ctx, ChatInput{System: c.system, Tools: c.tools, Text: text})
}

func (c *fakeChat) SendResults(ctx context.Context, results []ToolResult) (Reply, error) {
	return c.turn(ctx, ChatInput{System: c.system, Tools: c.tools, Results: results})
}

func (c *fakeChat) turn(ctx context.Context, in ChatInput) (Reply, error) {
	c.f.mu.Lock()
	c.f.Inputs = append(c.f.Inputs, in)
	turn := c.f.Turn
	n := c.n
	c.n++
	c.f.mu.Unlock()
	if turn == nil {
		return Reply{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Reply{}, errors.Join(ErrUnavailable, err)
	}
	return turn(n, in)
}

// NewChat returns Next's chat, failing each turn at FailRate.
func (f *Flaky) NewChat(system string, tools []Tool) Chat {
	next, ok := f.Next.(Chatter)
	if !ok {
		return offChat{}
	}
	return &flakyChat{f: f, next: next.NewChat(system, tools)}
}

type flakyChat struct {
	f    *Flaky
	next Chat
}

func (c *flakyChat) Send(ctx context.Context, text string) (Reply, error) {
	if c.f.fails() {
		return Reply{}, ErrUnavailable
	}
	return c.next.Send(ctx, text)
}

func (c *flakyChat) SendResults(ctx context.Context, results []ToolResult) (Reply, error) {
	if c.f.fails() {
		return Reply{}, ErrUnavailable
	}
	return c.next.SendResults(ctx, results)
}

// fails draws once and reports whether this call should fail.
func (f *Flaky) fails() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	var r float64
	if f.Rand != nil {
		r = f.Rand.Float64()
	} else {
		r = rand.Float64()
	}
	return r < f.FailRate
}
