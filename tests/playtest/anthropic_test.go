package playtest

import (
	"context"
	"encoding/json"
	"hotel-bellweather/tests/playtest/playtestpb"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// TestAnthropicRequest checks the request the adapter sends and how it reads
// the reply, against a fake API.
func TestAnthropicRequest(t *testing.T) {
	var body map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
			"content":[{"type":"text","text":"{\"goal\":\"look around\",\"want\":\"answers\",\"commands\":[\"look\"],\"interrupt_on\":[\"speech\"],\"wait_seconds\":0,\"note_kind\":\"none\",\"note\":\"\",\"done\":false}"}],
			"stop_reason":"end_turn","usage":{"input_tokens":100,"cache_creation_input_tokens":2000,"cache_read_input_tokens":5000,"output_tokens":300}}`)
	}))
	defer api.Close()
	client := anthropic.NewClient(option.WithBaseURL(api.URL), option.WithAPIKey("test"))
	price := &playtestpb.ModelPrice{Rates: &playtestpb.Rates{Input: 0.1, CacheWrite: 0.125, CacheRead: 0.01, Output: 0.5}}
	a := &Anthropic{Client: &client, Model: "claude-haiku-5-5", Effort: "low", MaxOutput: 4000, Price: price, Slots: make(chan struct{}, 1)}
	plan, reply, usage, err := a.Think(context.Background(), Prompt{System: "sys", Read: "now",
		History: []Exchange{{Read: "before", Reply: `{"goal":"x"}`}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Commands) != 1 || plan.Commands[0] != "look" || plan.Goal != "look around" || reply == "" {
		t.Errorf("plan = %+v", plan)
	}
	if want := (100*0.1 + 2000*0.125 + 5000*0.01 + 300*0.5) / 1e6; math.Abs(usage.CostUSD-want) > 1e-12 {
		t.Errorf("cost = %g, want %g", usage.CostUSD, want)
	}
	config, _ := body["output_config"].(map[string]any)
	format, _ := config["format"].(map[string]any)
	if body["model"] != "claude-haiku-5-5" || config["effort"] != "low" || format["type"] != "json_schema" || body["cache_control"] == nil {
		t.Errorf("request = %v", body)
	}
	if messages, _ := body["messages"].([]any); len(messages) != 3 {
		t.Errorf("want history plus the new turn, got %d messages", len(messages))
	}
	if a.WorstCase(Prompt{System: "sys", Read: "now"}) <= 4000*0.5/1e6 {
		t.Error("worst case should cover every output token")
	}
}
