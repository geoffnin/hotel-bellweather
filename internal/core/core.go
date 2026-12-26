// Package core is the game engine's kernel: entities, components, the four
// operations that change them, the signals those raise, and the systems
// that run on signals. See the "Core spec: entities, components, systems"
// doc for the design.
//
// Entities are ids. Components are typed data, defined in component
// packages (a directory with a schema.proto, a systems.ts and a
// systems.textproto for its verbs) that are compiled when a world loads.
// All behaviour is in systems, written in TypeScript. The only writes are
// move, attach, detach and set, and each raises a signal.
//
// A Game is not safe for concurrent use: the server runs it on one
// goroutine.
package core

import (
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Entity is an entity's id.
type Entity = string

// The components the kernel itself reads.
const (
	cLocation  = "Location"
	cPlaced    = "Placed"
	cInventory = "Inventory"
	cPortable  = "Portable"
	cPlayer    = "Player"
	cNames     = "Names"
	cHidden    = "Hidden"
	cExit      = "Exit"
	cTimer     = "Timer"
	cWorld     = "World"
)

// Limits on chains of signals.
const (
	// maxDepth bounds a chain of signals each raised by handling the last,
	// so two systems that keep triggering each other can't hang the game.
	maxDepth = 16
	// maxSignals bounds the signals one command or timer can raise.
	maxSignals = 4096
	// maxTimers bounds the waits and ticks one Advance handles.
	maxTimers = 1024
	// maxRefDepth bounds references that point at references.
	maxRefDepth = 8
)

// Line is text for one player's stream.
type Line struct {
	Player Entity
	// Stream is "command" or "world".
	Stream string
	Text   string
	Style  string
	// Runs, when there are any, are the text in parts with styles of
	// their own, such as a topic in a line of dialogue. Text is them
	// joined.
	Runs []Run
}

// Run is a part of a line with a style of its own.
type Run struct {
	Text  string `json:"text"`
	Style string `json:"style,omitempty"`
}

// Game is a running world.
type Game struct {
	reg *Registry
	log *slog.Logger

	// comps holds each entity's components by slot: the component's type,
	// or "Type:name" for a named one (see slotOf).
	comps map[Entity]map[string]*dynamicpb.Message
	// seq is the order entities were made in, so queries are stable.
	seq  map[Entity]int
	next int
	// byComp indexes entities by component type, with how many components
	// of the type each has.
	byComp map[string]map[Entity]int

	// queue holds the signals of the command or timer being handled.
	queue []*Signal
	count int
	// timers are pending waits and Timer ticks, in the order they are due.
	timers []*timer
	tseq   int
	// timerGen counts attaches of each Timer, by timerKey, so a tick from
	// a detached Timer stops.
	timerGen map[string]int
	now      int64
	// journal records what the changes since Begin replaced.
	journal *journal

	ids int

	// scripts runs the systems from systems.ts files, if there are any.
	scripts *scriptRuntime
}

// Signal is something that happened: name, the entity it is about (from),
// what caused it (by), and its arguments.
type Signal struct {
	Name string
	From Entity
	By   Entity
	Args map[string]any

	depth int
	// origin is the player whose command started the chain, if any.
	origin Entity
}

// Now is the game's clock in milliseconds.
func (g *Game) Now() int64 { return g.now }

// Lines takes the lines told to a player since the last call from their
// CommandStream and WorldStream, command stream first.
func (g *Game) Lines(player Entity) []Line {
	var out []Line
	for _, s := range []struct{ component, stream string }{{cCommandStream, "command"}, {cWorldStream, "world"}} {
		m := g.comps[player][s.component]
		if m == nil {
			continue
		}
		g.touch(player, s.component)
		fd := m.Descriptor().Fields().ByName("lines")
		l := m.Mutable(fd).List()
		for i := range l.Len() {
			line := l.Get(i).Message()
			fs := line.Descriptor().Fields()
			l := Line{Player: player, Stream: s.stream, Text: line.Get(fs.ByName("text")).String(), Style: line.Get(fs.ByName("style")).String()}
			if rfd := fs.ByName("runs"); rfd != nil {
				runs := line.Get(rfd).List()
				for j := range runs.Len() {
					r := runs.Get(j).Message()
					rf := r.Descriptor().Fields()
					l.Runs = append(l.Runs, Run{Text: r.Get(rf.ByName("text")).String(), Style: r.Get(rf.ByName("style")).String()})
				}
			}
			out = append(out, l)
		}
		l.Truncate(0)
	}
	return out
}

// Out takes the lines told to every player, in the order they joined.
func (g *Game) Out() []Line {
	var out []Line
	for _, p := range g.With(cPlayer) {
		out = append(out, g.Lines(p)...)
	}
	return out
}

// append adds a line to one of a player's streams. A player without that
// stream doesn't get it.
func (g *Game) append(player Entity, stream, msg, style string, runs []Run) {
	c := map[string]string{"command": cCommandStream, "world": cWorldStream}[stream]
	m := g.comps[player][c]
	if m == nil {
		return
	}
	g.touch(player, c)
	l := m.Mutable(m.Descriptor().Fields().ByName("lines")).List()
	line := l.NewElement()
	fs := line.Message().Descriptor().Fields()
	line.Message().Set(fs.ByName("text"), protoreflect.ValueOfString(msg))
	if style != "" {
		line.Message().Set(fs.ByName("style"), protoreflect.ValueOfString(style))
	}
	if rfd := fs.ByName("runs"); rfd != nil && len(runs) > 0 {
		rl := line.Message().Mutable(rfd).List()
		for _, r := range runs {
			e := rl.NewElement()
			rf := e.Message().Descriptor().Fields()
			e.Message().Set(rf.ByName("text"), protoreflect.ValueOfString(r.Text))
			if r.Style != "" {
				e.Message().Set(rf.ByName("style"), protoreflect.ValueOfString(r.Style))
			}
			rl.Append(e)
		}
	}
	l.Append(line)
}

// Has reports whether e has a component of a type, named or not.
func (g *Game) Has(e Entity, component string) bool {
	return g.byComp[component][e] > 0
}

// hasSlot reports whether e has the component in one slot: a type for the
// one with no name, or "Type:name".
func (g *Game) hasSlot(e Entity, slot string) bool {
	_, ok := g.comps[e][slot]
	return ok
}

// slotOf is where an entity keeps one of its components: its type, or
// for a named one "Type:name". Names are words, so they hold no colon.
func slotOf(typ, name string) string {
	if name == "" {
		return typ
	}
	return typ + ":" + name
}

// splitSlot is a slot's component type and name.
func splitSlot(slot string) (typ, name string) {
	typ, name, _ = strings.Cut(slot, ":")
	return typ, name
}

// slotsOf lists e's slots of a component type: the one with no name
// first, then the named ones in name order.
func (g *Game) slotsOf(e Entity, typ string) []string {
	var out []string
	for slot := range g.comps[e] {
		if t, _ := splitSlot(slot); t == typ {
			out = append(out, slot)
		}
	}
	slices.Sort(out) // "Type" sorts before "Type:name"
	return out
}

// single are the components the kernel reads one of per entity, to place,
// name and show things: they can't be named.
var single = []string{cLocation, cPlaced, cInventory, cNames, cPlayer, cExit, cWorld, cCommandStream, cWorldStream, cRoomView, cMapView}

// checkName checks a component's name: a word in lowerCamelCase, on a
// component that can have one.
func checkName(typ, name string) error {
	if name == "" {
		return nil
	}
	if slices.Contains(single, typ) {
		return fmt.Errorf("%s is one per entity: it can't be named", typ)
	}
	for i, r := range name {
		lower := r >= 'a' && r <= 'z'
		later := i > 0 && (r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
		if !lower && !later {
			return fmt.Errorf("%q isn't a component name: use a word in lowerCamelCase, such as \"lock\"", name)
		}
	}
	return nil
}

// Exists reports whether e is an entity.
func (g *Game) Exists(e Entity) bool {
	_, ok := g.comps[e]
	return ok
}

// Get reads a field of one of e's components, or nil. References are
// followed.
func (g *Game) Get(e Entity, component, field string) any {
	return g.readField(e, component, field, 0)
}

// Path resolves a path such as `$self.placed.in` with $self bound to e.
func (g *Game) Path(e Entity, path string) any {
	return g.resolve(path, map[string]any{"self": e}, 0)
}

// Holder is where e is placed, or "" when offstage.
func (g *Game) Holder(e Entity) Entity {
	s, _ := g.raw(e, cPlaced, "in").(string)
	return s
}

// Contents lists what is placed in a holder, in order.
func (g *Game) Contents(e Entity) []Entity {
	m := g.holderMsg(e)
	if m == nil {
		return nil
	}
	return strs(g.rawMsg(m, "contents"))
}

// With lists the entities that have every one of the components, in the
// order they were made.
func (g *Game) With(components ...string) []Entity {
	if len(components) == 0 {
		return nil
	}
	smallest := components[0]
	for _, c := range components[1:] {
		if len(g.byComp[c]) < len(g.byComp[smallest]) {
			smallest = c
		}
	}
	var out []Entity
	for e := range g.byComp[smallest] {
		ok := true
		for _, c := range components {
			if !g.Has(e, c) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, e)
		}
	}
	g.sortBySeq(out)
	return out
}

func (g *Game) sortBySeq(es []Entity) {
	slices.SortFunc(es, func(a, b Entity) int { return g.seq[a] - g.seq[b] })
}

// newEntity makes an empty entity.
func (g *Game) newEntity(id Entity) {
	g.comps[id] = map[string]*dynamicpb.Message{}
	if g.journal != nil {
		g.journal.made[id] = true
	}
	g.seq[id] = g.next
	g.next++
}

// put stores a component in a slot without raising a signal: for loading.
func (g *Game) put(e Entity, slot string, m *dynamicpb.Message) {
	g.touch(e, slot)
	if _, had := g.comps[e][slot]; !had {
		typ, _ := splitSlot(slot)
		if g.byComp[typ] == nil {
			g.byComp[typ] = map[Entity]int{}
		}
		g.byComp[typ][e]++
	}
	g.comps[e][slot] = m
}

func (g *Game) remove(e Entity, slot string) {
	if _, had := g.comps[e][slot]; !had {
		return
	}
	g.touch(e, slot)
	delete(g.comps[e], slot)
	typ, _ := splitSlot(slot)
	if g.byComp[typ][e]--; g.byComp[typ][e] <= 0 {
		delete(g.byComp[typ], e)
	}
}

// newComponent makes a component with its default values.
func (g *Game) newComponent(name string) (*dynamicpb.Message, error) {
	c := g.reg.comps[name]
	if c == nil {
		return nil, fmt.Errorf("no component %q", name)
	}
	return dynamicpb.NewMessage(c.desc), nil
}

// holderMsg is e's Location or Inventory.
func (g *Game) holderMsg(e Entity) *dynamicpb.Message {
	if m := g.comps[e][cLocation]; m != nil {
		return m
	}
	return g.comps[e][cInventory]
}

// holderToChange is e's Location or Inventory, journaled before a change.
func (g *Game) holderToChange(e Entity) *dynamicpb.Message {
	m := g.holderMsg(e)
	if m != nil {
		g.touch(e, string(m.Descriptor().Name()))
	}
	return m
}

// raw reads a field without following references. component is a slot:
// a type, or "Type:name" for a named one.
func (g *Game) raw(e Entity, component, field string) any {
	m := g.comps[e][component]
	if m == nil {
		return nil
	}
	return g.rawMsg(m, field)
}

func (g *Game) rawMsg(m protoreflect.Message, field string) any {
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(field))
	if fd == nil {
		return nil
	}
	if fd.HasPresence() && fd.Message() == nil && !m.Has(fd) {
		// An optional field that was left out has no value, not its zero.
		return nil
	}
	return fromProto(fd, m.Get(fd))
}

