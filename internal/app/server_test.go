package app

import (
	"context"
	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"hotel-bellweather/tests/client"
	"path/filepath"
	"testing"
	"time"
)

func TestDialogueTurnsAreLogged(t *testing.T) {
	dir := t.TempDir()
	server, err := Start(Config{WorldDirectory: "../../worlds/hotel", Address: "127.0.0.1:0", DisableTicker: true, TelemetryDir: dir})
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
