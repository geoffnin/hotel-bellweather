package playtest

import (
	"context"
	"encoding/json"
	"hotel-bellweather/tests/playtest/playtestpb"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const planReply = `{"goal":"look around","want":"answers","commands":["look"],"interrupt_on":["speech"],"wait_seconds":0,"note_kind":"none","note":"","done":false}`

// TestOpenAIRequest checks the chat completions request, the retry after a
// rate limit and how the reply is read, against a fake API.
func TestOpenAIRequest(t *testing.T) {
	old := openAIBackoff
	openAIBackoff = 10 * time.Millisecond
	t.Cleanup(func() { openAIBackoff = old })
	t.Setenv("TEST_API_KEY", "sekrit")
	var calls atomic.Int32
	var body map[string]any
	var auth, path string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, `{"error":"slow down"}`, http.StatusTooManyRequests)
			return
		}
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil {
			t.Error(err)
		}
		reply, _ := json.Marshal("```json\n" + planReply + "\n```")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":`+string(reply)+`},"finish_reason":"stop"}],
			"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_tokens_details":{"cached_tokens":600}}}`)
	}))
	defer api.Close()
	o := &OpenAI{Provider: &playtestpb.Provider{Name: "test", BaseUrl: api.URL + "/v1/", ApiKeyEnv: "TEST_API_KEY"},
		Model: "m", Effort: "low", MaxOutput: 4000, Price: &playtestpb.ModelPrice{Free: true},
		HTTP: api.Client(), Slots: make(chan struct{}, 1), Pace: NewPacer(0)}
	plan, _, usage, err := o.Think(context.Background(), Prompt{System: "sys", Read: "now",
		History: []Exchange{{Read: "before", Reply: `{"goal":"x"}`}}})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want a retry after the 429", calls.Load())
	}
	if len(plan.Commands) != 1 || plan.Goal != "look around" {
		t.Errorf("plan = %+v", plan)
	}
	if usage.Input != 400 || usage.CacheRead != 600 || usage.Output != 200 || usage.CostUSD != 0 {
		t.Errorf("usage = %+v", usage)
	}
	if auth != "Bearer sekrit" || path != "/v1/chat/completions" {
		t.Errorf("auth %q, path %q", auth, path)
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 4 || msgs[0].(map[string]any)["role"] != "system" || msgs[2].(map[string]any)["role"] != "assistant" {
		t.Errorf("messages = %v", msgs)
	}
	format := body["response_format"].(map[string]any)
	if format["type"] != "json_schema" || body["reasoning_effort"] != "low" || body["model"] != "m" {
		t.Errorf("body = %v", body)
	}
}

func TestOpenAIErrorsShowTheReply(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"API key not valid"}}`, http.StatusBadRequest)
	}))
	defer api.Close()
	o := &OpenAI{Provider: &playtestpb.Provider{Name: "test", BaseUrl: api.URL, ResponseFormat: formatJSONObject},
		Model: "m", Price: &playtestpb.ModelPrice{Free: true}, HTTP: api.Client(), Slots: make(chan struct{}, 1)}
	_, _, _, err := o.Think(context.Background(), Prompt{System: "sys", Read: "now"})
	if err == nil || !strings.Contains(err.Error(), "HTTP 400") || !strings.Contains(err.Error(), "API key not valid") {
		t.Errorf("err = %v", err)
	}
}

func TestPacerSpacesRequests(t *testing.T) {
	p := NewPacer(1200) // one every 50ms
	start := time.Now()
	for range 3 {
		if err := p.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took < 100*time.Millisecond {
		t.Errorf("3 requests took %v, want at least 100ms", took)
	}
}

func TestDropUnavailable(t *testing.T) {
	t.Setenv("HAVE_KEY", "x")
	t.Setenv("MISSING_KEY", "")
	c := &Config{
		Providers: []*playtestpb.Provider{{Name: "a", ApiKeyEnv: "HAVE_KEY"}, {Name: "b", ApiKeyEnv: "MISSING_KEY"}},
		Personas: []*playtestpb.Persona{
			{Id: "mixed", Models: []*playtestpb.ModelChoice{{Provider: "a"}, {Provider: "b"}}},
			{Id: "only-b", Models: []*playtestpb.ModelChoice{{Provider: "b"}}},
		},
	}
	dropped, err := c.DropUnavailable()
	if err != nil || len(dropped) != 2 || len(c.Personas) != 1 || len(c.Personas[0].Models) != 1 {
		t.Errorf("dropped %v, personas %v, err %v", dropped, c.Personas, err)
	}
	c.Personas = []*playtestpb.Persona{{Id: "only-b", Models: []*playtestpb.ModelChoice{{Provider: "b"}}}}
	if _, err := c.DropUnavailable(); err == nil {
		t.Error("want an error when no persona is left")
	}
}
