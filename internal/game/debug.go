package game

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
)

// Snapshot is a read-only picture of a game for the world editor's
// debugger. It copies what it shows, so it stays valid after the game
// moves on. Entity ids are as the world file names them; players are
// "player:<id>".
type Snapshot struct {
	// Now is the game clock in Unix milliseconds; ElapsedMS is play time.
	Now       int64  `json:"now"`
	ElapsedMS int64  `json:"elapsedMs"`
	Started   bool   `json:"started"`
	Ending    string `json:"ending,omitempty"`
	Won       bool   `json:"won,omitempty"`
	// Locations maps each placed entity to the entity it is in.
	Locations map[string]string `json:"locations"`
	Players   []SnapPlayer      `json:"players"`
	Flags     []string          `json:"flags"`
	// States are the entity states that hold, as "entity.state".
	States  []string            `json:"states"`
	Runs    []SnapRun           `json:"runs"`
	Queued  map[string][]string `json:"queued"`
	Timers  []SnapTimer         `json:"timers"`
	Rapport map[string]int      `json:"rapport"`
	// Machines maps each entity with a state machine to its state.
	Machines map[string]string `json:"machines"`
	// Next is when the clock next has something to do (a timer, a wait,
	// the opening's next line), or 0 if nothing is due.
	Next int64 `json:"next,omitempty"`
}

type SnapPlayer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

// SnapRun is a behaviour run under way: its owner and the steps its fibers
// are in, outermost first.
type SnapRun struct {
	Owner  string      `json:"owner"`
	Fibers []SnapFiber `json:"fibers"`
}

type SnapFiber struct {
	ID    int      `json:"id"`
	Steps []string `json:"steps"`
	// Waiting says what the fiber waits for: children, answers or a timer.
	Waiting string `json:"waiting,omitempty"`
}

// SnapTimer is something the clock will do: an action's later step, or a
// behaviour picking up after a wait.
type SnapTimer struct {
	At     int64  `json:"at"`
	Entity string `json:"entity"`
	What   string `json:"what"`
}

// Snapshot pictures the state. Call it where the state can't change
// meanwhile: inside an operation, or on a committed state.
func (s *State) Snapshot() Snapshot {
	if s.play != nil {
		// The debugger pictures the old engine's state only.
		return Snapshot{Now: s.LastTime, ElapsedMS: s.ElapsedMS, Started: true, Locations: map[string]string{}, Players: []SnapPlayer{},
			Flags: []string{}, States: []string{}, Runs: []SnapRun{}, Queued: map[string][]string{}, Timers: []SnapTimer{},
			Rapport: map[string]int{}, Machines: map[string]string{}}
	}
	out := Snapshot{
		Now: s.LastTime, ElapsedMS: s.ElapsedMS, Started: s.started, Ending: s.ending, Won: s.won,
		Locations: map[string]string{}, Players: []SnapPlayer{}, Flags: []string{}, States: []string{},
		Runs: []SnapRun{}, Queued: map[string][]string{}, Timers: []SnapTimer{}, Rapport: map[string]int{}, Machines: map[string]string{},
	}
	for e := range s.machines {
		out.Machines[string(e)] = s.stateOf(e)
	}
	for e, l := range s.locations {
		if l.parent != "" {
			out.Locations[string(e)] = string(l.parent)
		}
	}
	for _, e := range s.party {
		p := s.players[e]
		out.Players = append(out.Players, SnapPlayer{ID: string(e), Name: p.name, Connected: p.connected})
	}
	for f, on := range s.Flags {
		if on {
			out.Flags = append(out.Flags, f)
		}
	}
	sort.Strings(out.Flags)
	for p, on := range s.states {
		if on {
			out.States = append(out.States, string(p.owner)+"."+p.name)
		}
	}
	sort.Strings(out.States)
	for owner, r := range s.runs {
		run := SnapRun{Owner: string(owner)}
		ids := slices.Sorted(maps.Keys(r.fibers))
		for _, id := range ids {
			f := r.fibers[id]
			fb := SnapFiber{ID: id, Steps: []string{}}
			for _, fr := range f.stack {
				d := describeStep(fr.step)
				if fr.step != nil && fr.step.Kind == world.StepSequence {
					d = fmt.Sprintf("sequence %d/%d", fr.i, len(fr.step.Steps))
				}
				fb.Steps = append(fb.Steps, d)
			}
			// A wait leaves the stack when it starts; the sequence it was in
			// has moved past it, so name it from there.
			if n := len(f.stack); n > 0 {
				top := f.stack[n-1]
				if st := top.step; st != nil && st.Kind == world.StepSequence && top.i > 0 && top.i <= len(st.Steps) && st.Steps[top.i-1].Kind == world.StepWait {
					fb.Steps = append(fb.Steps, describeStep(st.Steps[top.i-1]))
				}
			}
			switch {
			case f.waiting > 0:
				fb.Waiting = fmt.Sprintf("%d branch(es)", f.waiting)
			case f.asking > 0:
				fb.Waiting = fmt.Sprintf("%d answer(s)", f.asking)
			}
			for _, p := range s.pending {
				if p.resume == owner && p.fiber == id {
					fb.Waiting = fmt.Sprintf("a timer (%d ms)", p.at-s.LastTime)
					break
				}
			}
			run.Fibers = append(run.Fibers, fb)
		}
		out.Runs = append(out.Runs, run)
	}
	sort.Slice(out.Runs, func(i, j int) bool { return out.Runs[i].Owner < out.Runs[j].Owner })
	for e, q := range s.queued {
		for _, ev := range q {
			out.Queued[string(e)] = append(out.Queued[string(e)], ev.name)
		}
	}
	for _, p := range s.pending {
		t := SnapTimer{At: p.at}
		if p.resume != "" {
			t.Entity, t.What = string(p.resume), "behaviour continues"
		} else {
			t.Entity, t.What = string(p.actor), describeLater(p.step)
		}
		out.Timers = append(out.Timers, t)
	}
	for e, n := range s.rapport {
		out.Rapport[string(e)] = n
	}
	out.Next = s.nextDue()
	return out
}

