package game

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"hotel-bellweather/internal/world"
)

// call presses the call button outside a dock.
func call(s *State, dock string) {
	buttons := map[string]string{"shaft-b": "exchange-call", "shaft-g": "button", "shaft-1": "landing-call"}
	s.press(entity(buttons[dock]), "")
}

// A wait ends the step, not the run: the resume comes back through the
// timer queue and the run carries on from the step after the wait. While
// it waits the run is under way, so a dropping behaviour ignores more
// events, and a game copied mid-run carries on the same way.
func TestBehaviourWaitResumesAndDrops(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	call(s, "shaft-g")
	if _, ok := s.runs[entity("elevator")]; !ok || s.parent(entity("elevator")) != (entity("")) {
		t.Fatal("the car leaves and the run waits")
	}
	call(s, "shaft-1")
	copied := s.Clone()
	wait(s, 4000)
	if got := s.parent(entity("elevator")); got != entity("shaft-g") {
		t.Fatalf("the car stops at G, ignoring the second call: %v", got)
	}
	if len(s.runs) != 0 || len(s.pending) != 0 {
		t.Fatalf("the run is over: %v, %v", s.runs, s.pending)
	}
	if _, ok := copied.runs[entity("elevator")]; !ok {
		t.Fatal("the copy still has its own run under way")
	}
	wait(copied, 4000)
	if got := copied.parent(entity("elevator")); got != entity("shaft-g") {
		t.Fatalf("the copy plays out the same: %v", got)
	}
}

// A queueing behaviour takes events that arrive mid-run in turn.
func TestBehaviourQueue(t *testing.T) {
	w := hotel(t)
	wf := w.Behaviours["elevator"]
	wf.Queue = true
	w.Behaviours["elevator"] = wf
	s := newGame(t, Compile(w), "a")
	call(s, "shaft-g")
	call(s, "shaft-1")
	wait(s, 4000)
	if got := s.parent(entity("elevator")); got != (entity("")) {
		t.Fatalf("after G, the car sets off for 1 at once: %v", got)
	}
	wait(s, 4000)
	if got := s.parent(entity("elevator")); got != entity("shaft-1") {
		t.Fatalf("the car answers the queued call: %v", got)
	}
}

// Flow nodes: a parallel's branches run side by side and it ends when the
// slowest does; a for each in turn goes over what a query finds, with a
// gap between entities.
func TestBehaviourFlowAndQueries(t *testing.T) {
	w := hotel(t)
	west := world.Query{With: []string{"exit"}, Where: []world.Match{{Component: "exit", Field: "direction", Equals: "west"}}, Select: "exit.from"}
	say := func(text string, to *world.Target) *world.Step {
		return &world.Step{Kind: world.StepSay, Text: text, Target: to}
	}
	w.Behaviours["hallway"] = world.Behaviour{Handlers: []world.Handler{{Event: "announce", Run: &world.Step{Kind: world.StepSequence, Steps: []*world.Step{
		{Kind: world.StepParallel, Steps: []*world.Step{
			say("Now.", nil),
			{Kind: world.StepSequence, Steps: []*world.Step{{Kind: world.StepWait, WaitMS: 1000}, say("Later.", nil)}},
		}},
		{Kind: world.StepForEach, Target: &world.Target{Query: "west-rooms"}, As: "r", InTurn: true, GapMS: 500, Each: say("Ding.", &world.Target{Arg: "r"})},
	}}}}, Queries: map[string]world.Query{"west-rooms": west}}
	s := newGame(t, Compile(w), "a")
	moveTo(t, s, playerID("a"), entity("hallway"))
	rooms := w.Find(west, nil)
	if len(rooms) < 2 || !slices.Contains(rooms, "hallway") {
		t.Fatalf("west-rooms = %v", rooms)
	}
	if got := heard(s.send(entity("hallway"), envelope{event: event{name: "announce"}}), "a"); got != "Now." {
		t.Fatalf("at once: %q", got)
	}
	if got := heard(wait(s, 999), "a"); got != "" {
		t.Fatalf("the parallel waits for its slowest branch: %q", got)
	}
	got := heard(wait(s, 1), "a")
	if !strings.HasPrefix(got, "Later.") {
		t.Fatalf("then the for each starts: %q", got)
	}
	wait(s, 500*int64(len(rooms)))
	if len(s.runs) != 0 || len(s.pending) != 0 {
		t.Fatalf("the run ends after the last room: %v", s.runs)
	}
}

