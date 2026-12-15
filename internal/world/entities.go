package world

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A world is one table of entities, all in world.textproto. An entity has
// no type: what it does follows from its components. The engine still reads
// the table as world, zones, rooms, exits, NPCs and items, so the loader
// checks that each entity's components make a combination the engine
// supports, and picks the role it plays from them.

// role is how the engine reads an entity. It is derived from components
// every time, never stored.
type role string

const (
	roleWorld role = "world"
	roleZone  role = "zone"
	roleRoom  role = "room"
	roleExit  role = "exit"
	roleItem  role = "item"
	roleNPC   role = "npc"
	// roleNone is an entity with no components yet: it loads, and the
	// engine ignores it.
	roleNone role = ""
)

// Rule says how a component combines with others.
type Rule struct {
	// With lists the components it can share an entity with so far.
	With []string
	// Requires lists components that must be on the entity too.
	Requires []string
}

// rules covers every component. Pairs not listed in With are not supported
// yet, so an author never sets a component the engine would ignore.
var rules = map[string]Rule{
	"world":       {With: []string{"intro", "spawn"}},
	"intro":       {With: []string{"world", "spawn"}, Requires: []string{"world"}},
	"spawn":       {With: []string{"world", "intro"}, Requires: []string{"world"}},
	"zone":        {},
	"exit":        {},
	"room":        {With: []string{"location", "description", "clock"}, Requires: []string{"location"}},
	"location":    {With: []string{"room", "description", "clock", "portable", "usable", "speech"}},
	"description": {With: []string{"room", "location", "clock", "portable", "usable"}},
	"clock":       {With: []string{"room", "location", "description", "usable"}, Requires: []string{"location"}},
	"portable":    {With: []string{"location", "description", "usable"}},
	"usable":      {With: []string{"location", "description", "clock", "portable"}},
	"speech":      {With: []string{"location"}},
}

type located struct {
	entity *worldpb.Entity
	role   role
}

// check reports the first unsupported combination of components.
func check(names []string) error {
	for _, a := range names {
		r, ok := rules[a]
		if !ok {
			return fmt.Errorf("has the %s component, which the loader doesn't know", a)
		}
		for _, need := range r.Requires {
			if !slices.Contains(names, need) {
				return fmt.Errorf("has %s, which needs %s too", a, need)
			}
		}
	}
	for i, a := range names {
		for _, b := range names[i+1:] {
			if !slices.Contains(rules[a].With, b) {
				return fmt.Errorf("has %s and %s, which can't be combined yet", a, b)
			}
		}
	}
	return nil
}

func roleOf(names []string) role {
	if len(names) == 0 {
		return roleNone
	}
	for _, r := range []role{roleWorld, roleZone, roleRoom, roleExit} {
		if slices.Contains(names, string(r)) {
			return r
		}
	}
	if slices.Contains(names, "speech") {
		return roleNPC
	}
	return roleItem
}

// components names the components set on an entity, in schema order.
func components(e *worldpb.Entity) []string {
	var names []string
	m := e.ProtoReflect()
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if f.Kind() == protoreflect.MessageKind && f.Name() != "name" && m.Has(f) {
			names = append(names, string(f.Name()))
		}
	}
	return names
}

