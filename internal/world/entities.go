package world

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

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
	roleFloor role = "floor"
	roleRoom  role = "room"
	roleExit  role = "exit"
	roleDock  role = "dock"
	roleItem  role = "item"
	roleNPC   role = "npc"
	// rolePlayer is the template every player's entity starts from.
	rolePlayer role = "player"
	// rolePrototype is a pattern for other entities: the engine never
	// spawns it, and only based_on may name it.
	rolePrototype role = "prototype"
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
	"container":   {With: []string{"workflow", "aliases", "introduction", "speech", "location", "portable", "description", "usable", "clock", "scenery"}},
	"world":       {With: []string{"intro", "spawn"}},
	"intro":       {With: []string{"world", "spawn"}, Requires: []string{"world"}},
	"spawn":       {With: []string{"world", "intro"}, Requires: []string{"world"}},
	"zone":        {},
	"floor":       {With: []string{"location"}, Requires: []string{"location"}},
	"exit":        {With: []string{"workflow", "usable", "description"}},
	"room":        {With: []string{"workflow", "usable", "location", "description", "clock", "plot"}, Requires: []string{"location"}},
	"dock":        {With: []string{"location", "plot"}, Requires: []string{"location", "plot"}},
	"plot":        {With: []string{"workflow", "usable", "room", "dock", "location", "description", "clock"}, Requires: []string{"location"}},
	"location":    {With: []string{"workflow", "aliases", "introduction", "container", "scenery", "floor", "room", "dock", "plot", "description", "clock", "portable", "usable", "speech"}},
	"description": {With: []string{"workflow", "aliases", "introduction", "player", "container", "exit", "scenery", "room", "plot", "location", "clock", "portable", "usable", "speech"}},
	"clock":       {With: []string{"workflow", "aliases", "introduction", "container", "speech", "portable", "scenery", "room", "plot", "location", "description", "usable"}},
	"portable":    {With: []string{"aliases", "introduction", "container", "speech", "clock", "location", "description", "usable"}},
	"scenery":     {With: []string{"workflow", "aliases", "introduction", "container", "location", "description", "usable", "clock"}, Requires: []string{"location", "description"}},
	"usable":      {With: []string{"workflow", "aliases", "introduction", "container", "speech", "plot", "room", "exit", "scenery", "location", "description", "clock", "portable"}},
	"speech":      {With: []string{"workflow", "aliases", "introduction", "container", "clock", "portable", "usable", "location", "description"}},
	"player":      {With: []string{"description"}},
	"aliases":     {With: []string{"workflow", "introduction", "container", "location", "description", "portable", "usable", "speech", "scenery", "clock"}},
	// A workflow changes its own entity, so not yet a portable one, which
	// players also move.
	"workflow":     {With: []string{"exit", "container", "room", "plot", "location", "description", "clock", "scenery", "usable", "speech", "aliases", "introduction"}},
	"introduction": {With: []string{"workflow", "aliases", "container", "location", "description", "portable", "usable", "speech", "scenery", "clock"}},
}

// prototype goes with every component. A prototype is a pattern, not a
// whole entity, so it only has to avoid pairs that can't be combined: what
// a component requires can come from the entities based on it.
const prototype = "prototype"

var color = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type located struct {
	entity *worldpb.Entity
	role   role
}

