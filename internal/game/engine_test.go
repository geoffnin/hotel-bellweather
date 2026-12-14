package game

import (
	"context"
	"errors"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"reflect"
	"sync"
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
func TestSpeakerSeesOwnSpeechOnlyAsCommandReply(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	s.Players[2].Room = "quiet"
	s.Players[3].Room = "tower"
	// b is in the room with a; c and d are out of earshot.
	out := apply(t, w, s, "a", "say hello there", 0)
	var world, echo []Delivery
	for _, d := range out {
		if d.Message.Kind != "speech" {
			continue
		}
		if d.Message.Stream == "world" {
			world = append(world, d)
		} else {
			echo = append(echo, d)
		}
	}
	if len(echo) != 1 || !reflect.DeepEqual(echo[0].Recipients, []string{"a"}) || echo[0].Message.Stream != "command" || echo[0].Message.Text != "You say: hello there" {
		t.Fatalf("echo %+v", echo)
	}
	if len(world) != 1 || !reflect.DeepEqual(world[0].Recipients, []string{"b"}) || world[0].Message.Text != "Alice says: hello there" {
		t.Fatalf("world %+v", world)
	}
	// Alone in the room: the echo still comes back, and no world event is sent.
	s.Players[1].Room = "tower"
	for _, d := range apply(t, w, s, "a", "say anyone?", 0) {
		if d.Message.Stream == "world" && d.Message.Kind == "speech" {
			t.Fatalf("world speech with no listeners: %+v", d)
		}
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
	actor := NewSession(w, s, fixedClock{}, func([]Delivery) {})
	defer actor.Stop()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := actor.Do(context.Background(), func(candidate *State, now int64) (any, []Delivery, error) {
				out, _, err := Apply(w, candidate, id, "take coin", now)
				return nil, out, err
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
func TestFailedOperationDoesNotPublishOrMutate(t *testing.T) {
	w, s := party(t)
	apply(t, w, s, "a", "start", 0)
	delivered := 0
	actor := NewSession(w, s, fixedClock{}, func(out []Delivery) { delivered += len(out) })
	defer actor.Stop()
	rejected := errors.New("rejected after applying")
	_, err := actor.Do(context.Background(), func(candidate *State, now int64) (any, []Delivery, error) {
		out, _, err := Apply(w, candidate, "a", "take coin", now)
		if err != nil {
			return nil, nil, err // t.Fatal can't run on the session's goroutine.
		}
		return nil, out, rejected
	})
	if !errors.Is(err, rejected) {
		t.Fatalf("want the operation's error, got %v", err)
	}
	value, err := actor.Do(context.Background(), func(candidate *State, _ int64) (any, []Delivery, error) {
		return candidate.Locations["coin"], nil, nil
	})
	if err != nil || value != "atrium" || delivered != 0 {
		t.Fatalf("state leaked: %v %v %d", value, err, delivered)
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