// readField reads a field and follows references in it: a string that is
// a path, resolved with $self as e every time it is read.
func (g *Game) readField(e Entity, component, field string, depth int) any {
	v := g.raw(e, component, field)
	return g.follow(e, v, depth)
}

func (g *Game) follow(e Entity, v any, depth int) any {
	switch x := v.(type) {
	case string:
		if isPath(x) {
			if depth >= maxRefDepth {
				g.log.Error("reference too deep", "entity", e, "path", x)
				return nil
			}
			return g.resolve(x, map[string]any{"self": e}, depth+1)
		}
	case []any:
		var out []any
		for _, item := range x {
			r := g.follow(e, item, depth)
			if l, ok := r.([]any); ok {
				out = append(out, l...)
			} else if r != nil {
				out = append(out, r)
			}
		}
		return out
	}
	return v
}

// fromProto turns a field's value into a plain Go value: string, int64,
// float64, bool, an enum's name, a []any for a repeated field, or a
// map[string]any for a map field.
func fromProto(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	if fd.IsMap() {
		out := map[string]any{}
		v.Map().Range(func(k protoreflect.MapKey, item protoreflect.Value) bool {
			out[k.String()] = scalar(fd.MapValue(), item)
			return true
		})
		return out
	}
	if fd.IsList() {
		l := v.List()
		out := make([]any, l.Len())
		for i := range out {
			out[i] = scalar(fd, l.Get(i))
		}
		return out
	}
	return scalar(fd, v)
}

