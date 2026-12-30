package core

import (
	"errors"
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// The four operations. They are the only writes, and each raises its
// signals after it writes. cause is the signal being handled, which the
// new signals inherit `by` and the chain from; nil for the world.

// move puts e in a holder, or offstage when to is "". via is the exit
// used, if any.
func (g *Game) move(e, to, via Entity, cause *Signal) error {
	if !g.Exists(e) {
		return fmt.Errorf("move: no entity %q", e)
	}
	if to != "" {
		if err := g.canHold(to, e); err != nil {
			return fmt.Errorf("move %s to %s: %w", e, to, err)
		}
	}
	from := g.Holder(e)
	if from == to {
		return nil
	}
	if from != "" {
		m := g.holderToChange(from)
		fd := m.Descriptor().Fields().ByName("contents")
		l := m.Mutable(fd).List()
		for i := 0; i < l.Len(); i++ {
			if l.Get(i).String() == e {
				// protoreflect lists can only truncate, so shift the rest down.
				for j := i; j < l.Len()-1; j++ {
					l.Set(j, l.Get(j+1))
				}
				l.Truncate(l.Len() - 1)
				break
			}
		}
	}
	if to == "" {
		g.remove(e, cPlaced)
	} else {
		m := g.holderToChange(to)
		l := m.Mutable(m.Descriptor().Fields().ByName("contents")).List()
		l.Append(protoreflect.ValueOfString(e))
		p := g.comp(e, cPlaced)
		if p == nil {
			var err error
			if p, err = g.newComponent(cPlaced); err != nil {
				return err
			}
			g.put(e, p)
		}
		g.touch(e, cPlaced)
		p.Set(p.Descriptor().Fields().ByName("in"), protoreflect.ValueOfString(to))
	}
	g.record(Trace{Kind: TraceMove, Entity: e, Was: from, Value: to, Via: via})
	// A player taken along by someone else's command, as a follower is,
	// reads what their own move tells them in their command stream, as if
	// they had typed it, and the one who typed it reads theirs in the
	// world stream.
	if cause != nil && cause.origin != e && g.Has(e, cPlayer) {
		c := *cause
		c.origin = e
		cause = &c
	}
	g.raise(cause, "moved", e, map[string]any{"was": from, "to": to, "via": via})
	if from != "" {
		g.raise(cause, "left", from, map[string]any{"thing": e, "to": to, "via": via})
	}
	if to != "" {
		g.raise(cause, "entered", to, map[string]any{"thing": e, "was": from, "via": via})
	}
	if via != "" {
		g.raise(cause, "transited", via, map[string]any{"thing": e, "was": from, "to": to})
	}
	return nil
}

// canHold checks that holder can take e: its Location accepts e's kind,
// or it is an Inventory and e is Portable, and no loop would form.
func (g *Game) canHold(holder, e Entity) error {
	switch {
	case !g.Exists(holder):
		return fmt.Errorf("no entity %q", holder)
	case g.Has(holder, cLocation):
		kind := g.kind(e)
		if !slices.Contains(strs(g.raw(holder, cLocation, "accepts")), kind) {
			return fmt.Errorf("%s doesn't accept %s", holder, kind)
		}
	case g.Has(holder, cInventory):
		if !g.Has(e, cPortable) {
			return errors.New("an Inventory only holds Portable things")
		}
	default:
		return errors.New("it has no Location or Inventory")
	}
	seen := map[Entity]bool{}
	for at := holder; at != ""; at = g.Holder(at) {
		if at == e || seen[at] {
			return errors.New("it would be inside itself")
		}
		seen[at] = true
	}
	return nil
}

// kind is what a Location's accepts compares: PEOPLE have an Inventory;
// ROOMS are places, Locations that take people or rooms and aren't
// Portable; and everything else is THINGS, a cabinet that only holds
// things included.
func (g *Game) kind(e Entity) string {
	switch {
	case g.Has(e, cInventory):
		return "PEOPLE"
	case g.Has(e, cLocation) && !g.Has(e, cPortable):
		accepts := strs(g.raw(e, cLocation, "accepts"))
		if slices.Contains(accepts, "PEOPLE") || slices.Contains(accepts, "ROOMS") {
			return "ROOMS"
		}
	}
	return "THINGS"
}

// roomOf is the room e is in: e itself if it is a room, else the nearest
// holder that is.
func (g *Game) roomOf(e Entity) Entity {
	for at := e; at != ""; at = g.Holder(at) {
		if g.kind(at) == "ROOMS" {
			return at
		}
	}
	return ""
}

// attach gives e a component of a type, if it has none.
func (g *Game) attach(e Entity, component string, cause *Signal) error {
	if g.Has(e, component) {
		return nil
	}
	_, err := g.add(e, component, cause)
	return err
}

// add gives e another component of a type, even if it has one, and
// returns it. The kernel's own components are one per entity.
func (g *Game) add(e Entity, component string, cause *Signal) (*dynamicpb.Message, error) {
	m, err := g.addQuietly(e, component)
	if err != nil {
		return nil, err
	}
	if component == cTimer {
		g.startTimer(e, m)
	}
	g.record(Trace{Kind: TraceAttach, Entity: e, Component: component})
	g.raise(cause, "attached", e, map[string]any{"component": component})
	return m, nil
}

func (g *Game) addQuietly(e Entity, component string) (*dynamicpb.Message, error) {
	if !g.Exists(e) {
		return nil, fmt.Errorf("attach: no entity %q", e)
	}
	if component == cPlaced {
		return nil, errors.New("attach: only move places things")
	}
	if c := g.reg.comps[component]; c != nil && !c.many && g.Has(e, component) {
		return nil, fmt.Errorf("attach %s to %s: it has one, and %s isn't marked many", component, e, component)
	}
	if component == cLocation && g.Has(e, cInventory) || component == cInventory && g.Has(e, cLocation) {
		return nil, fmt.Errorf("attach %s to %s: an entity is a Location or an Inventory, not both", component, e)
	}
	m, err := g.newComponent(component)
	if err != nil {
		return nil, err
	}
	g.put(e, m)
	return m, nil
}

// detachOne takes one of e's components, of a type it may have several
// of.
func (g *Game) detachOne(e Entity, m *dynamicpb.Message, cause *Signal) error {
	component := string(m.Descriptor().Name())
	if !g.holds(e, m) {
		return nil
	}
	if len(g.comps[e][component]) == 1 {
		return g.detach(e, component, cause)
	}
	g.removeOne(e, m)
	g.record(Trace{Kind: TraceDetach, Entity: e, Component: component})
	g.raise(cause, "detached", e, map[string]any{"component": component})
	return nil
}

// detach takes all of e's components of a type.
func (g *Game) detach(e Entity, component string, cause *Signal) error {
	if !g.Exists(e) {
		return fmt.Errorf("detach: no entity %q", e)
	}
	if !g.Has(e, component) {
		return nil
	}
	switch component {
	case cPlaced:
		return errors.New("detach: move things offstage instead")
	case cLocation, cInventory:
		if len(g.Contents(e)) > 0 {
			return fmt.Errorf("detach %s from %s: it still holds things", component, e)
		}
	}
	g.remove(e, component)
	g.record(Trace{Kind: TraceDetach, Entity: e, Component: component})
	g.raise(cause, "detached", e, map[string]any{"component": component})
	return nil
}

// set gives a field of e's component of a type a new value, and raises
// changed only if it differs.
func (g *Game) set(e Entity, component, field string, v any, cause *Signal) error {
	m := g.comp(e, component)
	if m == nil {
		return fmt.Errorf("set: %s has no %s", e, component)
	}
	return g.setIn(e, m, field, v, cause)
}

// setIn sets a field of one of e's components.
func (g *Game) setIn(e Entity, m *dynamicpb.Message, field string, v any, cause *Signal) error {
	component := string(m.Descriptor().Name())
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(field))
	switch {
	case fd == nil:
		return fmt.Errorf("set: %s has no field %q", component, field)
	case component == cPlaced || ((component == cLocation || component == cInventory) && field == "contents"):
		return errors.New("set: only move changes where things are")
	case fd.IsMap() || fd.Message() != nil:
		return fmt.Errorf("set: %s.%s isn't a value set can write", component, field)
	case fd.IsList():
		return g.setList(e, m, fd, v, cause)
	case component == cNames && field == "name" && text(v) == "":
		return errors.New("set: Names.name can't be empty: it is what messages call it")
	}
	pv, err := toProto(fd, v)
	if err != nil {
		return fmt.Errorf("set %s.%s: %w", component, field, err)
	}
	// An optional field left out isn't the same as one set to its zero.
	if m.Has(fd) && m.Get(fd).Equal(pv) || !m.Has(fd) && !fd.HasPresence() && fd.Default().Equal(pv) {
		return nil
	}
	g.touch(e, component)
	was := g.rawMsg(m, field)
	m.Set(fd, pv)
	g.record(Trace{Kind: TraceSet, Entity: e, Component: component, Field: field, Was: traceText(was), Value: traceText(g.rawMsg(m, field))})
	if component == cTimer && field == "every_ms" {
		g.startTimer(e, m)
	}
	g.raise(cause, "changed", e, map[string]any{"component": component, "field": field})
	return nil
}

