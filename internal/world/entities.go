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
// no type: what it does follows from its components. The loader checks that
// each entity's components make a combination the engine supports, and
// hands the engine one map per component.

// structural are the components that make an entity part of the world's
// layout rather than a thing in it. An entity has at most one: the rules
// don't let them combine.
var structural = []string{"world", "zone", "floor", "room", "exit", "dock", "player", "beat"}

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
	"container":   {With: []string{"workflow", "aliases", "introduction", "speech", "location", "portable", "description", "usable", "clock", "scenery", "state_machine"}},
	"world":       {With: []string{"intro", "spawn"}},
	"intro":       {With: []string{"world", "spawn"}, Requires: []string{"world"}},
	"spawn":       {With: []string{"world", "intro"}, Requires: []string{"world"}},
	"zone":        {},
	"floor":       {With: []string{"location"}, Requires: []string{"location"}},
	"exit":        {With: []string{"workflow", "usable", "description", "state_machine"}},
	"room":        {With: []string{"workflow", "usable", "location", "description", "clock", "plot", "state_machine"}, Requires: []string{"location"}},
	"dock":        {With: []string{"location", "plot"}, Requires: []string{"location", "plot"}},
	"plot":        {With: []string{"workflow", "usable", "room", "dock", "location", "description", "clock", "state_machine"}, Requires: []string{"location"}},
	"location":    {With: []string{"workflow", "aliases", "introduction", "container", "scenery", "floor", "room", "dock", "plot", "description", "clock", "portable", "usable", "speech", "button", "state_machine"}},
	"description": {With: []string{"workflow", "aliases", "introduction", "player", "container", "exit", "scenery", "room", "plot", "location", "clock", "portable", "usable", "speech", "button", "state_machine"}},
	"clock":       {With: []string{"workflow", "aliases", "introduction", "container", "speech", "portable", "scenery", "room", "plot", "location", "description", "usable", "state_machine"}},
	"portable":    {With: []string{"aliases", "introduction", "container", "speech", "clock", "location", "description", "usable", "state_machine"}},
	"scenery":     {With: []string{"workflow", "aliases", "introduction", "container", "location", "description", "usable", "clock", "button", "state_machine"}, Requires: []string{"location", "description"}},
	"usable":      {With: []string{"workflow", "aliases", "introduction", "container", "speech", "plot", "room", "exit", "scenery", "location", "description", "clock", "portable", "state_machine"}},
	"speech":      {With: []string{"workflow", "aliases", "introduction", "container", "clock", "portable", "usable", "location", "description", "state_machine"}},
	"player":      {With: []string{"description"}},
	"aliases":     {With: []string{"workflow", "introduction", "container", "location", "description", "portable", "usable", "speech", "scenery", "clock", "button", "state_machine"}},
	// A workflow changes its own entity, so not yet a portable one, which
	// players also move.
	"workflow": {With: []string{"exit", "container", "room", "plot", "location", "description", "clock", "scenery", "usable", "speech", "aliases", "introduction", "state_machine"}},
	// A button is pressed, not used, so not usable too.
	"button":       {With: []string{"location", "description", "aliases", "scenery", "introduction", "state_machine"}, Requires: []string{"location"}},
	"introduction": {With: []string{"workflow", "aliases", "container", "location", "description", "portable", "usable", "speech", "scenery", "clock", "button", "state_machine"}},
	// A beat is the author's plan of the story, never part of the world.
	"beat": {},
	// A state machine only keeps a state, so it fits any thing or place.
	"state_machine": {With: []string{"container", "exit", "room", "plot", "location", "description", "clock", "portable", "scenery", "usable", "speech", "aliases", "workflow", "button", "introduction"}},
}