func scalar(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return v.String()
	case protoreflect.BoolKind:
		return v.Bool()
	case protoreflect.EnumKind:
		if ev := fd.Enum().Values().ByNumber(v.Enum()); ev != nil {
			return string(ev.Name())
		}
		return int64(v.Enum())
	case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind,
		protoreflect.Sint64Kind, protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		return v.Int()
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		return int64(v.Uint())
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return v.Float()
	case protoreflect.MessageKind:
		return v.Message()
	}
	return nil
}

// toProto turns a plain value into one for a field, or fails if it
// doesn't fit the field's type.
func toProto(fd protoreflect.FieldDescriptor, v any) (protoreflect.Value, error) {
	s := text(v)
	switch fd.Kind() {
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(s), nil
	case protoreflect.BoolKind:
		b, err := strconv.ParseBool(s)
		return protoreflect.ValueOfBool(b), err
	case protoreflect.EnumKind:
		if ev := fd.Enum().Values().ByName(protoreflect.Name(s)); ev != nil {
			return protoreflect.ValueOfEnum(ev.Number()), nil
		}
		return protoreflect.Value{}, fmt.Errorf("%s has no value %q", fd.Enum().Name(), s)
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		n, err := strconv.ParseInt(s, 10, 32)
		return protoreflect.ValueOfInt32(int32(n)), err
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		n, err := strconv.ParseInt(s, 10, 64)
		return protoreflect.ValueOfInt64(n), err
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		n, err := strconv.ParseUint(s, 10, 32)
		return protoreflect.ValueOfUint32(uint32(n)), err
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		n, err := strconv.ParseUint(s, 10, 64)
		return protoreflect.ValueOfUint64(n), err
	case protoreflect.FloatKind:
		f, err := strconv.ParseFloat(s, 32)
		return protoreflect.ValueOfFloat32(float32(f)), err
	case protoreflect.DoubleKind:
		f, err := strconv.ParseFloat(s, 64)
		return protoreflect.ValueOfFloat64(f), err
	}
	return protoreflect.Value{}, fmt.Errorf("can't set a %s field", fd.Kind())
}

// text is a value as text: a list is joined as "a, b and c".
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			if t := text(item); t != "" {
				parts = append(parts, t)
			}
		}
		switch len(parts) {
		case 0:
			return ""
		case 1:
			return parts[0]
		}
		return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
	return fmt.Sprint(v)
}

func strs(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, item := range l {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func isPath(s string) bool { return strings.HasPrefix(s, "$") }

// snake turns a message name into the name paths use: StateMachine is
// state_machine.
func snake(name string) string {
	var b strings.Builder
	for i, r := range name {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}
