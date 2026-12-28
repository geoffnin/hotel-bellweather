package core

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"

	"hotel-bellweather/internal/core/corepb"
)

// Tables: std/table's Table holds rows of a message the world names in
// `of`, and a field with the table option names the entity that holds
// one. The kernel checks both when a world loads, and scripts read a
// table's rows unpacked.

const cTable = "Table"

// tableOption is a field's table annotation, or nil.
func tableOption(fd protoreflect.FieldDescriptor) *corepb.TableOptions {
	o, _ := fieldOption(fd, corepb.E_Table).(*corepb.TableOptions)
	return o
}

// unpackMessage reads any message the world's packages define from an
// Any, such as a table's row. Use unpack where only a component will do.
func (r *Registry) unpackMessage(a *anypb.Any) (*dynamicpb.Message, error) {
	m, err := anypb.UnmarshalNew(a, proto.UnmarshalOptions{Resolver: r.types})
	if err != nil {
		return nil, err
	}
	dm, ok := m.(*dynamicpb.Message)
	if !ok {
		return nil, fmt.Errorf("%s isn't a message the world's packages define", a.GetTypeUrl())
	}
	return dm, nil
}

// isComponent reports whether md is a component: the message itself, not
// another package's message with the same short name.
func (r *Registry) isComponent(md protoreflect.MessageDescriptor) bool {
	c := r.comps[string(md.Name())]
	return c != nil && c.desc.FullName() == md.FullName()
}

// isTable reports whether md is std/table's Table.
func (r *Registry) isTable(md protoreflect.MessageDescriptor) bool {
	return md.Name() == cTable && r.isComponent(md)
}

// rowType is the message a table's rows are, by its full name, or nil.
func (r *Registry) rowType(of string) protoreflect.MessageDescriptor {
	mt, err := r.types.FindMessageByName(protoreflect.FullName(of))
	if err != nil {
		return nil
	}
	return mt.Descriptor()
}

// checkTableFields checks that every table annotation on a component's
// fields, and on the messages inside it, is on a string and names a
// message the packages define.
func (r *Registry) checkTableFields() error {
	var errs []error
	holders, _ := r.tableHolders()
	for _, md := range holders {
		walkFields(md, func(md protoreflect.MessageDescriptor, fd protoreflect.FieldDescriptor) {
			o := tableOption(fd)
			switch {
			case o == nil:
			case fd.Kind() != protoreflect.StringKind:
				errs = append(errs, fmt.Errorf("%s.%s: table is for strings that name an entity", md.Name(), fd.Name()))
			case o.GetOf() == "":
				errs = append(errs, fmt.Errorf("%s.%s: table needs of, the rows' message", md.Name(), fd.Name()))
			case r.rowType(o.GetOf()) == nil:
				errs = append(errs, fmt.Errorf("%s.%s: table of %q: no such message in the world's packages", md.Name(), fd.Name(), o.GetOf()))
			}
		})
	}
	return joinSorted(errs)
}

// tableHolders are the messages whose fields may name tables:
// components, signals, and the rows those tables are of, in turn. rows
// is the last of these.
func (r *Registry) tableHolders() (holders, rows []protoreflect.MessageDescriptor) {
	seen := map[protoreflect.FullName]bool{}
	var add func(md protoreflect.MessageDescriptor, row bool)
	add = func(md protoreflect.MessageDescriptor, row bool) {
		if row {
			rows = append(rows, md)
		}
		if seen[md.FullName()] {
			return
		}
		seen[md.FullName()] = true
		holders = append(holders, md)
		walkFields(md, func(_ protoreflect.MessageDescriptor, fd protoreflect.FieldDescriptor) {
			if o := tableOption(fd); o != nil {
				if m := r.rowType(o.GetOf()); m != nil {
					add(m, true)
				}
			}
		})
	}
	for _, c := range r.comps {
		add(c.desc, false)
	}
	for _, md := range r.signals {
		add(md, false)
	}
	return holders, rows
}

// walkFields calls fn for every field of md and of the messages inside
// it, map values included, each message once.
func walkFields(md protoreflect.MessageDescriptor, fn func(protoreflect.MessageDescriptor, protoreflect.FieldDescriptor)) {
	seen := map[protoreflect.FullName]bool{}
	var walk func(md protoreflect.MessageDescriptor)
	walk = func(md protoreflect.MessageDescriptor) {
		if seen[md.FullName()] {
			return
		}
		seen[md.FullName()] = true
		fields := md.Fields()
		for i := range fields.Len() {
			fd := fields.Get(i)
			fn(md, fd)
			if fd.IsMap() {
				fd = fd.MapValue()
			}
			if m := fd.Message(); m != nil && !isAny(m) {
				walk(m)
			}
		}
	}
	walk(md)
}

// checkTable checks that a Table names its rows' message and that every
// row is one.
func (g *Game) checkTable(e Entity, m protoreflect.Message) []error {
	of := text(g.rawMsg(m, "of"))
	where := fmt.Sprintf("%s: Table %q", e, text(g.rawMsg(m, "name")))
	if of == "" {
		return []error{fmt.Errorf("%s: of is empty: name the rows' message", where)}
	}
	if g.reg.rowType(of) == nil {
		return []error{fmt.Errorf("%s: of %q: no such message in the world's packages", where, of)}
	}
	var errs []error
	rows := m.Get(m.Descriptor().Fields().ByName("row")).List()
	for i := range rows.Len() {
		row, err := g.reg.unpackMessage(anyOf(rows.Get(i).Message()))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: row %d: %w", where, i+1, err))
			continue
		}
		if got := string(row.Descriptor().FullName()); got != of {
			errs = append(errs, fmt.Errorf("%s: row %d is a %s, not a %s", where, i+1, got, of))
		}
	}
	return errs
}

// table is the Table on e that a field with the table option names: its
// only one of that type, or the one with the option's name.
func (g *Game) table(e Entity, o *corepb.TableOptions) (*dynamicpb.Message, error) {
	var found []*dynamicpb.Message
	for _, m := range g.comps[e][cTable] {
		if text(g.rawMsg(m, "of")) != o.GetOf() {
			continue
		}
		if o.GetName() != "" && text(g.rawMsg(m, "name")) != o.GetName() {
			continue
		}
		found = append(found, m)
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) == 0 && o.GetName() != "":
		return nil, fmt.Errorf("%s has no table %q of %s", e, o.GetName(), o.GetOf())
	case len(found) == 0:
		return nil, fmt.Errorf("%s has no table of %s", e, o.GetOf())
	}
	return nil, fmt.Errorf("%s has %d tables of %s: give the table option a name", e, len(found), o.GetOf())
}

// rows is a table's rows, unpacked: each a message of its `of` type.
func (g *Game) rows(m protoreflect.Message) []*dynamicpb.Message {
	l := m.Get(m.Descriptor().Fields().ByName("row")).List()
	out := make([]*dynamicpb.Message, 0, l.Len())
	for i := range l.Len() {
		if row, err := g.reg.unpackMessage(anyOf(l.Get(i).Message())); err == nil {
			out = append(out, row)
		}
	}
	return out
}
