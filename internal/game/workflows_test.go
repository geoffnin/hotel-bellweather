package game

import (
	"testing"
)

// call sends the elevator a call to a dock, as a button would.
func call(s *State, dock string) {
	s.send(roomID("elevator"), event{name: "call", args: map[string]string{"dock": dock}}, 0)
}

// A wait ends the step, not the run: the resume comes back through the
// timer queue and the run carries on from the step after the wait. While
// it waits the run is under way, so a dropping workflow ignores more
// events, and a game copied mid-run carries on the same way.
func TestWorkflowWaitResumesAndDrops(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	call(s, "shaft-g")
	if _, ok := s.runs[roomID("elevator")]; !ok || s.parent(roomID("elevator")) != (entity{}) {
		t.Fatal("the car leaves and the run waits")
	}
	call(s, "shaft-1")
	copied := s.Clone()
	wait(s, 4000)
	if got := s.parent(roomID("elevator")); got != dockID("shaft-g") {
		t.Fatalf("the car stops at G, ignoring the second call: %v", got)
	}
	if len(s.runs) != 0 || len(s.pending) != 0 {
		t.Fatalf("the run is over: %v, %v", s.runs, s.pending)
	}
	if _, ok := copied.runs[roomID("elevator")]; !ok {
		t.Fatal("the copy still has its own run under way")
	}
	wait(copied, 4000)
	if got := copied.parent(roomID("elevator")); got != dockID("shaft-g") {
		t.Fatalf("the copy plays out the same: %v", got)
	}
}

// A queueing workflow takes events that arrive mid-run in turn.
func TestWorkflowQueue(t *testing.T) {
	w := hotel(t)
	wf := w.Workflows["elevator"]
	wf.Queue = true
	w.Workflows["elevator"] = wf
	s := newGame(t, Compile(w), "a")
	call(s, "shaft-g")
	call(s, "shaft-1")
	wait(s, 4000)
	if got := s.parent(roomID("elevator")); got != (entity{}) {
		t.Fatalf("after G, the car sets off for 1 at once: %v", got)
	}
	wait(s, 4000)
	if got := s.parent(roomID("elevator")); got != dockID("shaft-1") {
		t.Fatalf("the car answers the queued call: %v", got)
	}
}
