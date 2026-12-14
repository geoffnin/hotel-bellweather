package playtest

import (
	"context"
	"fmt"
	"hotel-bellweather/tests/playtest/playtestpb"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Anthropic is a mind backed by a Claude model through the Messages API. The
// client reads ANTHROPIC_API_KEY from the environment.
type Anthropic struct {
	Client    *anthropic.Client
	Model     string
	Effort    string
	MaxOutput int64
	Price     *playtestpb.ModelPrice
	// Slots limits calls in flight across every bot using this provider.
	Slots chan struct{}
}

// NewAnthropicClient makes one client to share between bots. The SDK retries
// rate limits and overloads with backoff.
func NewAnthropicClient() *anthropic.Client {
	c := anthropic.NewClient(option.WithMaxRetries(6))
	return &c
}

func (a *Anthropic) params(p Prompt) anthropic.MessageNewParams {
	var messages []anthropic.MessageParam
	for _, e := range p.History {
		messages = append(messages,
			anthropic.NewUserMessage(anthropic.NewTextBlock(e.Read)),
			anthropic.NewAssistantMessage(anthropic.NewTextBlock(e.Reply)))
	}
	messages = append(messages, anthropic.NewUserMessage(anthropic.NewTextBlock(p.Read)))
	params := anthropic.MessageNewParams{
		Model:     a.Model,
		MaxTokens: a.MaxOutput,
		System:    []anthropic.TextBlockParam{{Text: p.System}},
		Messages:  messages,
		// Caches the system prompt and history up to the newest turn.
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
		OutputConfig: anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: planSchema()}},
	}
	if a.Effort != "" {
		params.OutputConfig.Effort = anthropic.OutputConfigEffort(a.Effort)
	}
	return params
}

func promptTokens(p Prompt) int64 {
	n := estimateTokens(p.System) + estimateTokens(p.Read) + 500
	for _, e := range p.History {
		n += estimateTokens(e.Read) + estimateTokens(e.Reply)
	}
	return n
}

func (a *Anthropic) WorstCase(p Prompt) float64 {
	return WorstCase(a.Price, promptTokens(p), a.MaxOutput)
}

func (a *Anthropic) Think(ctx context.Context, p Prompt) (Plan, string, Usage, error) {
	select {
	case a.Slots <- struct{}{}:
		defer func() { <-a.Slots }()
	case <-ctx.Done():
		return Plan{}, "", Usage{}, ctx.Err()
	}
	start := time.Now()
	resp, err := a.Client.Messages.New(ctx, a.params(p))
	if err != nil {
		return Plan{}, "", Usage{Latency: time.Since(start)}, err
	}
	u := Usage{
		Input: resp.Usage.InputTokens, CacheWrite: resp.Usage.CacheCreationInputTokens,
		CacheRead: resp.Usage.CacheReadInputTokens, Output: resp.Usage.OutputTokens,
		Latency: time.Since(start), StopReason: string(resp.StopReason),
	}
	u.CostUSD = Cost(a.Price, u)
	if resp.StopReason == anthropic.StopReasonRefusal {
		return Plan{}, "", u, fmt.Errorf("the model declined this turn")
	}
	if resp.StopReason == anthropic.StopReasonMaxTokens {
		return Plan{}, "", u, fmt.Errorf("the reply hit max_output_tokens (%d)", a.MaxOutput)
	}
	var text strings.Builder
	for _, block := range resp.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	plan, err := parsePlan(text.String())
	return plan, text.String(), u, err
}
