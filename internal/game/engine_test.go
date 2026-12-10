package game

import (
	"context"
	"errors"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testWorld(t *testing.T) *world.World {
	t.Helper()
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	return w
}
func party(t *testing.T) (*world.World, *State) {
	t.Helper()
	w := testWorld(t)
	s := New("1234ABCD", w, "a", "Alice", 0)
	for _, id := range []string{"b", "c", "d"} {
		if err := s.Add(id, id); err != nil {
			t.Fatal(err)
		}
	}
	return w, s
}
func apply(t *testing.T, w *world.World, s *State, id, text string, now int64) []Delivery {
	t.Helper()
	out, _, err := Apply(w, s, id, text, now)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func hasCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *protocol.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}
func TestParser(t *testing.T) {
	for _, tc := range []struct{ input, verb, arg string }{{"  SAY  Are You There?  ", "say", "Are You There?"}, {"N", "go", "north"}, {"x instrument case", "examine", "instrument case"}, {"", "", ""}} {
		verb, arg := Parse(tc.input)
		if verb != tc.verb || arg != tc.arg {
			t.Fatalf("%q: %q %q", tc.input, verb, arg)
		}
	}
}
func TestAdmissionAndAuthority(t *testing.T) {
	w, s := party(t)
	for i, p := range s.Players {
		if p.Seat != Seats[i] {
			t.Fatal("seat order")
		}
	}
	hasCode(t, s.Add("e", "extra"), "FULL")
	_, _, err := Apply(w, s, "b", "start", 0)
	hasCode(t, err, "HOST_ONLY")
	apply(t, w, s, "a", "start", 0)
	hasCode(t, s.Add("e", "extra"), "DEPARTED")
	for _, p := range s.Players {
		if p.Room != "atrium" {
			t.Fatal("arrival")
		}
	}
}
func TestSpeechScope(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	s.Players[1].Room = "gallery"
	s.Players[2].Room = "quiet"
	s.Players[3].Room = "tower"
	if got := SpeechRecipients(w, s, &s.Players[0], false); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatal(got)
	}
	if got := SpeechRecipients(w, s, &s.Players[0], true); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatal(got)
	}
	s.Players[3].Room = "atrium"
	if got := SpeechRecipients(w, s, &s.Players[0], true); !reflect.DeepEqual(got, []string{"a", "b", "d"}) {
		t.Fatal(got)
	}
	s.Players[0].Room = "gallery"
	s.Players[1].Room = "annex"
	if len(SpeechRecipients(w, s, &s.Players[0], true)) != 2 {
		t.Fatal("hidden exit transmitted sound")
	}
	s.Flags["annex-open"] = true
	if len(SpeechRecipients(w, s, &s.Players[0], true)) != 3 {
		t.Fatal("revealed exit blocked sound")
	}
}
func TestClockBoundariesAndPause(t *testing.T) {
	w, s := party(t)
	if out, _ := Advance(w, s, ChimeMS); len(out) != 0 {
		t.Fatal("car chimed")
	}
	apply(t, w, s, "a", "start", ChimeMS)
	if out, _ := Advance(w, s, 2*ChimeMS-1); len(out) != 0 {
		t.Fatal("early chime")
	}
	for _, now := range []int64{2 * ChimeMS, 3 * ChimeMS} {
		if out, _ := Advance(w, s, now); len(out) != 4 {
			t.Fatal("missing chime")
		}
		if out, _ := Advance(w, s, now); len(out) != 0 {
			t.Fatal("duplicate chime")
		}
	}
	if len(s.Flags) != 0 || s.Phase != "hotel" {
		t.Fatal("clock changed gameplay")
	}
	empty := 3 * ChimeMS
	s.EmptySince = &empty
	Advance(w, s, 20*ChimeMS)
	if !s.Paused || s.ElapsedMS != 2*ChimeMS+GraceMS {
		t.Fatalf("pause: %+v", s)
	}
	Advance(w, s, 30*ChimeMS)
	if s.ElapsedMS != 2*ChimeMS+GraceMS {
		t.Fatal("paused time advanced")
	}
}
func TestEventAndObservationRouting(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	apply(t, w, s, "b", "north", 0)
	_, _, err := Apply(w, s, "b", "east", 0)
	hasCode(t, err, "NO_EXIT")
	out := apply(t, w, s, "a", "use switch", 0)
	found := false
	for _, d := range out {
		if d.Message.Kind == "effect" {
			found = true
			if !reflect.DeepEqual(d.Recipients, []string{"b"}) {
				t.Fatal(d.Recipients)
			}
		}
	}
	if !found {
		t.Fatal("missing effect")
	}
	for _, d := range apply(t, w, s, "a", "use switch", 0) {
		if d.Message.Kind == "effect" {
			t.Fatal("repeated event")
		}
	}
	apply(t, w, s, "b", "east", 0)
	if s.Players[1].Room != "annex" {
		t.Fatal("exit did not open")
	}
}

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.UnixMilli(0) }
func TestSessionSerializesCompetingCommands(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	actor := NewSession(w, s, fixedClock{}, func(*State) error { return nil }, func([]Delivery) {})
	defer actor.Stop()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := actor.Do(context.Background(), func(candidate *State, now int64) (any, []Delivery, bool, error) {
				out, changed, err := Apply(w, candidate, id, "take coin", now)
				return nil, out, changed, err
			})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			hasCode(t, err, "NO_ITEM")
		}
	}
	if successes != 1 {
		t.Fatalf("%d winners", successes)
	}
}
func TestFailedSaveDoesNotPublishOrMutate(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	delivered := 0
	saves := 0
	actor := NewSession(w, s, fixedClock{}, func(*State) error { saves++; return errors.New("disk full") }, func(out []Delivery) { delivered += len(out) })
	defer actor.Stop()
	_, err := actor.DoAndSave(context.Background(), func(candidate *State, now int64) (any, []Delivery, bool, error) {
		out, changed, err := Apply(w, candidate, "a", "take coin", now)
		return nil, out, changed, err
	})
	if err == nil {
		t.Fatal("save succeeded")
	}
	value, err := actor.Do(context.Background(), func(candidate *State, _ int64) (any, []Delivery, bool, error) {
		return candidate.Locations["coin"], nil, false, nil
	})
	if err != nil || value != "atrium" || delivered != 0 || saves != 1 {
		t.Fatalf("state leaked: %v %v %d %d", value, err, delivered, saves)
	}
}
func TestExactItemIDWinsOverDisplayName(t *testing.T) {
	w := testWorld(t)
	w.Items["a-key"] = world.Item{Name: "key", Room: "car", Description: "A plain key.", Takeable: true}
	w.Items["key"] = world.Item{Name: "Brass key", Room: "car", Description: "A brass key.", Takeable: true}
	s := New("1234ABCD", w, "a", "Alice", 0)
	apply(t, w, s, "a", "take a-key", 0)
	apply(t, w, s, "a", "take key", 0)
	if s.Locations["a-key"] != "player:a" || s.Locations["key"] != "player:a" {
		t.Fatalf("both keys should be held: %v %v", s.Locations["a-key"], s.Locations["key"])
	}
	apply(t, w, s, "a", "drop key", 0)
	if s.Locations["key"] != "car" || s.Locations["a-key"] != "player:a" {
		t.Fatal("drop by ID should drop the item with that ID")
	}
}

