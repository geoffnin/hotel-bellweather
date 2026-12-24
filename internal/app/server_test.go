package app

import (
	"context"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"hotel-bellweather/tests/client"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDialogueTurnsAreLogged(t *testing.T) {
	dir := t.TempDir()
	clock := &stepClock{now: time.Now()}
	server, err := Start(Config{WorldDirectory: "../../tests/worlds/hotel-v2", Address: "127.0.0.1:0", DisableTicker: true, TelemetryDir: dir, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := client.Dial(ctx, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []func() error{
		func() error { _, err := c.Login(ctx, "logger"); return err },
		func() error { _, err := c.Create(ctx); return err },
		func() error { _, err := c.Command(ctx, "start"); return err },
		// The hotel paces its arrival; skip ahead to the foyer.
		func() error { clock.add(time.Minute); return nil },
		func() error { _, err := c.Command(ctx, "ask clerk Where did you leave the brass key?"); return err },
		func() error { _, err := c.Command(ctx, "ask clerk do you sell pizza"); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	_ = c.Close()
	server.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "*.binpb"))
	var turns []*telemetrypb.DialogueTurn
	for _, f := range files {
		if err := telemetry.ReadFile(f, func(e *telemetrypb.Event) error {
			if e.GetGame() == "" || e.GetPlayer() == "" || e.GetWorldFingerprint() == "" {
				t.Errorf("event lacks its game, player or world: %v", e)
			}
			turns = append(turns, e.GetDialogueTurn())
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(turns) != 2 {
		t.Fatalf("want 2 logged turns, got %d", len(turns))
	}
	if turns[0].GetNpc() != "clerk" || turns[0].GetQuestion() != "key" || turns[0].GetOutcome() != telemetrypb.Outcome_OUTCOME_ANSWERED {
		t.Fatalf("first turn: %v", turns[0])
	}
	if turns[1].GetSaid() != "do you sell pizza" || turns[1].GetOutcome() != telemetrypb.Outcome_OUTCOME_NOT_UNDERSTOOD {
		t.Fatalf("second turn: %v", turns[1])
	}
}

// stepClock is a clock the test moves forward by hand.
type stepClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *stepClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *stepClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestCloseDuringAStalledShare(t *testing.T) {
	stalled := make(chan struct{})
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":"BELL7KQ9","token":"secret"}`))
		case http.MethodGet:
			<-stalled // never answers the control handshake
		}
	}))
	defer relay.Close()
	defer close(stalled) // before relay.Close, which waits for handlers
	server, err := Start(Config{WorldDirectory: "../../tests/worlds/hotel-v2", Address: "127.0.0.1:0", DisableTicker: true, Relay: relay.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := client.Dial(ctx, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Login(ctx, "host"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create(ctx); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = c.Request(ctx, protocol.Request{Op: "share"}) }()
	time.Sleep(200 * time.Millisecond) // the share is now stuck in the handshake
	start := time.Now()
	server.Close()
	if waited := time.Since(start); waited > 3*time.Second {
		t.Fatalf("Close waited %s for a stalled share", waited)
	}
}
