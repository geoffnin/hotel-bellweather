package game

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hotel-bellweather/internal/protocol"
)

func TestCoreWorldPlaysThroughTheSession(t *testing.T) {
	if !IsCoreWorld("../../worlds/playground") || IsCoreWorld("../../worlds/hotel") {
		t.Fatal("IsCoreWorld can't tell the playground from the hotel")
	}
	d, _, err := CompileCore("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	if w := d.World(); w.ID != "playground" || w.Name != "The Bellweather Annex" {
		t.Fatalf("world %+v", w)
	}
	s, err := d.New("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	s.Arrival("ann", false)
	first := s.Refresh()
	if len(first) == 0 || first[0].Message.Stream != "command" || !strings.Contains(first[0].Message.Text, "side door") {
		t.Fatalf("arrival %+v", first)
	}
	panes := map[string]any{}
	for _, d := range first {
		panes[d.Message.Type] = d.Message.Pane
	}
	room, _ := panes["room"].(*protocol.RoomPane)
	if room == nil || room.Name != "The Lobby" || len(room.Exits) != 3 {
		t.Fatalf("room pane %+v", panes["room"])
	}
	m, _ := panes["map"].(*protocol.MapPane)
	if m == nil || m.Map != "floor-g" || m.Zone == nil || len(m.Zone.Floors) != 3 || m.Nodes["lobby"].State != "visited" || m.Nodes["corridor"].State != "remembered" {
		raw, _ := json.Marshal(panes["map"])
		t.Fatalf("map pane %s", raw)
	}
	if v, _ := panes["vocab"].(*protocol.VocabPane); v == nil || v.Verbs["ring"] == "" || v.Targets["bell"] != "item.usable" {
		t.Fatalf("vocab pane %+v", panes["vocab"])
	}
	if s.Refresh() != nil {
		t.Error("unchanged panes were sent again")
	}

	if _, err = s.Apply("ann", "north", 2000, nil); err != nil {
		t.Fatalf("north: %v", err)
	}
	after := s.Refresh()
	if len(after) == 0 || after[0].Message.Type != "event" {
		t.Fatalf("north told nothing before the panes: %+v", after)
	}
	raw, _ := json.Marshal(after)
	t.Logf("after north: %s", raw)
	if v := s.View("ann"); v.Room.ID != "corridor" || v.Phase != "playing" || v.Self.Name != "Ann" {
		t.Fatalf("view %+v", v)
	}
	if err := s.Add("bo", "Bo"); err != nil {
		t.Fatal(err)
	}
	s.Arrival("bo", true)
	if !slices.ContainsFunc(s.Refresh(), func(d Delivery) bool {
		return d.Recipients[0] == "bo" && strings.Contains(d.Message.Text, "side door")
	}) {
		t.Fatal("Bo arrived without a word")
	}
	out, _ := s.Apply("ann", "help", 3000, nil)
	if len(out) != 1 || out[0].Message.Kind != "help" {
		t.Fatalf("help %+v", out)
	}
}

// A failed operation's candidate state is thrown away; what the world's
// timers told meanwhile must still reach the players.
func TestFailedOperationKeepsTimerOutput(t *testing.T) {
	d, _, err := CompileCore("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	// The clock strikes 90 s into play; Ann is in the lobby, out of earshot,
	// so she goes up to the gallery first.
	for _, step := range []string{"north", "up"} {
		if _, err := s.Apply("ann", step, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	s.Refresh()
	failed := s.Clone()
	failed.Advance(90000)
	if err := failed.Add("ann", "Ann"); err == nil {
		t.Fatal("Ann joined twice")
	}
	s.Advance(90001)
	var told []string
	for _, d := range s.Refresh() {
		told = append(told, d.Message.Text)
	}
	if !slices.ContainsFunc(told, func(t string) bool { return strings.Contains(t, "strikes 12") }) {
		t.Fatalf("the strike was lost with the failed operation: %q", told)
	}
}

// An operation that applies a command and then fails is thrown away
// whole; what the game told before and during it reaches the players with
// the next operation that succeeds.
func TestSessionKeepsOutputOfAFailedOperation(t *testing.T) {
	d, _, err := CompileCore("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	var published []string
	var mu sync.Mutex
	session := NewSession(s, fixedClock{}, func(out []Delivery) {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range out {
			published = append(published, d.Message.Text)
		}
	})
	defer session.Stop()
	ctx := context.Background()
	if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
		out, _ := s.Apply("ann", "ring bell", now, nil)
		return nil, out, errors.New("refused after the command ran")
	}); err == nil {
		t.Fatal("the operation didn't fail")
	}
	if _, err := session.Do(ctx, func(*State, int64) (any, []Delivery, error) { return nil, nil, nil }); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "Ding.") }) {
		t.Fatalf("the bell's line was lost with the failed operation: %q", published)
	}
}

// stepClock is a clock a test moves by hand.
type stepClock struct{ ms atomic.Int64 }

func (c *stepClock) Now() time.Time { return time.UnixMilli(c.ms.Load()) }

// A join that seats and greets a player and then fails is thrown away
// whole: the player never arrives, and the timer output that came due
// meanwhile reaches the players with the next operation that succeeds.
func TestSessionKeepsTimerOutputOfAFailedArrival(t *testing.T) {
	d, _, err := CompileCore("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	// The clock strikes 90 s into play, heard only in the gallery.
	for _, step := range []string{"north", "up"} {
		if _, err := s.Apply("ann", step, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	s.Refresh()
	var published []string
	var mu sync.Mutex
	clock := &stepClock{}
	session := NewSession(s, clock, func(out []Delivery) {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range out {
			published = append(published, d.Message.Text)
		}
	})
	defer session.Stop()
	ctx := context.Background()
	clock.ms.Store(90001)
	if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
		if err := s.Add("bo", "Bo"); err != nil {
			return nil, nil, err
		}
		return nil, s.Arrival("bo", true), errors.New("refused after Bo arrived")
	}); err == nil {
		t.Fatal("the join didn't fail")
	}
	if _, err := session.Do(ctx, func(*State, int64) (any, []Delivery, error) { return nil, nil, nil }); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "strikes 12") }) {
		t.Fatalf("the strike was lost with the failed join: %q", published)
	}
	if slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "Bo") }) {
		t.Fatalf("the failed join was told: %q", published)
	}
}
