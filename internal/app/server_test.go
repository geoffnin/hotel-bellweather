package app

import (
	"context"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/client"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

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
	server, err := Start(Config{WorldDirectory: "../../worlds/hotel", Address: "127.0.0.1:0", DisableTicker: true, Relay: relay.URL})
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