// A long queue drains in full: queued events whose runs end at once don't
// use up the budget for nested sends, and past maxDrain the rest carry
// on from the timer queue.
func TestBehaviourQueueDrainsInFull(t *testing.T) {
	w := hotel(t)
	s := newGame(t, Compile(w), "a")
	room := s.parent(playerID("a")).clientID()
	wf := w.Behaviours["elevator"]
	wf.Queue = true
	wf.Handlers = append(slices.Clone(wf.Handlers), world.Handler{Event: "ping", Run: &world.Step{
		Kind: world.StepSay, Text: "Ping.", Target: &world.Target{Entity: room},
	}})
	w.Behaviours["elevator"] = wf
	s = newGame(t, Compile(w), "a")
	call(s, "shaft-g")
	const pings = maxDrain + maxDepth
	for range pings {
		s.send(entity("elevator"), envelope{event: event{name: "ping"}})
	}
	heard := 0
	for _, d := range append(wait(s, 4000), wait(s, 1)...) {
		if strings.Contains(d.Message.Text, "Ping.") {
			heard++
		}
	}
	if heard != pings || len(s.queued) != 0 {
		t.Fatalf("heard %d of %d pings, %d left queued", heard, pings, len(s.queued))
	}
}

// An operation that fails is thrown away with the copy it ran on: here
// it takes the run through a ride and into the queued call, and the next
// operation still finds the first ride under way and the call queued:
// after G the car sets off for 1 at once, and gets there.
func TestFailedOperationKeepsRuns(t *testing.T) {
	w := hotel(t)
	wf := w.Behaviours["elevator"]
	wf.Queue = true
	w.Behaviours["elevator"] = wf
	s := newGame(t, Compile(w), "a")
	call(s, "shaft-g")
	call(s, "shaft-1")
	actor := NewSession(s, fixedClock{}, func([]Delivery) {})
	defer actor.Stop()
	rejected := errors.New("rejected after a ride")
	if _, err := actor.Do(context.Background(), func(candidate *State, _ int64) (any, []Delivery, error) {
		wait(candidate, 4000)
		call(candidate, "shaft-b")
		return nil, nil, rejected
	}); !errors.Is(err, rejected) {
		t.Fatalf("want the operation's error, got %v", err)
	}
	type result struct {
		running bool
		queued  int
		at      entity
	}
	look := func(candidate *State) result {
		_, running := candidate.runs[entity("elevator")]
		return result{running, len(candidate.queued[entity("elevator")]), candidate.parent(entity("elevator"))}
	}
	value, err := actor.Do(context.Background(), func(candidate *State, _ int64) (any, []Delivery, error) {
		got := []result{look(candidate)}
		wait(candidate, 4000)
		got = append(got, look(candidate))
		wait(candidate, 4000)
		return append(got, look(candidate)), nil, nil
	})
	got, _ := value.([]result)
	want := []result{{running: true, queued: 1}, {running: true}, {at: entity("shaft-1")}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v (%v)", got, want, err)
	}
}

// Two queueing behaviours that keep messaging each other don't hang the
// game: each poll takes at most maxDrain of the queued events.
func TestBehaviourQueuesFeedingEachOther(t *testing.T) {
	w := hotel(t)
	wf := w.Behaviours["elevator"]
	wf.Queue = true
	wf.Handlers = append(slices.Clone(wf.Handlers), world.Handler{Event: "ping", Run: &world.Step{
		Kind: world.StepSend, Event: "pong", Target: &world.Target{Entity: "hallway-west"},
	}})
	w.Behaviours["elevator"] = wf
	grille := w.Behaviours["hallway-west"]
	grille.Handlers = append(slices.Clone(grille.Handlers), world.Handler{Event: "pong", Run: &world.Step{
		Kind: world.StepSend, Event: "ping", Target: &world.Target{Entity: "elevator"},
	}})
	w.Behaviours["hallway-west"] = grille
	s := newGame(t, Compile(w), "a")
	call(s, "shaft-g")
	s.send(entity("elevator"), envelope{event: event{name: "ping"}})
	wait(s, 4000)
	wait(s, 1)
	if len(s.queued[entity("elevator")]) != 1 || len(s.pending) != 1 {
		t.Fatalf("the ping goes on, one poll at a time: %v queued, %v pending", s.queued, s.pending)
	}
}

// A wait worked out as zero still moves time on, so two behaviours that
// wait zero and message each other step through time instead of looping
// at one instant.
func TestZeroWaitsMoveTimeOn(t *testing.T) {
	w := hotel(t)
	pinger := func(to, event string) world.Behaviour {
		return world.Behaviour{Queue: true, Handlers: []world.Handler{{Event: event, Run: &world.Step{Kind: world.StepSequence, Steps: []*world.Step{
			{Kind: world.StepLet, As: "z", Let: world.LetProduct, A: "0", B: "5"},
			{Kind: world.StepWait, Wait: "$z"},
			{Kind: world.StepSend, Target: &world.Target{Entity: to}, Event: "ping"},
		}}}}}
	}
	w.Behaviours["hallway"] = pinger("lounge", "ping")
	w.Behaviours["lounge"] = pinger("hallway", "ping")
	s := newGame(t, Compile(w), "a")
	s.send(entity("hallway"), envelope{event: event{name: "ping"}})
	start := s.LastTime
	s.Advance(start + 50)
	if len(s.pending) == 0 || s.pending[0].at <= start+50 {
		t.Fatalf("the next resume is later than now: %+v", s.pending)
	}
	for _, v := range []string{"0", "-5", "nope", "1e300"} {
		if got := waitMS(v); got < 1 || got > world.MaxWaitMS {
			t.Fatalf("waitMS(%q) = %d", v, got)
		}
	}
}

