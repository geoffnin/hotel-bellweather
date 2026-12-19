package playtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"hotel-bellweather/tests/playtest/playtestpb"
)

// LoadProviders reads a providers file.
func LoadProviders(file string) (*playtestpb.Providers, error) {
	ps := &playtestpb.Providers{}
	return ps, decode(file, ps)
}

// Complete sends one system and user message to an OpenAI-compatible
// provider, asking for a JSON object, and returns the reply's text. The
// world editor's AI help uses it; bots use Think.
func Complete(ctx context.Context, p *playtestpb.Provider, model, system, user string, maxOutput int64) (string, error) {
	o := &OpenAI{Provider: p, Model: model, MaxOutput: maxOutput, HTTP: &http.Client{Timeout: 3 * time.Minute}, Pace: NewPacer(p.GetRequestsPerMinute())}
	body, err := json.Marshal(chatRequest{
		Model:          model,
		Messages:       []chatMessage{{"system", system}, {"user", user}},
		MaxTokens:      maxOutput,
		ResponseFormat: map[string]any{"type": formatJSONObject},
	})
	if err != nil {
		return "", err
	}
	resp, err := o.post(ctx, body)
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("the reply had no choices")
	}
	c := resp.Choices[0]
	switch {
	case c.Message.Refusal != "":
		return "", fmt.Errorf("the model declined: %s", oneLine(c.Message.Refusal, 200))
	case c.FinishReason == "length":
		return "", fmt.Errorf("the reply hit the %d-token limit", maxOutput)
	}
	return strings.TrimSpace(stripFence(c.Message.Content)), nil
}
