package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// ClaudeConfig configures the Claude client. Zero values get the defaults.
type ClaudeConfig struct {
	Model        string        // smart tier, default claude-opus-5-5
	FastModel    string        // fast tier, default claude-haiku-5-5
	SmartTimeout time.Duration // default 20s
	FastTimeout  time.Duration // default 10s
	Log          *slog.Logger

	ClientOptions []option.RequestOption // extra SDK options; tests point the client at a local server
}

// Claude asks Claude for JSON through structured outputs.
type Claude struct {
	client anthropic.Client
	cfg    ClaudeConfig
}

// NewClaude builds a client. Credentials come from ANTHROPIC_API_KEY or an `ant auth login` profile.
// The SDK retries a failed call once; there is no retry loop here.
func NewClaude(cfg ClaudeConfig) *Claude {
	if cfg.Model == "" {
		cfg.Model = "claude-opus-5-5"
	}
	if cfg.FastModel == "" {
		cfg.FastModel = "claude-haiku-5-5"
	}
	if cfg.SmartTimeout == 0 {
		cfg.SmartTimeout = 20 * time.Second
	}
	if cfg.FastTimeout == 0 {
		cfg.FastTimeout = 10 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	opts := append([]option.RequestOption{option.WithMaxRetries(1), option.WithMiddleware(noticeRetries)}, cfg.ClientOptions...)
	return &Claude{client: anthropic.NewClient(opts...), cfg: cfg}
}

// JSON sends req and returns the model's JSON object. Every failure wraps ErrUnavailable.
func (c *Claude) JSON(ctx context.Context, req Request) ([]byte, error) {
	model, timeout := c.cfg.Model, c.cfg.SmartTimeout
	if req.Tier == TierFast {
		model, timeout = c.cfg.FastModel, c.cfg.FastTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ctx = countAttempts(ctx)

	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}
	params := anthropic.BetaMessageNewParams{
		Model:     model,
		MaxTokens: maxTokens,
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(req.Prompt))},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortLow,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: req.Schema},
		},
	}
	if req.System != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: req.System}}
	}
	if req.Tier == TierSmart {
		withFallbacks(&params)
	}

	start := time.Now()
	msg, err := c.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return nil, c.failed(model, err)
	}
	c.cfg.Log.Debug("llm call", "model", model, "ms", time.Since(start).Milliseconds(), "stop", msg.StopReason)

	switch msg.StopReason {
	case anthropic.BetaStopReasonRefusal, anthropic.BetaStopReasonMaxTokens:
		return nil, fmt.Errorf("%w: stop reason %s", ErrUnavailable, msg.StopReason)
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	if text.Len() == 0 {
		return nil, fmt.Errorf("%w: empty response", ErrUnavailable)
	}
	return []byte(text.String()), nil
}

// withFallbacks lets the API answer with a fallback model when a safety classifier declines.
func withFallbacks(p *anthropic.BetaMessageNewParams) {
	p.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	p.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
}

// failed logs a failed call and wraps it in ErrUnavailable.
func (c *Claude) failed(model string, err error) error {
	var apierr *anthropic.Error
	if errors.As(err, &apierr) {
		c.cfg.Log.Warn("llm call failed", "model", model, "status", apierr.StatusCode, "type", apierr.Type())
	} else {
		c.cfg.Log.Warn("llm call failed", "model", model, "err", err)
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}

// NewChat starts a conversation with tools on the smart tier. Each turn keeps the smart timeout and
// the SDK's one retry. The assistant's turns are replayed exactly as they came back, thinking included.
func (c *Claude) NewChat(system string, tools []Tool) Chat {
	params := make([]anthropic.BetaToolUnionParam, len(tools))
	for i, t := range tools {
		params[i] = anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			Strict:      anthropic.Bool(true),
			InputSchema: anthropic.BetaToolInputSchemaParam{
				Properties:  t.Properties,
				Required:    t.Required,
				ExtraFields: map[string]any{"additionalProperties": false},
			},
		}}
	}
	return &claudeChat{c: c, system: system, tools: params}
}

type claudeChat struct {
	c        *Claude
	system   string
	tools    []anthropic.BetaToolUnionParam
	messages []anthropic.BetaMessageParam
}

