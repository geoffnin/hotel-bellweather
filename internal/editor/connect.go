package editor

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// OpenBrowser opens a URL in the system browser, when set. The desktop app
// sets it, because its webview can't open a browser tab itself. Without it,
// the page opens the URL.
var OpenBrowser func(string) error

// connectEndpoints are a provider's OAuth PKCE endpoints: the page that
// asks the user to approve, and the API that swaps the code for a key.
type connectEndpoints struct {
	Auth, Keys string
}

// connectable lists the providers whose key can come from a Connect button
// rather than a pasted key. OpenRouter is the only API with such a flow for
// apps (https://openrouter.ai/docs/guides/overview/auth/oauth); its key
// reaches many providers' models, and calls are billed to the user's own
// OpenRouter account.
var connectable = map[string]connectEndpoints{
	"openrouter": {Auth: "https://openrouter.ai/auth", Keys: "https://openrouter.ai/api/v1/auth/keys"},
}

// connectTimeout is how long an approval may take before the editor
// forgets the attempt.
const connectTimeout = 10 * time.Minute

// connector holds the one connect attempt in progress.
type connector struct {
	mu      sync.Mutex
	pending *pendingConnect
}

type pendingConnect struct {
	provider, keyEnv, envFile string
	state, verifier           string
	expires                   time.Time
}

func (c *connector) endpointsFor(provider string) (connectEndpoints, bool) {
	e, ok := connectable[provider]
	return e, ok
}

// connecting names the provider waiting on the user's approval, if any.
func (c *connector) connecting() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil || time.Now().After(c.pending.expires) {
		return ""
	}
	return c.pending.provider
}

// begin starts a PKCE flow and returns the URL where the user approves it.
// The callback goes to this editor at localhost, on the port the page uses.
func (c *connector) begin(host, provider, keyEnv, envFile string) (string, error) {
	ends, ok := c.endpointsFor(provider)
	if !ok {
		return "", fmt.Errorf("%s has no Connect button; set %s in .env instead", provider, keyEnv)
	}
	state, verifier := randomToken(), randomToken()
	sum := sha256.Sum256([]byte(verifier))
	callback := url.URL{Scheme: "http", Host: "localhost", Path: "/api/settings/connect/callback"}
	if _, port, err := net.SplitHostPort(host); err == nil {
		callback.Host = net.JoinHostPort("localhost", port)
	}
	q := url.Values{
		"callback_url":          {callback.String()},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"key_label":             {"Bellweather playtest bots"},
	}
	c.mu.Lock()
	c.pending = &pendingConnect{provider: provider, keyEnv: keyEnv, envFile: envFile, state: state, verifier: verifier, expires: time.Now().Add(connectTimeout)}
	c.mu.Unlock()
	return ends.Auth + "?" + q.Encode(), nil
}

// finish swaps the callback's code for a key and saves it to .env and the
// editor's environment. The state must match the attempt in progress, so
// another page can't plant a key.
func (c *connector) finish(state, code string) (string, error) {
	c.mu.Lock()
	p := c.pending
	if p == nil || time.Now().After(p.expires) || subtle.ConstantTimeCompare([]byte(state), []byte(p.state)) != 1 {
		c.mu.Unlock()
		return "", errors.New("this approval doesn't match a Connect started in the editor, or it took over 10 minutes. Press Connect again")
	}
	c.pending = nil
	c.mu.Unlock()
	if code == "" {
		return p.provider, errors.New("the provider sent no code back, so nothing was connected")
	}
	ends, _ := c.endpointsFor(p.provider)
	body, _ := json.Marshal(map[string]string{"code": code, "code_verifier": p.verifier, "code_challenge_method": "S256"})
	client := &http.Client{Timeout: 30 * time.Second}
	res, err := client.Post(ends.Keys, "application/json", bytes.NewReader(body))
	if err != nil {
		return p.provider, fmt.Errorf("couldn't reach %s: %w", p.provider, err)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var out struct {
		Key string `json:"key"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(data, &out) != nil || out.Key == "" {
		return p.provider, fmt.Errorf("%s didn't hand over a key (HTTP %d)", p.provider, res.StatusCode)
	}
	if err := saveKey(p.envFile, p.keyEnv, out.Key); err != nil {
		return p.provider, fmt.Errorf("got a key but couldn't save it to %s: %w", p.envFile, err)
	}
	return p.provider, nil
}

// envMu serializes reading and writing .env and the keys in the editor's
// environment: two saves must not rewrite .env from the same snapshot, and
// a load must not bring back a key removed while it read.
var envMu sync.Mutex

// saveKey sets a provider's key in .env and the editor's environment, or
// removes it from both when key is empty. A removed key stays valid at the
// provider until revoked there.
func saveKey(envFile, keyEnv, key string) error {
	envMu.Lock()
	defer envMu.Unlock()
	key = strings.TrimSpace(key)
	if len(key) > 1024 || strings.ContainsAny(key, " \t\r\n\"'#") {
		return errors.New("that doesn't look like an API key: keys are one word, with no spaces or quotes")
	}
	if err := setDotEnv(envFile, keyEnv, key); err != nil {
		return err
	}
	if key == "" {
		return os.Unsetenv(keyEnv)
	}
	return os.Setenv(keyEnv, key)
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// setDotEnv sets name=value in a .env file, replacing earlier lines for
// name, or removes them when value is empty. The file stays private to the
// user.
func setDotEnv(file, name, value string) error {
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		key, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "export "), "=")
		if line == "" || ok && strings.TrimSpace(key) == name {
			continue
		}
		lines = append(lines, line)
	}
	if value != "" {
		lines = append(lines, name+"="+value)
	}
	text := strings.Join(lines, "\n")
	if text != "" {
		text += "\n"
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".env-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(text); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// connectPage is what the browser shows after the provider sends it back.
func connectPage(rw http.ResponseWriter, provider string, err error) {
	title, text := "Connected", fmt.Sprintf("%s is connected. You can close this tab and go back to the world editor.", provider)
	code := http.StatusOK
	if err != nil {
		title, text, code = "Not connected", err.Error(), http.StatusBadRequest
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.WriteHeader(code)
	_, _ = fmt.Fprintf(rw, `<!doctype html><meta charset="utf-8"><title>%s</title>
<body style="font:15px system-ui;margin:3em;max-width:40em"><h1 style="font-size:20px">%s</h1><p>%s</p>`,
		html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}
