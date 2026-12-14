package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeAPI is a stand-in for the Messages endpoint. It records the last request and answers with
// the given stop reason and text, an HTTP error status, a raw body, or hangs until the client gives up.
type fakeAPI struct {
	stop, text string
	status     int    // non-zero: answer with this HTTP status and an API error body
	raw        string // non-empty: answer 200 with this body as is
	hang       bool
	calls      atomic.Int32
	script     []fakeTurn       // non-empty: answer each request with the next turn
	bodies     []map[string]any // every request body, in order
	release    chan struct{}    // closed at cleanup so a hanging handler lets the server close
	body       map[string]any
	beta       string
}

// fakeTurn is one scripted answer: an HTTP error status, or a message with these content blocks.
type fakeTurn struct {
	status  int
	stop    string
	content []map[string]any
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := f.calls.Add(1)
	if len(f.script) > 0 {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		f.bodies = append(f.bodies, body)
		turn := f.script[min(int(n)-1, len(f.script)-1)]
		w.Header().Set("Content-Type", "application/json")
		if turn.status != 0 {
			w.Header().Set("retry-after-ms", "1")
			w.WriteHeader(turn.status)
			json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": "api_error", "message": "test"}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": body["model"],
			"content": turn.content, "stop_reason": turn.stop, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
		return
	}
	if f.status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("retry-after-ms", "1") // let the SDK's one retry happen at once
		w.WriteHeader(f.status)
		json.NewEncoder(w).Encode(map[string]any{
			"type": "error", "error": map[string]any{"type": "api_error", "message": "test"},
		})
		return
	}
	if f.raw != "" {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, f.raw)
		return
	}
	if f.hang {
		select {
		case <-r.Context().Done():
		case <-f.release:
		}
		return
	}
	b, _ := io.ReadAll(r.Body)
	f.body = nil
	json.Unmarshal(b, &f.body)
	f.beta = r.Header.Get("anthropic-beta")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_test", "type": "message", "role": "assistant", "model": f.body["model"],
		"content":     []map[string]any{{"type": "text", "text": f.text}},
		"stop_reason": f.stop, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
	})
}

func newTestClaude(t *testing.T, api *fakeAPI) *Claude {
	t.Helper()
	return newTestClaudeTimeout(t, api, 100*time.Millisecond)
}

func newTestClaudeTimeout(t *testing.T, api *fakeAPI, timeout time.Duration) *Claude {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	api.release = make(chan struct{})
	t.Cleanup(func() { close(api.release) }) // cleanups run last-first: release, then close
	return NewClaude(ClaudeConfig{
		SmartTimeout: timeout,
		FastTimeout:  timeout,
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		// A placeholder key for the local fake server; no real credentials in tests.
		ClientOptions: []option.RequestOption{option.WithBaseURL(srv.URL), option.WithAPIKey("test-placeholder")},
	})
}

var schema = map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}}}

func TestClaudeRequestShape(t *testing.T) {
	tests := []struct {
		tier         Tier
		model        string
		wantFallback bool
	}{
		{TierSmart, "claude-opus-5-5", true},
		{TierFast, "claude-haiku-5-5", false},
	}
	for _, tt := range tests {
		api := &fakeAPI{stop: "end_turn", text: `{"ok":true}`}
		c := newTestClaude(t, api)
		out, err := c.JSON(context.Background(), Request{Tier: tt.tier, System: "sys", Prompt: "hi", Schema: schema})
		if err != nil || string(out) != `{"ok":true}` {
			t.Fatalf("tier %v: %s, %v", tt.tier, out, err)
		}
		if api.body["model"] != tt.model {
			t.Errorf("tier %v: model = %v", tt.tier, api.body["model"])
		}
		cfg, _ := api.body["output_config"].(map[string]any)
		format, _ := cfg["format"].(map[string]any)
		if format["type"] != "json_schema" || format["schema"] == nil || cfg["effort"] != "low" {
			t.Errorf("tier %v: output_config = %v", tt.tier, cfg)
		}
		_, hasFallbacks := api.body["fallbacks"]
		hasBeta := strings.Contains(api.beta, "server-side-fallback-2026-07-01")
		if hasFallbacks != tt.wantFallback || hasBeta != tt.wantFallback {
			t.Errorf("tier %v: fallbacks = %v, beta header = %q", tt.tier, api.body["fallbacks"], api.beta)
		}
	}
}

