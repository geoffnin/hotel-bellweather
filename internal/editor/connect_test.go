package editor

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const connectRun = `# proto-message: bellweather.playtest.v1.Run

name: "connect"
world: "."
providers_file: "../providers.textproto"
prices_file: "../prices.textproto"
personas: {
  id: "p"
  name: "P"
  models: { provider: "openrouter" model: "m:free" }
}
brief: "A test."
`

const connectProviders = `# proto-message: bellweather.playtest.v1.Providers

providers: {
  name: "openrouter"
  base_url: "https://example.invalid/api/v1"
  api_key_env: "OPENROUTER_API_KEY"
  requests_per_minute: 10
}
`

const connectPrices = `# proto-message: bellweather.playtest.v1.Prices

models: { provider: "openrouter" model: "m:free" free: true }
`

// TestConnectOpenRouter walks the Connect button's PKCE flow against a fake
// OpenRouter: the editor hands out the approval URL, the callback swaps the
// code for a key with the matching verifier, and the key lands in .env.
func TestConnectOpenRouter(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	dir := hotel(t)
	play := filepath.Join(dir, "playtest")
	for name, text := range map[string]string{
		"runs/connect.textproto": connectRun,
		"providers.textproto":    connectProviders,
		"prices.textproto":       connectPrices,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(play, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(play, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	envFile := filepath.Join(dir, ".env")
	if err := os.WriteFile(envFile, []byte("GEMINI_API_KEY_OTHER=keep\nOPENROUTER_API_KEY=old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Setenv("OPENROUTER_API_KEY", "") // .env is read only for unset names.

	var challenge string
	fake := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		sum := sha256.Sum256([]byte(req["code_verifier"]))
		if req["code"] != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || req["code_challenge_method"] != "S256" {
			http.Error(rw, "bad exchange", http.StatusForbidden)
			return
		}
		_, _ = rw.Write([]byte(`{"key":"sk-or-new","user_id":"u"}`))
	}))
	defer fake.Close()

	w := open(t, dir)
	h := Handler(w)
	real := connectable["openrouter"]
	connectable["openrouter"] = connectEndpoints{Auth: "https://openrouter.test/auth", Keys: fake.URL}
	defer func() { connectable["openrouter"] = real }()

	call := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:4123"+path, &buf)
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		return rw
	}
	providerRow := func() botProvider {
		t.Helper()
		var s botStatus
		_ = json.Unmarshal(call("GET", "/api/bots", nil).Body.Bytes(), &s)
		for _, p := range s.Setup.Providers {
			if p.Name == "openrouter" {
				return p
			}
		}
		t.Fatalf("no openrouter provider in %+v (runs %+v)", s.Setup.Providers, s.Setup.Runs)
		return botProvider{}
	}
	// The old key in .env counts until it's replaced.
	if p := providerRow(); !p.Connect || !p.HasKey {
		t.Fatalf("openrouter should be connectable and read from .env: %+v", p)
	}
	_ = os.Unsetenv("OPENROUTER_API_KEY")

	if rw := call("POST", "/api/settings/connect", map[string]string{"provider": "groq"}); rw.Code != http.StatusNotFound {
		t.Errorf("an unknown provider should be refused, got %d", rw.Code)
	}
	rw := call("POST", "/api/settings/connect", map[string]string{"provider": "openrouter"})
	var started struct {
		URL    string `json:"url"`
		Opened bool   `json:"opened"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &started); err != nil || rw.Code != 200 {
		t.Fatalf("connect: %d %s", rw.Code, rw.Body.String())
	}
	u, _ := url.Parse(started.URL)
	q := u.Query()
	challenge = q.Get("code_challenge")
	if u.Host != "openrouter.test" || q.Get("callback_url") != "http://localhost:4123/api/settings/connect/callback" || q.Get("code_challenge_method") != "S256" || challenge == "" {
		t.Fatalf("approval URL: %s", started.URL)
	}
	if p := providerRow(); !p.Connecting {
		t.Errorf("the provider should show as connecting: %+v", p)
	}

	if rw := call("GET", "/api/settings/connect/callback?code=the-code&state=wrong", nil); rw.Code != http.StatusBadRequest {
		t.Errorf("a wrong state should be refused, got %d", rw.Code)
	}
	// A refused callback ends the attempt, so start again.
	rw = call("POST", "/api/settings/connect", map[string]string{"provider": "openrouter"})
	_ = json.Unmarshal(rw.Body.Bytes(), &started)
	u, _ = url.Parse(started.URL)
	challenge = u.Query().Get("code_challenge")
	rw = call("GET", "/api/settings/connect/callback?code=the-code&state="+url.QueryEscape(u.Query().Get("state")), nil)
	if rw.Code != 200 || !strings.Contains(rw.Body.String(), "openrouter is connected") {
		t.Fatalf("callback: %d %s", rw.Code, rw.Body.String())
	}
	env, _ := os.ReadFile(envFile)
	if string(env) != "GEMINI_API_KEY_OTHER=keep\nOPENROUTER_API_KEY=sk-or-new\n" {
		t.Errorf(".env after connect:\n%s", env)
	}
	if st, _ := os.Stat(envFile); st.Mode().Perm() != 0o600 {
		t.Errorf(".env should stay private, mode %v", st.Mode().Perm())
	}
	if p := providerRow(); !p.HasKey || p.Connecting {
		t.Errorf("connected provider: %+v", p)
	}
	if strings.Contains(call("GET", "/api/bots", nil).Body.String(), "sk-or-new") {
		t.Error("the key must not reach the page")
	}

	if rw := call("POST", "/api/settings/key", map[string]string{"provider": "openrouter", "key": ""}); rw.Code != 200 {
		t.Fatalf("disconnect: %d %s", rw.Code, rw.Body.String())
	}
	env, _ = os.ReadFile(envFile)
	if string(env) != "GEMINI_API_KEY_OTHER=keep\n" || os.Getenv("OPENROUTER_API_KEY") != "" {
		t.Errorf(".env after disconnect:\n%s", env)
	}

	// A pasted key goes the same way, and only one-word keys are taken.
	if rw := call("POST", "/api/settings/key", map[string]string{"provider": "openrouter", "key": "two words"}); rw.Code != http.StatusUnprocessableEntity {
		t.Errorf("a key with a space should be refused, got %d", rw.Code)
	}
	if rw := call("POST", "/api/settings/key", map[string]string{"provider": "openrouter", "key": " sk-or-pasted\n"}); rw.Code != 200 || strings.Contains(rw.Body.String(), "sk-or-pasted") {
		t.Fatalf("set key: %d %s", rw.Code, rw.Body.String())
	}
	env, _ = os.ReadFile(envFile)
	if string(env) != "GEMINI_API_KEY_OTHER=keep\nOPENROUTER_API_KEY=sk-or-pasted\n" || os.Getenv("OPENROUTER_API_KEY") != "sk-or-pasted" {
		t.Errorf(".env after setting a key:\n%s", env)
	}
	if p := providerRow(); !p.HasKey {
		t.Errorf("a pasted key should count: %+v", p)
	}
}
