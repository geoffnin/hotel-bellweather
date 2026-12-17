package playtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hotel-bellweather/tests/playtest/playtestpb"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	formatJSONSchema = "json_schema"
	formatJSONObject = "json_object"
	// Attempts per call when the API says to slow down or is briefly down.
	openAIAttempts = 6
	maxBackoff     = 60 * time.Second
)

// openAIBackoff is the first wait after a rate limit; tests shorten it.
var openAIBackoff = 2 * time.Second

// OpenAI is a mind backed by any API that speaks the OpenAI chat completions
// format: Gemini, Groq, OpenRouter, Cerebras, a local Ollama.
type OpenAI struct {
	Provider  *playtestpb.Provider
	Model     string
	Effort    string
	MaxOutput int64
	Price     *playtestpb.ModelPrice
	HTTP      *http.Client
	// Slots limits calls in flight and Pace spaces out their starts, across
	// every bot using this provider.
	Slots chan struct{}
	Pace  *Pacer
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model           string         `json:"model"`
	Messages        []chatMessage  `json:"messages"`
	MaxTokens       int64          `json:"max_tokens,omitempty"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	ResponseFormat  map[string]any `json:"response_format"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int64 `json:"prompt_tokens"`
		CompletionTokens    int64 `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

func (o *OpenAI) request(p Prompt) chatRequest {
	messages := []chatMessage{{Role: "system", Content: p.System}}
	for _, e := range p.History {
		messages = append(messages, chatMessage{"user", e.Read}, chatMessage{"assistant", e.Reply})
	}
	messages = append(messages, chatMessage{"user", p.Read})
	format := map[string]any{"type": formatJSONObject}
	if o.Provider.GetResponseFormat() != formatJSONObject {
		format = map[string]any{"type": formatJSONSchema,
			"json_schema": map[string]any{"name": "plan", "strict": true, "schema": planSchema()}}
	}
	return chatRequest{Model: o.Model, Messages: messages, MaxTokens: o.MaxOutput,
		ReasoningEffort: o.Effort, ResponseFormat: format}
}

func (o *OpenAI) WorstCase(p Prompt) float64 {
	return WorstCase(o.Price, promptTokens(p), o.MaxOutput)
}

func (o *OpenAI) Think(ctx context.Context, p Prompt) (Plan, string, Usage, error) {
	select {
	case o.Slots <- struct{}{}:
		defer func() { <-o.Slots }()
	case <-ctx.Done():
		return Plan{}, "", Usage{}, ctx.Err()
	}
	body, err := json.Marshal(o.request(p))
	if err != nil {
		return Plan{}, "", Usage{}, err
	}
	start := time.Now()
	resp, err := o.post(ctx, body)
	if err != nil {
		return Plan{}, "", Usage{Latency: time.Since(start)}, err
	}
	u := Usage{
		Input:     resp.Usage.PromptTokens - resp.Usage.PromptTokensDetails.CachedTokens,
		CacheRead: resp.Usage.PromptTokensDetails.CachedTokens,
		Output:    resp.Usage.CompletionTokens,
		Latency:   time.Since(start),
	}
	if len(resp.Choices) == 0 {
		return Plan{}, "", u, errors.New("the reply had no choices")
	}
	choice := resp.Choices[0]
	u.StopReason = choice.FinishReason
	u.CostUSD = Cost(o.Price, u)
	switch {
	case choice.Message.Refusal != "":
		return Plan{}, "", u, fmt.Errorf("the model declined this turn: %s", oneLine(choice.Message.Refusal, 200))
	case choice.FinishReason == "length":
		return Plan{}, "", u, fmt.Errorf("the reply hit max_output_tokens (%d)", o.MaxOutput)
	}
	text := choice.Message.Content
	plan, err := parsePlan(stripFence(text))
	return plan, text, u, err
}

// post sends one chat completion, waiting its turn under the provider's rate
// limit and retrying when the API asks to slow down or is briefly down.
func (o *OpenAI) post(ctx context.Context, body []byte) (*chatResponse, error) {
	url := strings.TrimRight(o.Provider.GetBaseUrl(), "/") + "/chat/completions"
	key := ""
	if env := o.Provider.GetApiKeyEnv(); env != "" {
		key = os.Getenv(env)
	}
	backoff := openAIBackoff
	for attempt := 1; ; attempt++ {
		if err := o.Pace.Wait(ctx); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := o.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		_ = res.Body.Close()
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK {
			var out chatResponse
			if err := json.Unmarshal(data, &out); err != nil {
				return nil, fmt.Errorf("%s: unreadable reply: %w", o.Provider.GetName(), err)
			}
			return &out, nil
		}
		failure := fmt.Errorf("%s: HTTP %d: %s", o.Provider.GetName(), res.StatusCode, oneLine(string(data), 500))
		retry := res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500
		if !retry || attempt == openAIAttempts {
			return nil, failure
		}
		wait := backoff
		if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		if wait > maxBackoff {
			wait = maxBackoff
		}
		backoff = min(backoff*2, maxBackoff)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// stripFence removes a ```json fence some models wrap JSON in.
func stripFence(text string) string {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "```") {
		return t
	}
	t = strings.TrimPrefix(t, "```")
	t = strings.TrimPrefix(t, "json")
	return strings.TrimSuffix(strings.TrimSpace(t), "```")
}

// Pacer spaces out request starts to stay under a requests-per-minute limit.
// It runs on real time, not the run's scaled clock: the limit is the API's.
type Pacer struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

// NewPacer allows perMinute starts a minute; 0 means no limit.
func NewPacer(perMinute float64) *Pacer {
	p := &Pacer{}
	if perMinute > 0 {
		p.interval = time.Duration(float64(time.Minute) / perMinute)
	}
	return p
}

// Wait blocks until the caller may start a request.
func (p *Pacer) Wait(ctx context.Context) error {
	if p == nil || p.interval == 0 {
		return ctx.Err()
	}
	p.mu.Lock()
	now := time.Now()
	slot := p.next
	if slot.Before(now) {
		slot = now
	}
	p.next = slot.Add(p.interval)
	p.mu.Unlock()
	select {
	case <-time.After(time.Until(slot)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