func TestClaudeFailuresAreUnavailable(t *testing.T) {
	tests := []struct {
		name string
		api  *fakeAPI
	}{
		{"refusal", &fakeAPI{stop: "refusal", text: ""}},
		{"max tokens", &fakeAPI{stop: "max_tokens", text: `{"ok":`}},
		{"empty", &fakeAPI{stop: "end_turn", text: ""}},
		{"hangs past the timeout", &fakeAPI{hang: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClaude(t, tt.api)
			start := time.Now()
			_, err := c.JSON(context.Background(), Request{Prompt: "hi", Schema: schema})
			if !errors.Is(err, ErrUnavailable) {
				t.Errorf("err = %v", err)
			}
			if d := time.Since(start); d > time.Second {
				t.Errorf("took %v; the 100 ms timeout should end it", d)
			}
		})
	}
}

// Every API error ends in ErrUnavailable, so the caller falls back. The SDK retries busy and
// server errors once; a request the API rejects is not retried.
func TestClaudeHTTPErrorsAreUnavailable(t *testing.T) {
	tests := []struct {
		name      string
		api       *fakeAPI
		wantCalls int32
	}{
		{"bad request 400", &fakeAPI{status: 400}, 1},
		{"key rejected 401", &fakeAPI{status: 401}, 1},
		{"forbidden 403", &fakeAPI{status: 403}, 1},
		{"rate limited 429", &fakeAPI{status: 429}, 2},
		{"server error 500", &fakeAPI{status: 500}, 2},
		{"overloaded 529", &fakeAPI{status: 529}, 2},
		{"200 that is not JSON", &fakeAPI{raw: "<html>gateway</html>"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClaudeTimeout(t, tt.api, 5*time.Second)
			_, err := c.JSON(context.Background(), Request{Tier: TierFast, Prompt: "hi", Schema: schema})
			if !errors.Is(err, ErrUnavailable) {
				t.Errorf("err = %v", err)
			}
			if got := tt.api.calls.Load(); got != tt.wantCalls {
				t.Errorf("calls = %d, want %d", got, tt.wantCalls)
			}
		})
	}
}

// A refused connection is a failure like any other.
func TestClaudeConnectionRefusedIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there any more
	c := NewClaude(ClaudeConfig{
		SmartTimeout: 5 * time.Second,
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		ClientOptions: []option.RequestOption{
			option.WithBaseURL(url), option.WithAPIKey("test-placeholder"), option.WithMaxRetries(0),
		},
	})
	if _, err := c.JSON(context.Background(), Request{Prompt: "hi", Schema: schema}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}

var coachTools = []Tool{{
	Name: "skip_step", Description: "Skip one step.",
	Properties: map[string]any{"step_id": map[string]any{"type": "integer"}}, Required: []string{"step_id"},
}}

func text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