// check reports the first unsupported combination of components.
func check(names []string) error {
	pattern := slices.Contains(names, prototype)
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == prototype })
	for _, a := range names {
		r, ok := rules[a]
		if !ok {
			return fmt.Errorf("has the %s component, which the loader doesn't know", a)
		}
		for _, need := range r.Requires {
			if !pattern && !slices.Contains(names, need) {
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
	if slices.Contains(names, prototype) {
		return rolePrototype
	}
	for _, r := range []role{roleWorld, roleZone, roleFloor, roleRoom, roleExit, roleDock, rolePlayer} {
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
	ids := map[string]bool{}
	for _, e := range root.GetEntities() {
		id := e.GetId()
		if !identifier.MatchString(id) {
			return nil, fmt.Errorf("%s: invalid entity id %q", manifestFile, id)
		}
		if ids[id] {
			return nil, fmt.Errorf("%s: duplicate entity %s", manifestFile, id)
		}
		ids[id] = true
	}
	resolved, err := Resolve(root.GetEntities())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", manifestFile, err)
	}
	table := map[string]located{}
	var order []string
	for _, e := range resolved {
		id := e.GetId()
		names := components(e)
		if err := check(names); err != nil {
			return nil, fmt.Errorf("%s: entity %s %w", manifestFile, id, err)
		}
		table[id] = located{e, roleOf(names)}
		order = append(order, id)
	}

	is := func(id string, r role) bool { e, ok := table[id]; return ok && e.role == r }
	w := &World{Area: Area{Zones: map[string]string{}, Floors: map[string]Floor{}, Rooms: map[string]Room{}, Docks: map[string]Dock{}, Items: map[string]Item{}, NPCs: map[string]NPC{}}}
	w.Actions = map[string]map[string]Action{}
	w.Containers = map[string]bool{}
	w.Doors = map[string]Door{}
	w.Clocks = map[string]Clock{}
	w.Workflows = map[string]Workflow{}
	w.entities = map[string]*worldpb.Entity{}
	var worlds, players []string
	// A zone with floors is several maps, so each of its rooms must be on
	// one of them.
	floored := map[string]bool{}
	for _, id := range order {
		if l := table[id]; l.role == roleFloor {
			floored[l.entity.GetLocation().GetIn()] = true
		}
	}
	// labels finds two floors of a zone with the same label, cells two
	// rooms on the same cell of a map.
	labels, cells := map[[2]string]string{}, map[string]string{}
	// place reads a room's or dock's location: a floor, or a zone without
	// floors.
	place := func(in string) (zone, floor string, err error) {
		switch {
		case is(in, roleFloor):
			return table[in].entity.GetLocation().GetIn(), in, nil
		case !is(in, roleZone):
			return "", "", fmt.Errorf("location must name a zone or a floor, not %q", in)
		case floored[in]:
			return "", "", fmt.Errorf("zone %s has floors, so the room's location must name one of them", in)
		}
		return in, "", nil
	}
	var plotID string
	plotOf := func(p *worldpb.Plot, mapID string) (*Plot, error) {
		if p == nil {
			return nil, nil
		}
		for _, c := range []string{p.GetIconColor(), p.GetFill()} {
			if c != "" && !color.MatchString(c) {
				return nil, fmt.Errorf("plot color %q must be #rrggbb", c)
			}
		}
		for _, icon := range p.GetIcons() {
			if strings.TrimSpace(icon) == "" || utf8.RuneCountInString(icon) > 32 {
				return nil, fmt.Errorf("plot icon %q must be a name or symbol of 1 to 32 characters", icon)
			}
		}
		cell := fmt.Sprintf("%s %d,%d", mapID, p.GetX(), p.GetY())
		if other, dup := cells[cell]; dup {
			return nil, fmt.Errorf("is plotted on the same cell as %s (%d, %d)", other, p.GetX(), p.GetY())
		}
		cells[cell] = plotID
		return &Plot{X: int(p.GetX()), Y: int(p.GetY()), Icons: slices.Clone(p.GetIcons()), IconColor: p.GetIconColor(), Fill: p.GetFill()}, nil
	}
	for _, id := range order {
		plotID = string(table[id].role) + " " + id
		l := table[id]
		if l.role == rolePrototype {
			// Only the entities based on a prototype are played.
			continue
		}
		e, where := l.entity, fmt.Sprintf("%s: entity %s", manifestFile, id)
		switch l.role {
		case roleWorld:
			worlds = append(worlds, id)
			w.Name = text(e.GetName())
			settings := e.GetWorld()
			w.AnyoneCanStart = settings.GetAnyoneCanStart()
			w.StartText = text(settings.GetStartText())
			w.JoinText = text(settings.GetJoinText())
			w.FullDescriptions = settings.GetFullDescriptions()
			w.AllowLateJoin = settings.GetAllowLateJoin()
			w.ShoutHops = 1
			if settings.ShoutHops != nil {
				w.ShoutHops = int(settings.GetShoutHops())
			}
			w.SayHops = int(settings.GetSayHops())
			w.KeepPositions = e.GetSpawn().GetKeepPositions()
			w.Entry = e.GetSpawn().GetEntry()
			w.StartingRoom = e.GetSpawn().GetStart()
			for _, line := range e.GetIntro().GetLines() {
				w.Opening = append(w.Opening, text(line))
			}
			for _, line := range e.GetIntro().GetWaiting() {
				w.Waiting = append(w.Waiting, text(line))
			}
			w.OpeningPaceMS = int64(e.GetIntro().GetPaceMs())
			w.WaitingMS = int64(e.GetIntro().GetWaitingMs())
			if w.OpeningPaceMS < 0 || w.WaitingMS < 0 {
				return nil, fmt.Errorf("%s: intro pace_ms and waiting_ms can't be negative", where)
			}
			w.MaxPlayers = int(e.GetSpawn().GetMaxPlayers())
			if w.MaxPlayers < 0 {
				return nil, fmt.Errorf("%s: spawn max_players can't be negative", where)
			}
			if w.MaxPlayers == 0 {
				w.MaxPlayers = DefaultMaxPlayers
			}
		case rolePlayer:
			if err := roomOnly(e.GetDescription()); err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			players = append(players, id)
			w.PlayerDescription = text(e.GetDescription().GetText())
		case roleZone:
			if strings.TrimSpace(text(e.GetName())) == "" {
				return nil, fmt.Errorf("%s needs a name", where)
			}
			w.Zones[id] = text(e.GetName())
		case roleFloor:
			zone, label := e.GetLocation().GetIn(), e.GetFloor().GetLabel()
			if !is(zone, roleZone) {
				return nil, fmt.Errorf("%s: a floor's location must name a zone, not %q", where, zone)
			}
			if strings.TrimSpace(text(e.GetName())) == "" || strings.TrimSpace(label) == "" {
				return nil, fmt.Errorf("%s needs a name and a label", where)
			}
			if other, dup := labels[[2]string{zone, label}]; dup {
				return nil, fmt.Errorf("%s has the label %q, like floor %s", where, label, other)
			}
			labels[[2]string{zone, label}] = id
			w.Floors[id] = Floor{Zone: zone, Name: text(e.GetName()), Label: label, Order: int(e.GetFloor().GetOrder())}
		case roleDock:
			zone, floor, err := place(e.GetLocation().GetIn())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			plot, err := plotOf(e.GetPlot(), cmp.Or(floor, zone))
			if err != nil {
				return nil, fmt.Errorf("%s %w", where, err)
			}
			w.Docks[id] = Dock{Zone: zone, Floor: floor, Plot: plot, Exits: map[string]Exit{},
				Arrival: text(e.GetDock().GetArrival()), Departure: text(e.GetDock().GetDeparture())}
		case roleRoom:
			in, dock := e.GetLocation().GetIn(), ""
			if is(in, roleDock) {
				// A moving room starts in a dock and is placed where it is.
				dock, in = in, table[in].entity.GetLocation().GetIn()
				if e.GetPlot() != nil {
					return nil, fmt.Errorf("%s docks, so it is drawn at its dock and can't have a plot of its own", where)
				}
			}
			zone, floor, err := place(in)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			room := Room{ForgetOnExit: e.GetRoom().GetForgetOnExit(), Zone: zone, Floor: floor, Dock: dock, Name: text(e.GetName()), Description: text(e.GetDescription().GetText()), Exits: map[string]Exit{}}
			if room.Plot, err = plotOf(e.GetPlot(), cmp.Or(floor, zone)); err != nil {
				return nil, fmt.Errorf("%s %w", where, err)
			}
			for _, a := range e.GetDescription().GetAdditions() {
				room.Additions = append(room.Additions, Addition{When: a.GetWhen(), Text: text(a.GetText()), Conditions: conditions(a.GetConditions())})
			}
			room.Summary = text(e.GetDescription().GetSummary())
			names := map[string]bool{}
			for _, d := range e.GetDescription().GetDetails() {
				detail := Detail{Text: text(d.GetText())}
				for _, n := range d.GetNames() {
					n = strings.Join(strings.Fields(strings.ToLower(n)), " ")
					if n == "" || names[n] {
						return nil, fmt.Errorf("%s: detail names must be non-empty and unique in the room, not %q", where, n)
					}
					names[n] = true
					detail.Names = append(detail.Names, n)
				}
				if len(detail.Names) == 0 || strings.TrimSpace(detail.Text) == "" {
					return nil, fmt.Errorf("%s: a detail needs a name and text", where)
				}
				room.Details = append(room.Details, detail)
			}
			w.Rooms[id] = room
		case roleItem, roleNPC:
			if e.GetPlot() != nil {
				return nil, fmt.Errorf("%s has plot, which needs room or dock too", where)
			}
			// A thing with no location starts offstage, until something
			// places it.
			if e.GetContainer() != nil {
				w.Containers[id] = true
			}
			in := e.GetLocation().GetIn()
			inside := e.GetPortable() != nil && table[in].role != rolePrototype && table[in].entity.GetContainer() != nil
			if e.GetLocation() != nil && !is(in, roleRoom) && !inside {
				return nil, fmt.Errorf("%s: location must name a room, not %q", where, in)
			}
		}
		if l.role == roleItem {
			if err := detailsRoomOnly(e.GetDescription()); err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
		} else if l.role != roleRoom {
			if err := roomOnly(e.GetDescription()); err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
		}
		name, desc := text(e.GetName()), text(e.GetDescription().GetText())
		switch l.role {
		case roleItem:
			item := Item{Naming: naming(e), Name: name, Parent: e.GetLocation().GetIn(), Description: desc, Takeable: e.GetPortable() != nil, Scenery: e.GetScenery() != nil}
			for _, a := range e.GetDescription().GetAdditions() {
				item.Additions = append(item.Additions, Addition{When: a.GetWhen(), Text: text(a.GetText()), Conditions: conditions(a.GetConditions())})
			}
			w.Items[id] = item
		case roleNPC:
			speech := e.GetSpeech()
			w.NPCs[id] = NPC{
				Naming: naming(e), Name: name, Parent: e.GetLocation().GetIn(), Description: desc, Takeable: e.GetPortable() != nil,
				Dialogue: speech.GetDialogue(), PublicReplies: speech.GetPublicReplies(), Clarification: text(speech.GetClarification()),
			}
		case roleExit:
			w.Doors[id] = Door{Name: name, Description: desc}
		}
		if usable := e.GetUsable(); usable != nil {
			actions, err := loadActions(usable)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			w.Actions[id] = actions
		}
		w.entities[id] = e
		w.entityOrder = append(w.entityOrder, id)
		if wf := e.GetWorkflow(); wf != nil {
			workflow, err := loadWorkflow(wf)
			if err != nil {
				return nil, fmt.Errorf("%s: workflow: %w", where, err)
			}
			w.Workflows[id] = workflow
		}
		if clock := e.GetClock(); clock != nil {
			w.Clocks[id] = Clock{
				Near: text(clock.GetNear()), Far: text(clock.GetFar()), IntervalMS: int64(clock.GetIntervalMs()),
				SoundHops: int(clock.GetSoundHops()), Broadcast: clock.SoundHops == nil,
				Conditions: conditions(clock.GetConditions()),
			}
		}
	}
	if len(worlds) != 1 {
		return nil, fmt.Errorf("a world needs exactly one entity with the world component, found %d", len(worlds))
	}
	if len(players) > 1 {
		return nil, fmt.Errorf("a world has at most one entity with the player component, found %d", len(players))
	}

	// Both directions keep the same ID for actions and mutable state.
	for _, id := range order {
		l := table[id]
		if l.role != roleExit {
			continue
		}
		x := l.entity.GetExit()
		where := fmt.Sprintf("%s: exit %s", manifestFile, id)
		end := func(id string) bool { return is(id, roleRoom) || is(id, roleDock) }
		if !end(x.GetFrom()) || !end(x.GetTo()) || (is(x.GetFrom(), roleDock) && is(x.GetTo(), roleDock)) {
			return nil, fmt.Errorf("%s: unknown exit target: from %q to %q must be rooms, or a room and a dock", where, x.GetFrom(), x.GetTo())
		}
		for _, r := range []string{x.GetFrom(), x.GetTo()} {
			if w.Rooms[r].Dock != "" {
				return nil, fmt.Errorf("%s: room %s docks, so its ways out come from its dock: lead the exit to the dock instead", where, r)
			}
		}
		if x.GetFrom() == x.GetTo() {
			return nil, fmt.Errorf("%s leads back into its own room", where)
		}
		edge := Exit{
			ID: id, Sound: x.GetSound(), Requires: x.GetRequires(), BeforeStart: x.GetBeforeStart(),
			Conditions: conditions(x.GetConditions()), TraverseIf: conditions(x.GetTraverseIf()),
			Blocked: text(x.GetBlocked()),
		}
		link := func(room, direction, to string) error {
			if !identifier.MatchString(direction) {
				return fmt.Errorf("%s: invalid direction %q", where, direction)
			}
			exits, kind := w.Rooms[room].Exits, "room"
			if d, ok := w.Docks[room]; ok {
				exits, kind = d.Exits, "dock"
			}
			if _, dup := exits[direction]; dup {
				return fmt.Errorf("%s: %s %s has two %s exits", where, kind, room, direction)
			}
			edge.To = to
			exits[direction] = edge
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

// naming reads an entity's aliases and introduction.
func naming(e *worldpb.Entity) Naming {
	var n Naming
	for _, w := range e.GetAliases().GetWords() {
		n.Aliases = append(n.Aliases, strings.Join(strings.Fields(strings.ToLower(w)), " "))
	}
	if i := e.GetIntroduction(); i != nil {
		n.Introduction = &Introduction{Name: text(i.GetName()), When: i.GetWhen()}
	}
	return n
}

// detailsRoomOnly rejects the parts of a description that only rooms
// support and things don't: a thing can have additions.
func detailsRoomOnly(d *worldpb.Description) error {
	if d.GetSummary() != nil || d.GetDetails() != nil {
		return fmt.Errorf("description summary and details are supported on rooms only")
	}
	return nil
}

// roomOnly rejects the parts of a description that only rooms support.
func roomOnly(d *worldpb.Description) error {
	if d.GetAdditions() != nil || d.GetSummary() != nil || d.GetDetails() != nil {
		return fmt.Errorf("description additions, summary and details are supported on rooms only")
	}
	return nil
}

// Verbs are the words players type for each action verb.
var Verbs = map[worldpb.Verb]string{worldpb.Verb_VERB_OPEN: "open", worldpb.Verb_VERB_USE: "use"}

// Components names the components set on an entity, in schema order.
func Components(e *worldpb.Entity) []string { return components(e) }

// Rules says, per component, what it combines with and what it needs.
func Rules() map[string]Rule {
	out := map[string]Rule{}
	all := []string{}
	for name, r := range rules {
		out[name] = Rule{With: append(slices.Clone(r.With), prototype), Requires: slices.Clone(r.Requires)}
		all = append(all, name)
	}
	slices.Sort(all)
	out[prototype] = Rule{With: all}
	return out
}

// Check reports whether a set of components is a combination the loader
// accepts, as the error it would give.
func Check(names []string) error { return check(names) }