// loadEntities reads the entity table and builds the engine's view of it.
func loadEntities(read func(string, proto.Message) error) (*World, error) {
	root := &worldpb.Collection{}
	if err := read(manifestFile, root); err != nil {
		return nil, err
	}
	table := map[string]located{}
	var order []string
	for _, e := range root.GetEntities() {
		id := e.GetId()
		if !identifier.MatchString(id) {
			return nil, fmt.Errorf("%s: invalid entity id %q", manifestFile, id)
		}
		if _, dup := table[id]; dup {
			return nil, fmt.Errorf("%s: duplicate entity %s", manifestFile, id)
		}
		names := components(e)
		if err := check(names); err != nil {
			return nil, fmt.Errorf("%s: entity %s %w", manifestFile, id, err)
		}
		table[id] = located{e, roleOf(names)}
		order = append(order, id)
	}

	is := func(id string, r role) bool { e, ok := table[id]; return ok && e.role == r }
	w := &World{Area: Area{Rooms: map[string]Room{}, Items: map[string]Item{}, NPCs: map[string]NPC{}}}
	var worlds, clocks []string
	for _, id := range order {
		l := table[id]
		e, where := l.entity, fmt.Sprintf("%s: entity %s", manifestFile, id)
		switch l.role {
		case roleWorld:
			worlds = append(worlds, id)
			w.Name = text(e.GetName())
			w.Entry = e.GetSpawn().GetEntry()
			w.StartingRoom = e.GetSpawn().GetStart()
			for _, line := range e.GetIntro().GetLines() {
				w.Arrival = append(w.Arrival, text(line))
			}
		case roleZone:
			if strings.TrimSpace(text(e.GetName())) == "" {
				return nil, fmt.Errorf("%s needs a name", where)
			}
		case roleRoom:
			zone := e.GetLocation().GetIn()
			if !is(zone, roleZone) {
				return nil, fmt.Errorf("%s: location must name a zone, not %q", where, zone)
			}
			room := Room{Zone: zone, Name: text(e.GetName()), Description: text(e.GetDescription().GetText()), Exits: map[string]Exit{}}
			for _, a := range e.GetDescription().GetAdditions() {
				room.Additions = append(room.Additions, Addition{When: a.GetWhen(), Text: text(a.GetText())})
			}
			w.Rooms[id] = room
		case roleItem, roleNPC:
			// A thing with no location starts offstage, until something
			// places it.
			if in := e.GetLocation().GetIn(); e.GetLocation() != nil && !is(in, roleRoom) {
				return nil, fmt.Errorf("%s: location must name a room, not %q", where, in)
			}
		}
		switch l.role {
		case roleItem:
			if e.GetDescription().GetAdditions() != nil {
				return nil, fmt.Errorf("%s: description additions are supported on rooms only", where)
			}
			item := Item{Name: text(e.GetName()), Room: e.GetLocation().GetIn(), Description: text(e.GetDescription().GetText()), Takeable: e.GetPortable() != nil}
			for _, a := range e.GetUsable().GetActions() {
				verb := map[worldpb.Verb]string{worldpb.Verb_VERB_OPEN: "open", worldpb.Verb_VERB_USE: "use"}[a.GetVerb()]
				if verb == "" {
					return nil, fmt.Errorf("%s has an action without a verb", where)
				}
				if item.Actions == nil {
					item.Actions = map[string]Action{}
				}
				if _, dup := item.Actions[verb]; dup {
					return nil, fmt.Errorf("%s has two %s actions", where, verb)
				}
				action := Action{Result: text(a.GetResult()), Observation: text(a.GetObservation()), Flag: a.GetFlag(), Repeat: text(a.GetRepeat())}
				if ef := a.GetEffect(); ef != nil {
					action.Effect = &Effect{Room: ef.GetRoom(), Text: text(ef.GetText())}
				}
				item.Actions[verb] = action
			}
			w.Items[id] = item
		case roleNPC:
			w.NPCs[id] = NPC{Name: text(e.GetName()), Room: e.GetLocation().GetIn(), Dialogue: e.GetSpeech().GetDialogue()}
		}
		if e.GetClock() != nil {
			if e.GetPortable() != nil || (l.role != roleRoom && e.GetLocation() == nil) {
				return nil, fmt.Errorf("%s: a clock must stay in one room for now, so it can't be portable or offstage", where)
			}
			clocks = append(clocks, id)
			room := id
			if l.role != roleRoom {
				room = e.GetLocation().GetIn()
			}
			w.Clock = Clock{Room: room, Near: text(e.GetClock().GetNear()), Far: text(e.GetClock().GetFar())}
		}
	}
	if len(worlds) != 1 {
		return nil, fmt.Errorf("a world needs exactly one entity with the world component, found %d", len(worlds))
	}
	if len(clocks) != 1 {
		return nil, fmt.Errorf("a world needs exactly one entity with a clock, found %d", len(clocks))
	}

	// Exits are entities; the engine reads them per room and direction.
	for _, id := range order {
		l := table[id]
		if l.role != roleExit {
			continue
		}
		x := l.entity.GetExit()
		where := fmt.Sprintf("%s: exit %s", manifestFile, id)
		if !is(x.GetFrom(), roleRoom) || !is(x.GetTo(), roleRoom) {
			return nil, fmt.Errorf("%s: unknown exit target: from %q to %q must both be rooms", where, x.GetFrom(), x.GetTo())
		}
		if x.GetFrom() == x.GetTo() {
			return nil, fmt.Errorf("%s leads back into its own room", where)
		}
		link := func(room, direction, to string) error {
			if !identifier.MatchString(direction) {
				return fmt.Errorf("%s: invalid direction %q", where, direction)
			}
			if _, dup := w.Rooms[room].Exits[direction]; dup {
				return fmt.Errorf("%s: room %s has two %s exits", where, room, direction)
			}
			w.Rooms[room].Exits[direction] = Exit{To: to, Sound: x.GetSound(), Requires: x.GetRequires()}
			return nil
		}
		if err := link(x.GetFrom(), x.GetDirection(), x.GetTo()); err != nil {
			return nil, err
		}
		if x.GetBack() != "" {
			if err := link(x.GetTo(), x.GetBack(), x.GetFrom()); err != nil {
				return nil, err
			}
		}
	}
	return w, nil
}

// Components names the components set on an entity, in schema order.
func Components(e *worldpb.Entity) []string { return components(e) }

// Rules says, per component, what it combines with and what it needs.
func Rules() map[string]Rule {
	out := map[string]Rule{}
	for name, r := range rules {
		out[name] = Rule{With: slices.Clone(r.With), Requires: slices.Clone(r.Requires)}
	}
	return out
}

// Check reports whether a set of components is a combination the loader
// accepts, as the error it would give.
func Check(names []string) error { return check(names) }
