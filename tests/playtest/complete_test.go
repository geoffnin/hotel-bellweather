package playtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hotel-bellweather/tests/playtest/playtestpb"
)

func TestCompleteAsksForJSONAndReturnsTheText(t *testing.T) {
	t.Setenv("TEST_COMPLETE_KEY", "k")
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if r.Header.Get("Authorization") != "Bearer k" || req.Model != "m" || req.ResponseFormat["type"] != formatJSONObject || len(req.Messages) != 2 {
			http.Error(rw, "bad request", http.StatusBadRequest)
			return
		}
		_, _ = rw.Write([]byte(`{"choices":[{"message":{"content":"` + "```json\\n{\\\"ok\\\":true}\\n```" + `"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	p := &playtestpb.Provider{Name: "test", BaseUrl: srv.URL, ApiKeyEnv: "TEST_COMPLETE_KEY"}
	got, err := Complete(context.Background(), p, "m", "system", "user", 100)
	if err != nil || got != `{"ok":true}` {
		t.Fatalf("%q %v", got, err)
	}
}