// setList gives a repeated field a new list, and raises changed only if
// it differs.
func (g *Game) setList(e Entity, m protoreflect.Message, fd protoreflect.FieldDescriptor, v any, cause *Signal) error {
	name := string(m.Descriptor().Name()) + "." + string(fd.Name())
	items, ok := v.([]any)
	if !ok {
		return fmt.Errorf("set: %s is a list: give it values", name)
	}
	l := m.NewField(fd).List()
	for _, item := range items {
		pv, err := toProto(fd, item)
		if err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
		l.Append(pv)
	}
	old := m.Get(fd).List()
	if old.Len() == l.Len() && func() bool {
		for i := range l.Len() {
			if !old.Get(i).Equal(l.Get(i)) {
				return false
			}
		}
		return true
	}() {
		return nil
	}
	g.touch(e, string(m.Descriptor().Name()))
	was := g.rawMsg(m, string(fd.Name()))
	m.Set(fd, protoreflect.ValueOfList(l))
	g.record(Trace{Kind: TraceSet, Entity: e, Component: string(m.Descriptor().Name()), Field: string(fd.Name()), Was: traceText(was), Value: traceText(g.rawMsg(m, string(fd.Name())))})
	g.raise(cause, "changed", e, map[string]any{"component": string(m.Descriptor().Name()), "field": string(fd.Name())})
	return nil
}

