package game

import (
	"cmp"
	"hotel-bellweather/internal/world"
	"slices"
)

// Moving rooms, such as an elevator car, attach to docks: slots on the map
// that exits lead to. Docked, a room takes its dock's place, and its ways
// out are the ways back along the exits that lead there. Removed, it is on
// its way and has no ways out at all. Which dock it goes to, and when, is
// up to the world's actions.

// docked is the room in a dock, if any.
func (s *State) docked(dock entity) entity {
	for _, r := range s.moving {
		if s.parent(r) == dock {
			return r
		}
	}
	return entity("")
}

// placed is where a room is drawn: a moving room at its dock, or on a map
// of its own while it travels.
type placed struct {
	zone, floor, mapID string
	plot               *world.Plot
}

func (s *State) place(room entity) placed {
	r := s.rooms[room]
	if r.Dock == "" {
		return placed{r.Zone, r.Floor, cmpOr(r.Floor, r.Zone), s.plots[room]}
	}
	if d, ok := s.docks[s.parent(room)]; ok {
		return placed{d.Zone, d.Floor, cmpOr(d.Floor, d.Zone), s.plots[s.parent(room)]}
	}
	return placed{r.Zone, "", "travel:" + room.id(), &world.Plot{}}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// passable is whether an exit can be walked now: something is there, and
// its traverse conditions hold.
func (s *State) passable(x world.Exit) bool { return x.To != "" && s.matches(x.TraverseIf) }

// waysOut are a room's exits before visibility: a moving room's come from
// its dock. An exit to a dock leads into the room docked there, or nowhere
// (To is empty) while the dock is empty.
func (s *State) waysOut(room entity) map[string]world.Exit {
	out := map[string]world.Exit{}
	for dir, x := range s.authoredExits(room) {
		if _, dock := s.docks[entity(x.To)]; dock {
			x.To = s.docked(entity(x.To)).id()
		}
		out[dir] = x
	}
	return out
}

// authoredExits are a room's exits as the world wrote them: a moving
// room's are its dock's, and an exit into a dock names the dock.
func (s *State) authoredExits(room entity) map[string]world.Exit {
	if s.rooms[room].Dock != "" {
		return s.docks[s.parent(room)].Exits
	}
	return s.rooms[room].Exits
}

// zoneOf is the zone an authored exit target is in, room or dock.
func (s *State) zoneOf(to string) string {
	if d, ok := s.docks[entity(to)]; ok {
		return d.Zone
	}
	return s.rooms[entity(to)].Zone
}

// beside lists the rooms next to a dock: those its exits lead back to, and
// those with a one-way exit into it, in id order.
func (s *State) beside(dock entity) []entity {
	var out []entity
	add := func(r entity) {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	for _, x := range s.docks[dock].Exits {
		add(entity(x.To))
	}
	for r, room := range s.rooms {
		for _, x := range room.Exits {
			if x.To == dock.id() {
				add(r)
			}
		}
	}
	slices.SortFunc(out, func(a, b entity) int { return cmp.Compare(a.id(), b.id()) })
	return out
}

// dockNews tells the rooms beside a dock that a room arrived or left.
func (s *State) dockNews(dock entity, arriving bool) []Delivery {
	text := s.docks[dock].Departure
	if arriving {
		text = s.docks[dock].Arrival
	}
	if text == "" {
		return nil
	}
	var out []Delivery
	for _, r := range s.beside(dock) {
		if ids := s.audience(r, entity("")); len(ids) > 0 {
			out = append(out, s.Event(ids, "world", "effect", text, nil))
		}
	}
	return out
}

// pending is a timer: a later step of an action, or a workflow's resume
// after a wait, due at a game time.
type pending struct {
	at    int64
	actor entity
	step  world.Later
	// resume is the entity whose workflow picks up again, and fiber the
	// branch of its run that waited.
	resume entity
	fiber  int
}

// schedule queues an action's later steps from now.
func (s *State) schedule(actor entity, steps []world.Later) {
	at := s.LastTime
	for _, step := range steps {
		at += step.AfterMS
		s.later(pending{at: at, actor: actor, step: step})
	}
}

// due runs the later steps whose time has come, in order.
func (s *State) due(now int64) []Delivery {
	var out []Delivery
	for len(s.pending) > 0 && s.pending[0].at <= now {
		p := s.pending[0]
		s.pending = s.pending[1:]
		if p.resume != (entity("")) {
			// A late resume, after a stall, counts its next wait from when
			// it was due, so a run plays out the same however it's polled.
			s.firing = p.at
			out = append(out, s.resume(p.resume, p.fiber)...)
			s.firing = 0
			continue
		}
		news, err := s.apply(p.actor, p.step.Changes)
		// What already happened is still heard.
		out = append(out, news...)
		if err != nil {
			// A step that can't happen any more, such as a dock that was
			// taken meanwhile, is dropped; the rest of the world goes on.
			continue
		}
		if e := p.step.Effect; e != nil {
			if ids := s.audience(entity(e.Room), entity("")); len(ids) > 0 {
				out = append(out, s.Event(ids, "world", "effect", e.Text, nil))
			}
		}
	}
	return out
}
