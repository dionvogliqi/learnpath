package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeAPI is a stand-in for the Messages endpoint. It records the last request and answers with
// the given stop reason and text, or hangs until the client gives up.
type fakeAPI struct {
	stop, text string
	hang       bool
	release    chan struct{} // closed at cleanup so a hanging handler lets the server close
	body       map[string]any
	beta       string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	api.release = make(chan struct{})
	t.Cleanup(func() { close(api.release) }) // cleanups run last-first: release, then close
	return NewClaude(ClaudeConfig{
		SmartTimeout: 100 * time.Millisecond,
		FastTimeout:  100 * time.Millisecond,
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
