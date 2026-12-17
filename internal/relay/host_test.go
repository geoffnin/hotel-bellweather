package relay

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ws "github.com/gorilla/websocket"
)

// fakeRelay speaks the relay's host side: it registers one game, announces
// a guest on the control socket, and records the pipe and the close.
type fakeRelay struct {
	mu      sync.Mutex
	auth    []string
	deleted bool
	pipe    chan *ws.Conn
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.mu.Unlock()
	up := ws.Upgrader{}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/games":
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"code":"BELL7KQ9","token":"secret"}`))
	case r.Method == http.MethodDelete && r.URL.Path == "/v1/games/BELL7KQ9":
		f.mu.Lock()
		f.deleted = true
		f.mu.Unlock()
	case r.URL.Path == "/v1/host/BELL7KQ9":
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_ = c.WriteMessage(ws.TextMessage, []byte(`{"type":"open","id":"guest-1"}`))
		for {
			_, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if string(data) == "ping" {
				_ = c.WriteMessage(ws.TextMessage, []byte("pong"))
			}
		}
	case r.URL.Path == "/v1/host/BELL7KQ9/pipe/guest-1":
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		f.pipe <- c
	default:
		http.NotFound(w, r)
	}
}

func TestHostServesGuestsAndCloses(t *testing.T) {
	Ping = 50 * time.Millisecond
	relay := &fakeRelay{pipe: make(chan *ws.Conn, 1)}
	server := httptest.NewServer(relay)
	defer server.Close()
	served := make(chan string, 1)
	c := &Client{URL: server.URL, Serve: func(ctx context.Context, conn *ws.Conn) {
		_, data, err := conn.ReadMessage()
		if err == nil {
			served <- string(data)
		}
		<-ctx.Done()
	}}
	h, err := c.Host(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.Code != "BELL7KQ9" {
		t.Fatalf("code %q", h.Code)
	}
	guest := <-relay.pipe
	if err := guest.WriteMessage(ws.TextMessage, []byte(`{"op":"login"}`)); err != nil {
		t.Fatal(err)
	}
	if got := <-served; got != `{"op":"login"}` {
		t.Fatalf("served %q", got)
	}
	time.Sleep(3 * Ping) // a few pings and pongs on the control socket
	h.Close()
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if !relay.deleted {
		t.Fatal("Close didn't take the game off the relay")
	}
	for _, a := range relay.auth[1:] {
		if a != "Bearer secret" {
			t.Fatalf("a host request went without the token: %q", a)
		}
	}
	_ = guest.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := guest.ReadMessage(); err == nil || isTimeout(err) {
		t.Fatal("the guest's pipe stayed open after Close")
	}
}

func TestEndpoint(t *testing.T) {
	for base, want := range map[string]string{
		"https://relay.example.com/": "wss://relay.example.com/v1/host/X",
		"http://127.0.0.1:8787":      "ws://127.0.0.1:8787/v1/host/X",
		"ws://127.0.0.1:8787":        "ws://127.0.0.1:8787/v1/host/X",
		"relay.example.com":          "wss://relay.example.com/v1/host/X",
	} {
		if got := (&Client{URL: base}).endpoint("ws", "/v1/host/X"); got != want {
			t.Errorf("%s: %s, want %s", base, got, want)
		}
	}
	if got := (&Client{URL: "https://r.example.com"}).endpoint("http", "/v1/games"); !strings.HasPrefix(got, "https://") {
		t.Errorf("http endpoint %s", got)
	}
}

func TestHostGivesUpWhenTheControlHandshakeStalls(t *testing.T) {
	for _, stop := range []string{"deadline", "cancel"} {
		t.Run(stop, func(t *testing.T) { handshakeStalls(t, stop) })
	}
}

func handshakeStalls(t *testing.T, stop string) {
	stalled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":"BELL7KQ9","token":"secret"}`))
			return
		}
		if r.Method == http.MethodGet {
			<-stalled // Never answers the WebSocket handshake.
		}
	}))
	defer server.Close()
	defer close(stalled)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	if stop == "cancel" {
		// A shutdown: no deadline, just a cancel.
		ctx, cancel = context.WithCancel(context.Background())
		time.AfterFunc(200*time.Millisecond, cancel)
	}
	defer cancel()
	start := time.Now()
	if _, err := (&Client{URL: server.URL}).Host(ctx); err == nil {
		t.Fatal("Host succeeded without a control socket")
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Fatalf("Host waited %s after its context ended", waited)
	}
}

func TestGoneWhenTheRelayForgetsTheGame(t *testing.T) {
	Retry = 10 * time.Millisecond
	var dials atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":"BELL7KQ9","token":"secret"}`))
		case r.URL.Path == "/v1/host/BELL7KQ9" && dials.Add(1) == 1:
			c, err := (&ws.Upgrader{}).Upgrade(w, r, nil)
			if err == nil {
				_ = c.Close() // drops at once; the redial finds the game gone
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	gone := make(chan *Hosted, 1)
	c := &Client{URL: server.URL, Serve: func(context.Context, *ws.Conn) {}, Gone: func(h *Hosted) { gone <- h }}
	h, err := c.Host(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	select {
	case got := <-gone:
		if got != h {
			t.Fatal("Gone named another game")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never told that the relay forgot the game")
	}
}

func TestARelayThatDropsAtOnceGetsBackoff(t *testing.T) {
	Retry, MaxRetry = 20*time.Millisecond, time.Second
	defer func() { Retry, MaxRetry = time.Second, 30*time.Second }()
	var dials atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":"BELL7KQ9","token":"secret"}`))
		case r.URL.Path == "/v1/host/BELL7KQ9":
			dials.Add(1)
			if c, err := (&ws.Upgrader{}).Upgrade(w, r, nil); err == nil {
				_ = c.Close()
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := &Client{URL: server.URL, Serve: func(context.Context, *ws.Conn) {}}
	h, err := c.Host(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	h.Close()
	// Waits of 20, 40, 80, 160 and 320 ms fit about 6 dials in 600 ms; a
	// wait reset after every session would make about 30.
	if n := dials.Load(); n > 10 {
		t.Errorf("%d control dials in 600 ms", n)
	}
}

// isTimeout says whether err is a read deadline passing, which means the
// connection stayed open.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
