package world

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A world is one table of entities, read from world.textproto and the
// collection files it includes. Kinds come from components: world, zone,
// room and exit mark themselves; any other entity is a thing, which is an
// NPC when it has speech and an item otherwise. A thing's location is where
// it starts; with none it starts offstage.

type kind string

const (
	kindWorld kind = "world"
	kindZone  kind = "zone"
	kindRoom  kind = "room"
	kindExit  kind = "exit"
	kindItem  kind = "item"
	kindNPC   kind = "npc"
)

// allowed lists the components each kind supports so far. Anything else is
// an error, so an author never sets a component the engine would ignore.
var allowed = map[kind][]string{
	kindWorld: {"world", "intro", "spawn"},
	kindZone:  {"zone"},
	kindRoom:  {"room", "location", "description", "clock"},
	kindExit:  {"exit"},
	kindItem:  {"location", "description", "portable", "usable", "clock"},
	kindNPC:   {"location", "speech"},
}

type located struct {
	entity *worldpb.Entity
	file   string
	kind   kind
}

func kindOf(e *worldpb.Entity) (kind, error) {
	var marks []kind
	if e.GetWorld() != nil {
		marks = append(marks, kindWorld)
	}
	if e.GetZone() != nil {
		marks = append(marks, kindZone)
	}
	if e.GetRoom() != nil {
		marks = append(marks, kindRoom)
	}
	if e.GetExit() != nil {
		marks = append(marks, kindExit)
	}
	switch {
	case len(marks) > 1:
		return "", fmt.Errorf("has more than one of world, zone, room and exit")
	case len(marks) == 1:
		return marks[0], nil
	case len(components(e)) == 0:
		return "", fmt.Errorf("has no components")
	case e.GetSpeech() != nil:
		return kindNPC, nil
	default:
		return kindItem, nil
	}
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
	add := func(file string, c *worldpb.Collection) error {
		for _, e := range c.GetEntities() {
			id := e.GetId()
			if !identifier.MatchString(id) {
				return fmt.Errorf("%s: invalid entity id %q", file, id)
			}
			if prev, dup := table[id]; dup {
				return fmt.Errorf("%s: duplicate entity %s, also in %s", file, id, prev.file)
			}
			k, err := kindOf(e)
			if err != nil {
				return fmt.Errorf("%s: entity %s %w", file, id, err)
			}
			for _, c := range components(e) {
				if !slices.Contains(allowed[k], c) {
					return fmt.Errorf("%s: entity %s: the %s component is not supported on %s entities yet", file, id, c, k)
				}
			}
			table[id] = located{e, file, k}
			order = append(order, id)
		}
		return nil
	}
	if err := add(manifestFile, root); err != nil {
		return nil, err
	}
	seen := map[string]bool{manifestFile: true}
	for _, file := range root.GetInclude() {
		if !filepath.IsLocal(file) {
			return nil, fmt.Errorf("%s: included files must be relative paths within the world: %q", manifestFile, file)
		}
		if seen[filepath.Clean(file)] {
			return nil, fmt.Errorf("%s: %s is included twice", manifestFile, file)
		}
		seen[filepath.Clean(file)] = true
		c := &worldpb.Collection{}
		if err := read(file, c); err != nil {
			return nil, err
		}
		if len(c.GetInclude()) > 0 {
			return nil, fmt.Errorf("%s: only %s may include other files", file, manifestFile)
		}
		if err := add(file, c); err != nil {
			return nil, err
		}
	}

	is := func(id string, k kind) bool { e, ok := table[id]; return ok && e.kind == k }
	w := &World{Area: Area{Rooms: map[string]Room{}, Items: map[string]Item{}, NPCs: map[string]NPC{}}}
	var worlds, clocks []string
	for _, id := range order {
		l := table[id]
		e, where := l.entity, fmt.Sprintf("%s: %s %s", l.file, l.kind, id)
		switch l.kind {
		case kindWorld:
			worlds = append(worlds, id)
			w.Name = text(e.GetName())
			w.Entry = e.GetSpawn().GetEntry()
			w.StartingRoom = e.GetSpawn().GetStart()
			for _, line := range e.GetIntro().GetLines() {
				w.Arrival = append(w.Arrival, text(line))
			}
		case kindZone:
			if strings.TrimSpace(text(e.GetName())) == "" {
				return nil, fmt.Errorf("%s needs a name", where)
			}
		case kindRoom:
			zone := e.GetLocation().GetIn()
			if !is(zone, kindZone) {
				return nil, fmt.Errorf("%s: location must name a zone, not %q", where, zone)
			}
			room := Room{Zone: zone, Name: text(e.GetName()), Description: text(e.GetDescription().GetText()), Exits: map[string]Exit{}}
			for _, a := range e.GetDescription().GetAdditions() {
				room.Additions = append(room.Additions, Addition{When: a.GetWhen(), Text: text(a.GetText())})
			}
			w.Rooms[id] = room
		case kindItem, kindNPC:
			// A thing with no location starts offstage, until something
			// places it.
			if in := e.GetLocation().GetIn(); e.GetLocation() != nil && !is(in, kindRoom) {
				return nil, fmt.Errorf("%s: location must name a room, not %q", where, in)
			}
		}
		switch l.kind {
		case kindItem:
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
		case kindNPC:
			w.NPCs[id] = NPC{Name: text(e.GetName()), Room: e.GetLocation().GetIn(), Dialogue: e.GetSpeech().GetDialogue()}
		}
		if e.GetClock() != nil {
			if e.GetPortable() != nil || (l.kind != kindRoom && e.GetLocation() == nil) {
				return nil, fmt.Errorf("%s: a clock must stay in one room for now, so it can't be portable or offstage", where)
			}
			clocks = append(clocks, id)
			room := id
			if l.kind != kindRoom {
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
		if l.kind != kindExit {
			continue
		}
		x := l.entity.GetExit()
		where := fmt.Sprintf("%s: exit %s", l.file, id)
		if !is(x.GetFrom(), kindRoom) || !is(x.GetTo(), kindRoom) {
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

// KindOf names an entity's kind (world, zone, room, exit, item or npc) the
// way the loader decides it.
func KindOf(e *worldpb.Entity) (string, error) {
	k, err := kindOf(e)
	return string(k), err
}

// Components names the components set on an entity, in schema order.
func Components(e *worldpb.Entity) []string { return components(e) }

// AllowedComponents lists, per kind, the components the loader accepts.
func AllowedComponents() map[string][]string {
	out := map[string][]string{}
	for k, names := range allowed {
		out[string(k)] = slices.Clone(names)
	}
	return out
}