func (ch *claudeChat) Send(ctx context.Context, text string) (Reply, error) {
	return ch.turn(ctx, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(text)))
}

func (ch *claudeChat) SendResults(ctx context.Context, results []ToolResult) (Reply, error) {
	blocks := make([]anthropic.BetaContentBlockParamUnion, len(results))
	for i, r := range results {
		blocks[i] = anthropic.NewBetaToolResultBlock(r.CallID, r.Content, r.IsError)
	}
	return ch.turn(ctx, anthropic.NewBetaUserMessage(blocks...))
}

func (ch *claudeChat) turn(ctx context.Context, user anthropic.BetaMessageParam) (Reply, error) {
	model := ch.c.cfg.Model
	ctx, cancel := context.WithTimeout(ctx, ch.c.cfg.SmartTimeout)
	defer cancel()
	ctx = countAttempts(ctx)

	ch.messages = append(ch.messages, user)
	params := anthropic.BetaMessageNewParams{
		Model:        model,
		MaxTokens:    2048,
		Messages:     ch.messages,
		Tools:        ch.tools,
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow},
	}
	if ch.system != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: ch.system}}
	}
	withFallbacks(&params)

	msg, err := ch.c.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return Reply{}, ch.c.failed(model, err)
	}
	ch.messages = append(ch.messages, msg.ToParam())

	var r Reply
	var text strings.Builder
	for _, block := range msg.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			use := block.AsToolUse()
			input, err := json.Marshal(use.Input)
			if err != nil {
				return Reply{}, fmt.Errorf("%w: tool input: %v", ErrUnavailable, err)
			}
			r.Calls = append(r.Calls, ToolCall{ID: use.ID, Name: use.Name, Input: input})
		}
	}
	r.Text = text.String()
	switch msg.StopReason {
	case anthropic.BetaStopReasonToolUse:
		r.Stop = StopTools
	case anthropic.BetaStopReasonRefusal:
		r.Stop, r.Calls = StopRefused, nil
	case anthropic.BetaStopReasonMaxTokens:
		r.Stop, r.Calls = StopCutOff, nil // a cut-off turn's tool input may be incomplete
	default:
		r.Stop, r.Calls = StopDone, nil
	}
	return r, nil
}

// attempts counts the HTTP attempts of one call and remembers why the last one failed.
type attempts struct {
	n    int
	last string
}

type attemptsKey struct{}

type noticeKey struct{}

// WithRetryNotice returns a context whose Claude calls report each retry to notify, with the reason
// the attempt before it failed, such as "Claude is busy (429)". The SDK does the retrying.
func WithRetryNotice(ctx context.Context, notify func(reason string)) context.Context {
	return context.WithValue(ctx, noticeKey{}, notify)
}

// NoticeRetry tells the context's reporter, if any, that a call is being retried and why.
func NoticeRetry(ctx context.Context, reason string) {
	if notify, ok := ctx.Value(noticeKey{}).(func(string)); ok {
		notify(reason)
	}
}

func countAttempts(ctx context.Context) context.Context {
	return context.WithValue(ctx, attemptsKey{}, &attempts{})
}

// noticeRetries is an SDK middleware. The SDK calls it once per attempt, so from the second
// attempt on it tells the context's reporter why the previous one failed.
func noticeRetries(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	a, _ := req.Context().Value(attemptsKey{}).(*attempts)
	if a == nil {
		return next(req)
	}
	a.n++
	if a.n > 1 && a.last != "" {
		NoticeRetry(req.Context(), a.last)
	}
	resp, err := next(req)
	switch {
	case err != nil:
		a.last = "The connection to Claude failed"
	case resp.StatusCode == http.StatusTooManyRequests:
		a.last = "Claude is busy (429)"
	case resp.StatusCode == 529:
		a.last = "Claude is overloaded (529)"
	case resp.StatusCode >= 500:
		a.last = fmt.Sprintf("Claude had a server error (%d)", resp.StatusCode)
	case resp.StatusCode >= 400:
		a.last = fmt.Sprintf("Claude answered %d", resp.StatusCode)
	default:
		a.last = ""
	}
	return resp, err
}