// nextDue is the earliest time the clock has something to do, or 0.
func (s *State) nextDue() int64 {
	var next int64
	soonest := func(t int64) {
		if t > 0 && (next == 0 || t < next) {
			next = t
		}
	}
	if s.ending != "" {
		return 0
	}
	if len(s.pending) > 0 {
		soonest(s.pending[0].at)
	}
	if !s.started && len(s.manifest.Waiting) > 0 && s.EmptySince == nil {
		soonest(s.waitingAt)
	}
	if s.openingNext >= 0 {
		soonest(s.openingAt)
	}
	if s.started && !s.Paused {
		for _, e := range s.clockOrder {
			iv := s.clocks[e].IntervalMS
			if iv <= 0 {
				continue
			}
			soonest(s.LastTime + (iv - s.ElapsedMS%iv))
		}
	}
	return next
}

// describeStep names a behaviour step in a few words.
func describeStep(st *world.Step) string {
	if st == nil {
		return "?"
	}
	target := func(t *world.Target) string {
		switch {
		case t == nil:
			return ""
		case t.Self:
			return " to self"
		case t.Entity != "":
			return " to " + t.Entity
		case t.Arg != "":
			return " to " + t.Arg
		case t.Query != "":
			return " to what " + t.Query + " finds"
		}
		return ""
	}
	switch st.Kind {
	case world.StepSequence:
		return "sequence"
	case world.StepParallel:
		return "parallel"
	case world.StepForEach:
		return "for each" + strings.Replace(target(st.Target), " to ", " in ", 1)
	case world.StepWhen:
		return "if"
	case world.StepCall:
		return "do " + st.Activity
	case world.StepSet:
		return "set " + st.Key
	case world.StepClear:
		return "clear " + st.Key
	case world.StepMove:
		if st.Offstage {
			return "move offstage"
		}
		return "move to " + st.MoveTo
	case world.StepSay:
		return "say"
	case world.StepRename:
		return "rename to " + st.Text
	case world.StepSpeak:
		if st.Key == "" {
			return "speak from own dialogue"
		}
		return "speak from " + st.Key
	case world.StepSend:
		return "send " + st.Event + target(st.Target)
	case world.StepWait:
		if st.WaitMS > 0 {
			return fmt.Sprintf("wait %d ms", st.WaitMS)
		}
		return "wait " + st.Wait
	case world.StepAsk:
		return "ask " + st.Event + target(st.Target)
	case world.StepDone:
		return "done"
	case world.StepRefuse:
		return "refuse"
	case world.StepTell:
		return "tell"
	case world.StepLet:
		return "let"
	}
	return "step"
}