type stepClock struct{ ms atomic.Int64 }

func (c *stepClock) Now() time.Time { return time.UnixMilli(c.ms.Load()) }
func TestSessionBatchesSaves(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	clock := &stepClock{}
	saved := []*State{}
	actor := NewSession(w, s, clock, func(s *State) error { saved = append(saved, s.Clone()); return nil }, func([]Delivery) {})
	defer actor.Stop()
	move := func(text string) Operation {
		return func(candidate *State, now int64) (any, []Delivery, bool, error) {
			out, changed, err := Apply(w, candidate, "a", text, now)
			return nil, out, changed, err
		}
	}
	idle := func(*State, int64) (any, []Delivery, bool, error) { return nil, nil, false, nil }
	ctx := context.Background()
	mustDo := func(f func(context.Context, Operation) (any, error), op Operation, saves int) {
		t.Helper()
		if _, err := f(ctx, op); err != nil {
			t.Fatal(err)
		}
		if len(saved) != saves {
			t.Fatalf("%d saves, want %d", len(saved), saves)
		}
	}
	mustDo(actor.Do, move("take coin"), 0)
	mustDo(actor.DoAndCheckpoint, idle, 0) // Changed, but not due yet.
	clock.ms.Store(SaveMS)
	mustDo(actor.DoAndCheckpoint, idle, 1)
	if saved[0].Locations["coin"] != "player:a" {
		t.Fatal("checkpoint missed the batched move")
	}
	clock.ms.Store(3 * SaveMS)
	mustDo(actor.DoAndCheckpoint, idle, 1) // Due, but nothing changed.
	mustDo(actor.DoAndSave, idle, 1)
	mustDo(actor.Do, move("drop coin"), 1)
	mustDo(actor.DoAndSave, idle, 2)
	if saved[1].Locations["coin"] == "player:a" {
		t.Fatal("save-now missed the batched move")
	}
}