// A tool round trip: the tools go out strict, the call comes back, and the next request replays the
// assistant's turn unchanged (thinking signature included) followed by the tool result.
func TestClaudeChatToolRoundTrip(t *testing.T) {
	api := &fakeAPI{script: []fakeTurn{
		{stop: "tool_use", content: []map[string]any{
			{"type": "thinking", "thinking": "", "signature": "sig-1"},
			{"type": "tool_use", "id": "tu_1", "name": "skip_step", "input": map[string]any{"step_id": 3}},
		}},
		{stop: "end_turn", content: []map[string]any{text("Skipped it.")}},
	}}
	chat := newTestClaudeTimeout(t, api, 5*time.Second).NewChat("be brief", coachTools)

	r, err := chat.Send(context.Background(), "skip step 3")
	if err != nil || r.Stop != StopTools || len(r.Calls) != 1 || r.Calls[0].ID != "tu_1" || r.Calls[0].Name != "skip_step" ||
		string(r.Calls[0].Input) != `{"step_id":3}` {
		t.Fatalf("first reply = %+v, %v", r, err)
	}
	tools, _ := api.bodies[0]["tools"].([]any)
	tool, _ := tools[0].(map[string]any)
	schema, _ := tool["input_schema"].(map[string]any)
	if tool["name"] != "skip_step" || tool["strict"] != true || schema["additionalProperties"] != false {
		t.Errorf("tool = %v", tool)
	}
	if api.bodies[0]["model"] != "claude-opus-5-5" || api.bodies[0]["fallbacks"] == nil {
		t.Errorf("the coach should use the smart tier with fallbacks: %v", api.bodies[0])
	}

	r, err = chat.SendResults(context.Background(), []ToolResult{{CallID: "tu_1", Content: "Skipped step 3."}})
	if err != nil || r.Stop != StopDone || r.Text != "Skipped it." || len(r.Calls) != 0 {
		t.Fatalf("second reply = %+v, %v", r, err)
	}
	msgs, _ := api.bodies[1]["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("second request has %d messages, want 3: %v", len(msgs), msgs)
	}
	asst, _ := msgs[1].(map[string]any)
	blocks, _ := asst["content"].([]any)
	thinking, _ := blocks[0].(map[string]any)
	if asst["role"] != "assistant" || thinking["signature"] != "sig-1" {
		t.Errorf("assistant turn not replayed unchanged: %v", asst)
	}
	user, _ := msgs[2].(map[string]any)
	results, _ := user["content"].([]any)
	result, _ := results[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "tu_1" {
		t.Errorf("tool result = %v", result)
	}
}

func TestClaudeChatStops(t *testing.T) {
	tests := []struct {
		name    string
		turn    fakeTurn
		want    Stop
		wantErr bool
	}{
		{"refusal", fakeTurn{stop: "refusal", content: []map[string]any{text("")}}, StopRefused, false},
		{"cut off mid tool call", fakeTurn{stop: "max_tokens", content: []map[string]any{
			{"type": "tool_use", "id": "tu_1", "name": "skip_step", "input": map[string]any{}}}}, StopCutOff, false},
		{"server error", fakeTurn{status: 500}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &fakeAPI{script: []fakeTurn{tt.turn}}
			r, err := newTestClaudeTimeout(t, api, 5*time.Second).NewChat("", coachTools).Send(context.Background(), "hi")
			if tt.wantErr {
				if !errors.Is(err, ErrUnavailable) {
					t.Errorf("err = %v", err)
				}
				return
			}
			if err != nil || r.Stop != tt.want || len(r.Calls) != 0 {
				t.Errorf("reply = %+v, %v; a turn that did not end in tool_use must carry no calls", r, err)
			}
		})
	}
}

// The SDK retries a busy API once; the middleware tells the reporter in the context why.
func TestRetryNotice(t *testing.T) {
	ok := fakeTurn{stop: "end_turn", content: []map[string]any{text(`{"ok":true}`)}}
	tests := []struct {
		name    string
		script  []fakeTurn
		notices []string
	}{
		{"busy, then fine", []fakeTurn{{status: 429}, ok}, []string{"Claude is busy (429)"}},
		{"server error, then fine", []fakeTurn{{status: 500}, ok}, []string{"Claude had a server error (500)"}},
		{"fine at once", []fakeTurn{ok}, nil},
		{"key rejected: no retry, no notice", []fakeTurn{{status: 401}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &fakeAPI{script: tt.script}
			var notices []string
			ctx := WithRetryNotice(context.Background(), func(reason string) { notices = append(notices, reason) })
			newTestClaudeTimeout(t, api, 5*time.Second).JSON(ctx, Request{Prompt: "hi", Schema: schema})
			if !slices.Equal(notices, tt.notices) {
				t.Errorf("notices = %q, want %q", notices, tt.notices)
			}
		})
	}
}