// describeLater names an action's later step.
func describeLater(l world.Later) string {
	var parts []string
	for _, c := range l.Changes {
		switch {
		case c.Set != "":
			parts = append(parts, "set "+c.Entity+"."+c.Set)
		case c.Clear != "":
			parts = append(parts, "clear "+c.Entity+"."+c.Clear)
		case c.MoveTo != "":
			parts = append(parts, "move "+c.Entity+" to "+c.MoveTo)
		case c.Remove:
			parts = append(parts, "remove "+c.Entity)
		}
	}
	if l.Effect != nil {
		parts = append(parts, "effect")
	}
	if len(parts) == 0 {
		return "later step"
	}
	return strings.Join(parts, ", ")
}

// DebugChange makes one change the editor's debugger asks for, the way an
// action's change does: a move into or out of a dock raises the same
// events. The world file is untouched.
func (s *State) DebugChange(c world.Change) ([]Delivery, error) {
	if _, ok := s.authored[c.Entity]; !ok {
		return nil, fmt.Errorf("no entity %q", c.Entity)
	}
	if c.MoveTo != "" {
		if _, ok := s.authored[c.MoveTo]; !ok {
			return nil, fmt.Errorf("no entity %q", c.MoveTo)
		}
	}
	if c.Set == "" && c.Clear == "" && c.MoveTo == "" && !c.Remove {
		return nil, fmt.Errorf("the change does nothing")
	}
	c.GiveToActor = false
	return s.apply("", []world.Change{c})
}

// DebugFlag sets or clears a flag for the editor's debugger.
func (s *State) DebugFlag(name string, on bool) {
	if on {
		s.Flags[name] = true
	} else {
		delete(s.Flags, name)
	}
}

// DebugWithdraw takes a player out of a game that hasn't started, for the
// world editor's debugger, which seats its own player to create a game and
// then leaves the game to the players it watches. The host passes to the
// next player to have joined, so they can start the game.
func (s *State) DebugWithdraw(id string) ([]Delivery, error) {
	if s.started {
		return nil, protocol.Fail("STARTED", "Only a game that hasn't started can lose a player.")
	}
	e := playerID(id)
	at := slices.Index(s.party, e)
	if at < 0 {
		return nil, protocol.Fail("NOT_IN_GAME", "That player isn't in this game.")
	}
	if len(s.party) == 1 {
		return nil, protocol.Fail("LAST_PLAYER", "The game's last player can't leave it.")
	}
	// What they carry stays where they stood.
	room := s.locations[e]
	for thing, l := range s.locations {
		if l.parent == e {
			s.locations[thing] = room
		}
	}
	s.party = slices.Delete(s.party, at, at+1)
	delete(s.players, e)
	delete(s.locations, e)
	delete(s.visited, e)
	delete(s.sent, e)
	delete(s.seen, e)
	out := s.Refresh()
	if s.host == e {
		s.host = s.party[0]
		if !s.manifest.AnyoneCanStart {
			out = append(out, s.Event([]string{s.host.clientID()}, "command", "lobby", "You're the host now. Type start when everyone's in.", nil))
		}
	}
	return out, nil
}

// DebugSetup puts a player where the editor's "try from here" starts
// them: in a room, carrying things. It sets no flags; the editor does that
// with DebugFlag and DebugChange. The world file is untouched.
func (s *State) DebugSetup(id, room string, carry []string) error {
	e := playerID(id)
	if _, ok := s.players[e]; !ok {
		return protocol.Fail("NOT_IN_GAME", "That player isn't in this game.")
	}
	if room != "" {
		r, ok := s.authored[room]
		if _, isRoom := s.rooms[r]; !ok || !isRoom {
			return fmt.Errorf("no room %q", room)
		}
		if err := s.move(e, r); err != nil {
			return err
		}
	}
	for _, it := range carry {
		t, ok := s.authored[it]
		if !ok {
			return fmt.Errorf("no entity %q", it)
		}
		if err := s.move(t, e); err != nil {
			return fmt.Errorf("%s can't be carried: %w", it, err)
		}
	}
	return nil
}
