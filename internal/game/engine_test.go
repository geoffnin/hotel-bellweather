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
func newGame(t *testing.T, d *Definitions, id string) *State {
	t.Helper()
	s, err := d.New("1234ABCD", id, "Alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func party(t *testing.T) *State {
	t.Helper()
	w := testWorld(t)
	s := newGame(t, Compile(w), "a")
	for _, id := range []string{"b", "c", "d"} {
		if err := s.Add(id, id); err != nil {
			t.Fatal(err)
		}
	}
	return s
}
func apply(t *testing.T, s *State, id, text string, now int64) []Delivery {
	t.Helper()
	out, err := s.Apply(id, text, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func moveTo(t *testing.T, s *State, e, parent entity) {
	t.Helper()
	if err := s.move(e, parent); err != nil {
		t.Fatal(err)
	}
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
	s := party(t)
	for i, e := range s.seatOrder {
		if s.players[e].seat != Seats[i] {
			t.Fatal("seat order")
		}
	}
	hasCode(t, s.Add("e", "extra"), "FULL")
	_, err := s.Apply("b", "start", 0, nil)
	hasCode(t, err, "HOST_ONLY")
	apply(t, s, "a", "start", 0)
	hasCode(t, s.Add("e", "extra"), "DEPARTED")
	for _, e := range s.seatOrder {
		if s.parent(e) != roomID("atrium") {
			t.Fatal("arrival")
		}
	}
}
func TestSpeechScope(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	moveTo(t, s, playerID("b"), roomID("gallery"))
	moveTo(t, s, playerID("c"), roomID("quiet"))
	moveTo(t, s, playerID("d"), roomID("tower"))
	if got := s.speechRecipients(playerID("a"), false); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatal(got)
	}
	if got := s.speechRecipients(playerID("a"), true); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatal(got)
	}
	moveTo(t, s, playerID("d"), roomID("atrium"))
	if got := s.speechRecipients(playerID("a"), true); !reflect.DeepEqual(got, []string{"a", "b", "d"}) {
		t.Fatal(got)
	}
	moveTo(t, s, playerID("a"), roomID("gallery"))
	moveTo(t, s, playerID("b"), roomID("annex"))
	if len(s.speechRecipients(playerID("a"), true)) != 2 {
		t.Fatal("hidden exit transmitted sound")
	}
	s.Flags["annex-open"] = true
	if len(s.speechRecipients(playerID("a"), true)) != 3 {
		t.Fatal("revealed exit blocked sound")
	}
}
func TestSpeakerSeesOwnSpeechOnlyAsCommandReply(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	moveTo(t, s, playerID("c"), roomID("quiet"))
	moveTo(t, s, playerID("d"), roomID("tower"))
	// b is in the room with a; c and d are out of earshot.
	out := apply(t, s, "a", "say hello there", 0)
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
	moveTo(t, s, playerID("b"), roomID("tower"))
	for _, d := range apply(t, s, "a", "say anyone?", 0) {
		if d.Message.Stream == "world" && d.Message.Kind == "speech" {
			t.Fatalf("world speech with no listeners: %+v", d)
		}
	}
}
func TestClockBoundariesAndPause(t *testing.T) {
	s := party(t)
	if out, _ := s.Advance(ChimeMS); len(out) != 0 {
		t.Fatal("car chimed")
	}
	apply(t, s, "a", "start", ChimeMS)
	if out, _ := s.Advance(2*ChimeMS - 1); len(out) != 0 {
		t.Fatal("early chime")
	}
	for _, now := range []int64{2 * ChimeMS, 3 * ChimeMS} {
		if out, _ := s.Advance(now); len(out) != 4 {
			t.Fatal("missing chime")
		}
		if out, _ := s.Advance(now); len(out) != 0 {
			t.Fatal("duplicate chime")
		}
	}
	if len(s.Flags) != 0 || !s.started {
		t.Fatal("clock changed gameplay")
	}
	empty := 3 * ChimeMS
	s.EmptySince = &empty
	s.Advance(20 * ChimeMS)
	if !s.Paused || s.ElapsedMS != 2*ChimeMS+GraceMS {
		t.Fatalf("pause: %+v", s)
	}
	s.Advance(30 * ChimeMS)
	if s.ElapsedMS != 2*ChimeMS+GraceMS {
		t.Fatal("paused time advanced")
	}
}
func TestEventAndObservationRouting(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	apply(t, s, "b", "north", 0)
	_, err := s.Apply("b", "east", 0, nil)
	hasCode(t, err, "NO_EXIT")
	out := apply(t, s, "a", "use switch", 0)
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
	for _, d := range apply(t, s, "a", "use switch", 0) {
		if d.Message.Kind == "effect" {
			t.Fatal("repeated event")
		}
	}
	apply(t, s, "b", "east", 0)
	if s.parent(playerID("b")) != roomID("annex") {
		t.Fatal("exit did not open")
	}
}

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.UnixMilli(0) }
func TestSessionSerializesCompetingCommands(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	actor := NewSession(s, fixedClock{}, func([]Delivery) {})
	defer actor.Stop()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := actor.Do(context.Background(), func(candidate *State, now int64) (any, []Delivery, error) {
				out, err := candidate.Apply(id, "take coin", now, nil)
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
	s := party(t)
	apply(t, s, "a", "start", 0)
	delivered := 0
	// Panes are left out: the first successful operation sends each player
	// their map and room.
	actor := NewSession(s, fixedClock{}, func(out []Delivery) {
		for _, d := range out {
			if d.Message.Pane == nil {
				delivered++
			}
		}
	})
	defer actor.Stop()
	rejected := errors.New("rejected after applying")
	_, err := actor.Do(context.Background(), func(candidate *State, now int64) (any, []Delivery, error) {
		out, err := candidate.Apply("a", "take coin", now, nil)
		if err != nil {
			return nil, nil, err // t.Fatal can't run on the session's goroutine.
		}
		return nil, out, rejected
	})
	if !errors.Is(err, rejected) {
		t.Fatalf("want the operation's error, got %v", err)
	}
	value, err := actor.Do(context.Background(), func(candidate *State, _ int64) (any, []Delivery, error) {
		return candidate.parent(itemID("coin")), nil, nil
	})
	if err != nil || value != roomID("atrium") || delivered != 0 {
		t.Fatalf("state leaked: %v %v %d", value, err, delivered)
	}
}
func TestExactItemIDWinsOverDisplayName(t *testing.T) {
	w := testWorld(t)
	w.Items["a-key"] = world.Item{Name: "key", Room: w.StartingRoom, Description: "A plain key.", Takeable: true}
	w.Items["key"] = world.Item{Name: "Brass key", Room: w.StartingRoom, Description: "A brass key.", Takeable: true}
	s := newGame(t, Compile(w), "a")
	apply(t, s, "a", "take a-key", 0)
	apply(t, s, "a", "take key", 0)
	if s.parent(itemID("a-key")) != playerID("a") || s.parent(itemID("key")) != playerID("a") {
		t.Fatalf("both keys should be held: %v %v", s.parent(itemID("a-key")), s.parent(itemID("key")))
	}
	apply(t, s, "a", "drop key", 0)
	if s.parent(itemID("key")) != roomID(w.StartingRoom) || s.parent(itemID("a-key")) != playerID("a") {
		t.Fatal("drop by ID should drop the item with that ID")
	}
}

func TestExamineNPC(t *testing.T) {
	w := testWorld(t)
	keeper := w.NPCs["keeper"]
	keeper.Room, keeper.Description = w.StartingRoom, "A keeper in a long coat."
	w.NPCs["keeper"] = keeper
	s := newGame(t, Compile(w), "a")
	for _, input := range []string{"examine keeper", "x test keeper"} {
		out := apply(t, s, "a", input, 0)
		if len(out) != 1 || out[0].Message.Text != "A keeper in a long coat." {
			t.Fatalf("%s: %+v", input, out)
		}
	}
	keeper.Description = ""
	w.NPCs["keeper"] = keeper
	s = newGame(t, Compile(w), "a")
	_, err := s.Apply("a", "examine keeper", 0, nil)
	hasCode(t, err, "NO_ITEM")
}
