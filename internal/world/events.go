package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// An event is a name, the entity that caused it ($by) and named text
// arguments. Authors name their own events: a send or an ask names one,
// and the handlers it reaches say what arguments they need. The engine
// raises the events in Engine, whose arguments are fixed here, once, so
// the loader checks every handler for them the same way.

// EventType is an event the engine raises.
type EventType struct {
	Name string
	// Args are what it carries besides $by.
	Args []string
	// Source is the component of the entities that raise it at the
	// handlers whose from finds them, such as a button's pressed. Empty
	// when no handler can listen with from.
	Source string
	// Own is set when it is raised at the entity's own behaviour, handled
	// at once even mid-run, by a handler without from. OwnNeeds is the
	// component the owner must have for that, if any.
	Own      bool
	OwnNeeds string
	// Open is set when the sources add arguments of their own, such as a
	// state's values.
	Open bool
	// NotPlaces are its arguments that never name an entity.
	NotPlaces []string
}

// Engine is every event the engine raises, by name.
var Engine = map[string]EventType{
	DockedEvent:   {Name: DockedEvent, Args: []string{"dock"}, Own: true},
	UndockedEvent: {Name: UndockedEvent, Args: []string{"dock"}, Own: true},
	PressedEvent:  {Name: PressedEvent, Args: []string{"button", "value", WorksArg}, Source: "button", NotPlaces: []string{WorksArg}},
	ChangedEvent:  {Name: ChangedEvent, Args: changedArgs, Source: "state_machine", Own: true, OwnNeeds: "state_machine", Open: true, NotPlaces: []string{StateArg, FromArg, TransitionArg}},
}

// has reports whether entity id has a component.
func (w *World) has(id, component string) bool {
	e, ok := w.entities[id]
	return ok && slices.Contains(components(e), component)
}

// argValues is what each argument of an engine event raised by source
// can hold, for the arguments that can name a place. A name a source
// gives only sometimes is in partial.
func (w *World) argValues(t EventType, source string) (values map[string][]string, partial map[string]bool) {
	values, partial = map[string][]string{}, map[string]bool{}
	switch t.Name {
	case PressedEvent:
		values["button"] = []string{source}
		values["value"] = []string{w.Buttons[source]}
	case ChangedEvent:
		m := w.Machines[source]
		values[MachineArg] = []string{source}
		for _, name := range m.ValueNames() {
			for _, st := range m.States {
				if v, ok := m.Values[st][name]; ok {
					values[name] = append(values[name], v)
				} else {
					partial[name] = true
				}
			}
		}
	}
	return values, partial
}

// checkEngineHandler checks a handler for an engine event: from where
// the event allows it, sources that can raise it, only the arguments it
// carries, and every value an argument can hold where the handler moves
// to it or tests a location against it.
func (w *World) checkEngineHandler(owner string, h Handler, c *stepCheck, t EventType) error {
	var sources []string
	switch {
	case h.From == nil && !t.Own:
		return fmt.Errorf("a handler for %s needs from: the %s entities it listens to", t.Name, strings.ReplaceAll(t.Source, "_", " "))
	case h.From == nil:
		if t.OwnNeeds != "" && !w.has(owner, t.OwnNeeds) {
			return fmt.Errorf("%s has no %s; use from to hear another entity's", owner, strings.ReplaceAll(t.OwnNeeds, "_", " "))
		}
		if t.OwnNeeds != "" {
			sources = []string{owner}
		}
	case t.Source == "":
		return fmt.Errorf("only the engine raises %s, at the entity itself, so its handler can't have from", t.Name)
	default:
		if q := h.From.Query; q != "" {
			query, ok := w.Behaviours[owner].Queries[q]
			if !ok {
				return fmt.Errorf("from: unknown query %q", q)
			}
			if len(query.Params) > 0 {
				return fmt.Errorf("from: query %s has params, which from can't give", q)
			}
		}
		sources = w.Sources(owner, h)
		if len(sources) == 0 {
			return fmt.Errorf("from finds no %s", strings.ReplaceAll(t.Source, "_", " "))
		}
		for _, s := range sources {
			if !w.has(s, t.Source) {
				return fmt.Errorf("from finds %s, which has no %s", s, strings.ReplaceAll(t.Source, "_", " "))
			}
		}
	}
	// Each value an argument can hold, with the source that gives it. A
	// name some sources give only sometimes, or never, is partial.
	type given struct{ source, value string }
	values, partial := map[string][]given{}, map[string]bool{}
	gives := make([]map[string][]string, len(sources))
	for i, s := range sources {
		v, p := w.argValues(t, s)
		gives[i] = v
		for name, list := range v {
			for _, value := range list {
				values[name] = append(values[name], given{s, value})
			}
		}
		for name := range p {
			partial[name] = true
		}
	}
	for _, v := range gives {
		for name := range values {
			if _, ok := v[name]; !ok {
				partial[name] = true
			}
		}
	}
	for _, name := range Keys(c.free) {
		_, given := values[name]
		fromSource := t.Open && (given || partial[name])
		if !slices.Contains(t.Args, name) && !fromSource {
			carries := "$" + strings.Join(t.Args, ", $")
			if t.Open {
				carries += " and its sources' values"
			}
			return fmt.Errorf("%s events carry %s, not $%s", t.Name, carries, name)
		}
		if !c.moves[name] && len(c.parents[name]) == 0 {
			continue
		}
		switch {
		case slices.Contains(t.NotPlaces, name):
			return fmt.Errorf("$%s never names a place", name)
		case partial[name]:
			return fmt.Errorf("$%s is used as a place, so every source must always give it", name)
		}
		for _, v := range values[name] {
			if c.moves[name] {
				if err := w.validateChange(Change{Entity: owner, MoveTo: v.value}); err != nil {
					return fmt.Errorf("%s gives $%s %s: %w", v.source, name, strconv.Quote(v.value), err)
				}
			}
			if err := w.checkParent(c.parents[name], v.value); err != nil {
				return fmt.Errorf("%s gives $%s %s: %w", v.source, name, strconv.Quote(v.value), err)
			}
		}
	}
	return nil
}
