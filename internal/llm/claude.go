package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	opts := append([]option.RequestOption{option.WithMaxRetries(1)}, cfg.ClientOptions...)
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
		// If a safety classifier declines, let the API answer with a fallback model instead of failing.
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}

	start := time.Now()
	msg, err := c.client.Beta.Messages.New(ctx, params)
	if err != nil {
		var apierr *anthropic.Error
		if errors.As(err, &apierr) {
			c.cfg.Log.Warn("llm call failed", "model", model, "status", apierr.StatusCode, "type", apierr.Type())
		} else {
			c.cfg.Log.Warn("llm call failed", "model", model, "err", err)
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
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
