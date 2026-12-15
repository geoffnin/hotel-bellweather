package world

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Prototypes are entities with the prototype component: patterns that other
// entities name in based_on, like a Godot scene that is instanced or
// inherited. They are kept apart from the location tree: an entity inherits
// from its prototype, never from the place it is in.
//
// Inheritance is resolved when the world loads, so the engine only ever sees
// ordinary, complete entities.

// ownOnly are the parts of an entity that are never inherited: where it is,
// where it sits on the map, and whether it is a prototype itself.
var ownOnly = []string{"location", "plot", "prototype"}

// Resolve returns the entity table with every based_on merged in, in the
// same order. An entity based on a prototype starts as a copy of the
// prototype (itself resolved first), then:
//   - each component the entity sets replaces the inherited one whole,
//   - its name, if set, replaces the inherited name,
//   - components named in without are dropped,
//   - id, location, plot and the prototype marker are only ever its own.
//
// Entities that are not based on anything come back unchanged. The input is
// not modified. Ids must already be unique.
func Resolve(entities []*worldpb.Entity) ([]*worldpb.Entity, error) {
	byID := make(map[string]*worldpb.Entity, len(entities))
	for _, e := range entities {
		if _, dup := byID[e.GetId()]; !dup {
			byID[e.GetId()] = e
		}
	}
	done := map[string]*worldpb.Entity{}
	var resolve func(e *worldpb.Entity, chain []string) (*worldpb.Entity, error)
	resolve = func(e *worldpb.Entity, chain []string) (*worldpb.Entity, error) {
		id := e.GetId()
		if r, ok := done[id]; ok {
			return r, nil
		}
		if slices.Contains(chain, id) {
			return nil, fmt.Errorf("entity %s: based_on goes round in a circle: %s", chain[0], strings.Join(append(chain, id), " -> "))
		}
		if err := checkOwn(e); err != nil {
			return nil, fmt.Errorf("entity %s %w", id, err)
		}
		if e.GetBasedOn() == "" {
			done[id] = e
			return e, nil
		}
		base, ok := byID[e.GetBasedOn()]
		if !ok || base.GetPrototype() == nil {
			return nil, fmt.Errorf("entity %s is based on %q, which isn't a prototype", id, e.GetBasedOn())
		}
		inherited, err := resolve(base, append(chain, id))
		if err != nil {
			return nil, err
		}
		merged, err := merge(inherited, e)
		if err != nil {
			return nil, fmt.Errorf("entity %s %w", id, err)
		}
		done[id] = merged
		return merged, nil
	}
	out := make([]*worldpb.Entity, len(entities))
	for i, e := range entities {
		r, err := resolve(e, nil)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return out, nil
}

// checkOwn checks what an entity says about inheritance, before merging.
func checkOwn(e *worldpb.Entity) error {
	if e.GetPrototype() != nil {
		if e.GetLocation() != nil {
			return fmt.Errorf("is a prototype, so it isn't placed anywhere and can't have a location")
		}
		if e.GetPlot() != nil {
			return fmt.Errorf("is a prototype, so it isn't on a map and can't have a plot")
		}
	}
	if len(e.GetWithout()) > 0 && e.GetBasedOn() == "" {
		return fmt.Errorf("lists components in without but isn't based on a prototype")
	}
	if e.GetBasedOn() == e.GetId() && e.GetId() != "" {
		return fmt.Errorf("is based on itself")
	}
	return nil
}

// merge applies an entity's own name and components over its resolved
// prototype.
func merge(base, own *worldpb.Entity) (*worldpb.Entity, error) {
	merged := proto.Clone(base).(*worldpb.Entity)
	m, src := merged.ProtoReflect(), own.ProtoReflect()
	fields := m.Descriptor().Fields()
	for _, name := range ownOnly {
		m.Clear(fields.ByName(protoreflect.Name(name)))
	}
	merged.Id, merged.BasedOn, merged.Without = own.GetId(), "", nil
	if own.GetName() != nil {
		merged.Name = own.GetName()
	}
	for _, name := range own.GetWithout() {
		f := fields.ByName(protoreflect.Name(name))
		switch {
		case f == nil || f.Kind() != protoreflect.MessageKind || name == "name":
			return nil, fmt.Errorf("lists %q in without, which isn't a component", name)
		case slices.Contains(ownOnly, name):
			return nil, fmt.Errorf("lists %s in without, which is never inherited", name)
		case src.Has(f):
			return nil, fmt.Errorf("both sets %s and lists it in without", name)
		case !m.Has(f):
			return nil, fmt.Errorf("lists %s in without, but %s doesn't have it", name, own.GetBasedOn())
		}
		m.Clear(f)
	}
	for _, name := range components(own) {
		f := fields.ByName(protoreflect.Name(name))
		m.Set(f, src.Get(f))
	}
	return merged, nil
}