// Join makes a player's entity, with Player (seated after everyone who
// joined before), Names, Inventory and the four panes, and raises joined
// at the world so its systems can place them.
func (g *Game) Join(name string) Entity {
	g.ids++
	e := fmt.Sprintf("player-%d", g.ids)
	for g.Exists(e) {
		g.ids++
		e = fmt.Sprintf("player-%d", g.ids)
	}
	g.seats++
	g.newEntity(e)
	for _, c := range []string{cPlayer, cNames, cInventory, cCommandStream, cWorldStream, cSoundStream, cRoomView, cMapView} {
		m, err := g.newComponent(c)
		if err != nil {
			g.log.Error("join", "err", err)
			continue
		}
		g.put(e, m)
	}
	g.setQuietly(e, cNames, "name", name)
	g.setQuietly(e, cPlayer, "connected", true)
	g.setQuietly(e, cPlayer, "seat", g.seats)
	g.record(Trace{Kind: TraceJoin, Entity: e, Text: name})
	g.session("joined", e)
	return e
}

// SetHost marks the player who hosts the game, quietly: nothing raises.
func (g *Game) SetHost(player Entity) { g.setQuietly(player, cPlayer, "host", true) }

// Start raises started at the world, by the player who started the game,
// or by nobody ("") when the server starts it as it is made. What it tells
// that player goes to their command stream.
func (g *Game) Start(by Entity) { g.session("started", by) }

// Quit raises quit at the world for a player leaving for good.
func (g *Game) Quit(player Entity) { g.session("quit", player) }

// SetConnected records a player's connection dropping or coming back,
// which raises changed on their Player component.
func (g *Game) SetConnected(player Entity, connected bool) {
	g.begin()
	if err := g.set(player, cPlayer, "connected", connected, nil); err != nil {
		g.log.Error("connected", "err", err)
	}
	g.drain()
}

func (g *Game) session(name string, by Entity) {
	world := g.worldEntity()
	if world == "" {
		g.log.Error("no entity has the World component", "signal", name)
		return
	}
	g.begin()
	g.queue = append(g.queue, &Signal{Name: name, From: world, By: by, origin: by})
	g.drain()
}

// WorldEntity is the entity with the World component, or "".
func (g *Game) WorldEntity() Entity { return g.worldEntity() }

func (g *Game) worldEntity() Entity {
	if w := g.With(cWorld); len(w) > 0 {
		return w[0]
	}
	return ""
}

func (g *Game) setQuietly(e Entity, component, field string, v any) {
	m := g.comp(e, component)
	if m == nil {
		return
	}
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(field))
	if fd == nil {
		return
	}
	if pv, err := toProto(fd, v); err == nil {
		g.touch(e, component)
		m.Set(fd, pv)
	}
}
