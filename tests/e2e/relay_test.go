package e2e

import (
	"context"
	"hotel-bellweather/internal/app"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/client"
	"hotel-bellweather/tests/harness"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRelay plays a shared game through a running relay: start one with
// `cd relay && npx wrangler dev` and set HOTEL_RELAY_URL=http://127.0.0.1:8787.
func TestRelay(t *testing.T) {
	relay := os.Getenv("HOTEL_RELAY_URL")
	if relay == "" {
		t.Skip("set HOTEL_RELAY_URL to a running relay (cd relay && npx wrangler dev)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server, err := app.Start(app.Config{WorldDirectory: harness.WorldDirectory(), Address: "127.0.0.1:0", Relay: relay, DisableTicker: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	host, err := client.Dial(ctx, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if _, err := host.Login(ctx, "Host"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Create(ctx); err != nil {
		t.Fatal(err)
	}
	shared, err := host.Request(ctx, protocol.Request{Op: "share"})
	if err != nil {
		t.Fatal(err)
	}
	online := shared.Game.Online
	if len(online) != 8 {
		t.Fatalf("share: no online code in %+v", shared.Game)
	}
	play := strings.Replace(strings.TrimRight(relay, "/"), "http", "ws", 1) + "/v1/play/" + online
	guest, err := client.Dial(ctx, play)
	if err != nil {
		t.Fatal(err)
	}
	defer guest.Close()
	login, err := guest.Login(ctx, "Guest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guest.Create(ctx); err == nil || !strings.Contains(err.Error(), "HOST_ONLY") {
		t.Fatalf("a guest started a game on the host's computer: %v", err)
	}
	joined, err := guest.Join(ctx, online)
	if err != nil {
		t.Fatal(err)
	}
	if joined.Game.Code != shared.Game.Code || len(joined.Game.Players) != 2 {
		t.Fatalf("join: %+v", joined.Game)
	}
	if _, err := host.Command(ctx, "say hello over the relay"); err != nil {
		t.Fatal(err)
	}
	heard := func() bool {
		for _, e := range guest.Events() {
			if strings.Contains(e.Text, "hello over the relay") {
				return true
			}
		}
		return false
	}
	for !heard() {
		if ctx.Err() != nil {
			t.Fatal("the guest never heard the host")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A dropped guest comes back through a new pipe and keeps their seat.
	guest.Close()
	again, err := client.Dial(ctx, play)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	resumed, err := again.Resume(ctx, login.Token)
	if err != nil || resumed.Game == nil {
		t.Fatalf("resume through the relay: %v %+v", err, resumed)
	}
	// Closing the server takes the game offline.
	server.Close()
	select {
	case <-again.Done():
	case <-ctx.Done():
		t.Fatal("the guest stayed connected after the host closed")
	}
}