var color = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type located struct {
	entity     *worldpb.Entity
	components []string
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
		table[id] = located{e, names}
		order = append(order, id)
	}

	is := func(id, component string) bool {
		e, ok := table[id]
		return ok && slices.Contains(e.components, component)
	}
	w := &World{Area: Area{
		Names: map[string]string{}, Zones: map[string]bool{}, Floors: map[string]Floor{}, Rooms: map[string]Room{}, Docks: map[string]Dock{},
		Things: map[string]bool{}, Plots: map[string]*Plot{}, Exits: map[string]bool{}, Descriptions: map[string]Description{}, Spawn: map[string]string{},
		Portable: map[string]bool{}, Scenery: map[string]bool{}, Buttons: map[string]string{}, ButtonWorksIf: map[string][]Condition{}, Speech: map[string]Speech{}, Naming: map[string]Naming{},
	}}
	w.Actions = map[string]map[string]Action{}
	w.Containers = map[string]bool{}
	w.Clocks = map[string]Clock{}
	w.Workflows = map[string]Workflow{}
	w.Machines = map[string]StateMachine{}
	w.Beats = map[string]Beat{}
	w.entities = map[string]*worldpb.Entity{}
	var worlds, players []string
	// A zone with floors is several maps, so each of its rooms must be on
	// one of them.
	floored := map[string]bool{}
	for _, id := range order {
		if l := table[id]; slices.Contains(l.components, "floor") {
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
		case is(in, "floor"):
			return table[in].entity.GetLocation().GetIn(), in, nil
		case !is(in, "zone"):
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
		l := table[id]
		e, where := l.entity, fmt.Sprintf("%s: entity %s", manifestFile, id)
		if err := checkMomentIDs(e); err != nil {
			return nil, fmt.Errorf("%s: %w", manifestFile, err)
		}
		kind := "thing"
		for _, c := range structural {
			if slices.Contains(l.components, c) {
				kind = c
			}
		}
		if len(l.components) == 0 {
			kind = ""
		}
		plotID = kind + " " + id
		switch kind {
		case "world":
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
		case "player":
			players = append(players, id)
			w.PlayerDescription = text(e.GetDescription().GetText())
		case "zone":
			if strings.TrimSpace(text(e.GetName())) == "" {
				return nil, fmt.Errorf("%s needs a name", where)
			}
			w.Zones[id] = true
		case "floor":
			zone, label := e.GetLocation().GetIn(), e.GetFloor().GetLabel()
			if !is(zone, "zone") {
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
		case "dock":
			zone, floor, err := place(e.GetLocation().GetIn())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			plot, err := plotOf(e.GetPlot(), cmp.Or(floor, zone))
			if err != nil {
				return nil, fmt.Errorf("%s %w", where, err)
			}
			if plot != nil {
				w.Plots[id] = plot
			}
			w.Docks[id] = Dock{Zone: zone, Floor: floor, Exits: map[string]Exit{},
				Arrival: text(e.GetDock().GetArrival()), Departure: text(e.GetDock().GetDeparture())}
		case "room":
			in, dock := e.GetLocation().GetIn(), ""
			if is(in, "dock") {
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
			room := Room{ForgetOnExit: e.GetRoom().GetForgetOnExit(), Zone: zone, Floor: floor, Dock: dock, Exits: map[string]Exit{}}
			plot, err := plotOf(e.GetPlot(), cmp.Or(floor, zone))
			if err != nil {
				return nil, fmt.Errorf("%s %w", where, err)
			}
			if plot != nil {
				w.Plots[id] = plot
			}
			w.Rooms[id] = room
		case "exit":
			w.Exits[id] = true
		case "beat":
			if strings.TrimSpace(text(e.GetName())) == "" {
				return nil, fmt.Errorf("%s: a beat needs a name, its title", where)
			}
			w.Beats[id] = beat(e.GetBeat())
		case "thing":
			w.Things[id] = true
			if e.GetPlot() != nil {
				return nil, fmt.Errorf("%s has plot, which needs room or dock too", where)
			}
			// A thing with no location starts offstage, until something
			// places it.
			if e.GetContainer() != nil {
				w.Containers[id] = true
			}
			in := e.GetLocation().GetIn()
			inside := e.GetPortable() != nil && table[in].entity.GetContainer() != nil
			if e.GetLocation() != nil && !is(in, "room") && !inside {
				return nil, fmt.Errorf("%s: location must name a room, not %q", where, in)
			}
			if e.GetLocation() != nil {
				w.Spawn[id] = in
			}
		}
		if name := text(e.GetName()); name != "" {
			w.Names[id] = name
		}
		if d := e.GetDescription(); d != nil {
			desc, err := loadDescription(d, l.components)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			w.Descriptions[id] = desc
		}
		if e.GetPortable() != nil {
			w.Portable[id] = true
		}
		if e.GetScenery() != nil {
			w.Scenery[id] = true
		}
		if b := e.GetButton(); b != nil {
			w.Buttons[id] = b.GetValue()
			if list := conditions(b.GetWorksIf()); len(list) > 0 {
				w.ButtonWorksIf[id] = list
			}
		}
		if speech := e.GetSpeech(); speech != nil {
			sp := Speech{Dialogue: speech.GetDialogue(), PublicReplies: speech.GetPublicReplies(), Clarification: text(speech.GetClarification())}
			for _, set := range speech.GetSets() {
				if !identifier.MatchString(set.GetName()) || sp.Sets[set.GetName()] != nil {
					return nil, fmt.Errorf("%s: speech set names must be unique identifiers, not %q", where, set.GetName())
				}
				if sp.Sets == nil {
					sp.Sets = map[string]*Speech{}
				}
				sp.Sets[set.GetName()] = &Speech{Dialogue: set.GetDialogue(), PublicReplies: sp.PublicReplies, Clarification: sp.Clarification}
			}
			w.Speech[id] = sp
		}
		if e.GetAliases() != nil || e.GetIntroduction() != nil {
			w.Naming[id] = naming(e)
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
		if m := e.GetStateMachine(); m != nil {
			machine, err := loadMachine(m)
			if err != nil {
				return nil, fmt.Errorf("%s: state machine: %w", where, err)
			}
			w.Machines[id] = machine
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
		if !slices.Contains(l.components, "exit") {
			continue
		}
		x := l.entity.GetExit()
		where := fmt.Sprintf("%s: exit %s", manifestFile, id)
		end := func(id string) bool { return is(id, "room") || is(id, "dock") }
		if !end(x.GetFrom()) || !end(x.GetTo()) || (is(x.GetFrom(), "dock") && is(x.GetTo(), "dock")) {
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

// loadDescription reads a description. Summary and details belong to
// rooms; additions to rooms and things, not to people, exits or players.
func loadDescription(d *worldpb.Description, components []string) (Description, error) {
	room := slices.Contains(components, "room")
	if !room && (d.GetSummary() != nil || d.GetDetails() != nil) {
		return Description{}, fmt.Errorf("description summary and details are supported on rooms only")
	}
	for _, c := range []string{"speech", "exit", "player"} {
		if slices.Contains(components, c) && d.GetAdditions() != nil {
			return Description{}, fmt.Errorf("description additions aren't supported with %s", c)
		}
	}
	out := Description{Text: text(d.GetText()), Summary: text(d.GetSummary())}
	for _, a := range d.GetAdditions() {
		out.Additions = append(out.Additions, Addition{When: a.GetWhen(), Text: text(a.GetText()), Conditions: conditions(a.GetConditions())})
	}
	names := map[string]bool{}
	for _, dd := range d.GetDetails() {
		detail := Detail{Text: text(dd.GetText())}
		for _, n := range dd.GetNames() {
			n = strings.Join(strings.Fields(strings.ToLower(n)), " ")
			if n == "" || names[n] {
				return Description{}, fmt.Errorf("detail names must be non-empty and unique in the room, not %q", n)
			}
			names[n] = true
			detail.Names = append(detail.Names, n)
		}
		if len(detail.Names) == 0 || strings.TrimSpace(detail.Text) == "" {
			return Description{}, fmt.Errorf("a detail needs a name and text")
		}
		out.Details = append(out.Details, detail)
	}
	return out, nil
}

// Verbs are the words players type for each action verb.
var Verbs = map[worldpb.Verb]string{worldpb.Verb_VERB_OPEN: "open", worldpb.Verb_VERB_USE: "use"}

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