// An ask that would queue behind a run waiting, however indirectly, on
// the asker is refused instead of waiting for ever; other queued asks
// still wait their turn.
func TestCircularAskIsRefused(t *testing.T) {
	w := hotel(t)
	w.Behaviours["hallway"] = world.Behaviour{Queue: true, Handlers: []world.Handler{
		{Event: "go", Run: &world.Step{Kind: world.StepAsk, Target: &world.Target{Entity: "lounge"}, Event: "ping"}},
		{Event: "back", Run: &world.Step{Kind: world.StepDone}},
	}}
	w.Behaviours["lounge"] = world.Behaviour{Queue: true, Handlers: []world.Handler{
		{Event: "ping", Run: &world.Step{Kind: world.StepSequence, Steps: []*world.Step{
			{Kind: world.StepAsk, Target: &world.Target{Entity: "hallway"}, Event: "back",
				Refused: &world.Step{Kind: world.StepSet, Key: "refused"}},
			{Kind: world.StepDone},
		}}},
	}}
	s := newGame(t, Compile(w), "a")
	s.send(entity("hallway"), envelope{event: event{name: "go"}})
	if len(s.runs) != 0 || len(s.queued) != 0 {
		t.Fatalf("nothing is left waiting: runs %v, queued %v", s.runs, s.queued)
	}
	if !s.states[property{entity("lounge"), "refused"}] {
		t.Fatal("the circular ask was refused")
	}
}

// Where gives a fixed room's floor and a moving room's dock; level reads a
// floor id as well as anything on a floor, and a docked car is on its
// dock's floor, and on none between docks.
func TestWhereAndLevel(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	let := func(kind, value string) string {
		step := &world.Step{Kind: world.StepLet, Let: kind, A: value}
		if kind == world.LetWhere {
			step.Target = &world.Target{Entity: value}
		}
		return s.let(entity("elevator"), step, nil)
	}
	if got := let(world.LetWhere, "hallway"); got != "ground" {
		t.Fatalf("where is the hallway: %q", got)
	}
	if got := let(world.LetWhere, "shaft-g"); got != "ground" {
		t.Fatalf("where is shaft-g: %q", got)
	}
	ground := let(world.LetLevel, "ground")
	if ground == "" || let(world.LetLevel, "hallway") != ground {
		t.Fatalf("level of ground %q, of the hallway %q", ground, let(world.LetLevel, "hallway"))
	}
	call(s, "shaft-g")
	if got := let(world.LetLevel, "elevator"); got != "" {
		t.Fatalf("between docks the car is on no floor: %q", got)
	}
	wait(s, 4000)
	if got := let(world.LetLevel, "elevator"); got != ground {
		t.Fatalf("docked at G, the car is on ground (%s): %q", ground, got)
	}
	if got := let(world.LetLevel, "b-button"); got != ground {
		t.Fatalf("a button in the car is on its floor: %q", got)
	}
}

// A press that waits in a queue reaches the handlers that heard it when
// it was pressed, even if the button has moved by the time it runs.
func TestQueuedPressKeepsWhoHeardIt(t *testing.T) {
	w := hotel(t)
	wf := w.Behaviours["elevator"]
	wf.Queue = true
	wf.Queries = maps.Clone(wf.Queries)
	q := wf.Queries["elevator-buttons"]
	q.Where = []world.Match{{Component: "location", Field: "in", Equals: "elevator"}}
	wf.Queries["elevator-buttons"] = q
	w.Behaviours["elevator"] = wf
	s := newGame(t, Compile(w), "a")
	s.press(entity("g-button"), "")
	s.press(entity("first-button"), "")
	if len(s.queued[entity("elevator")]) != 1 {
		t.Fatal("the car button's press waits behind the ride")
	}
	moveTo(t, s, entity("first-button"), entity("hallway"))
	moveTo(t, s, playerID("a"), entity("elevator"))
	got := heard(wait(s, 4000), "a")
	if !strings.Contains(got, "the car starts to move") {
		t.Fatalf("the queued press still runs: %q", got)
	}
}
