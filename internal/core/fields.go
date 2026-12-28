package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/anypb"

	"hotel-bellweather/internal/core/corepb"
)

// The kernel's field annotations, other than entity (see entityNeeds):
// owned fields only their own package's systems set, and among fields
// take their values from another place in the component.

// fieldOption reads one of the kernel's annotations on a field, or nil.
// Options compiled at run time are re-read through the generated registry
// so the extension is known.
func fieldOption(fd protoreflect.FieldDescriptor, ext protoreflect.ExtensionType) proto.Message {
	b, err := proto.Marshal(fd.Options())
	if err != nil || len(b) == 0 {
		return nil
	}
	opts := &descriptorpb.FieldOptions{}
	if (proto.UnmarshalOptions{Resolver: protoregistry.GlobalTypes}).Unmarshal(b, opts) != nil {
		return nil
	}
	if !proto.HasExtension(opts, ext) {
		return nil
	}
	return proto.GetExtension(opts, ext).(proto.Message)
}

// owned reports whether only systems in the field's own package may set
// it.
func owned(fd protoreflect.FieldDescriptor) bool { return fieldOption(fd, corepb.E_Owned) != nil }

// among is where a field's values must come from, or "".
func among(fd protoreflect.FieldDescriptor) string {
	if o, ok := fieldOption(fd, corepb.E_Among).(*corepb.AmongOptions); ok {
		return o.GetList()
	}
	return ""
}

// isAny reports whether a message is a google.protobuf.Any, which a
// component's field uses to hold components, such as a state's data.
func isAny(md protoreflect.MessageDescriptor) bool { return md.FullName() == "google.protobuf.Any" }

// anyOf reads an Any from a message of that type, whichever descriptor
// it was compiled with.
func anyOf(m protoreflect.Message) *anypb.Any {
	fs := m.Descriptor().Fields()
	return &anypb.Any{TypeUrl: m.Get(fs.ByName("type_url")).String(), Value: m.Get(fs.ByName("value")).Bytes()}
}

// checkAmongPaths checks that every among annotation on a component's
// fields, and on the messages inside it, names a place that holds strings.
func (r *Registry) checkAmongPaths() error {
	var errs []error
	for _, c := range r.comps {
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
				if p := among(fd); p != "" {
					if fd.Kind() != protoreflect.StringKind {
						errs = append(errs, fmt.Errorf("%s.%s: among is for strings", md.Name(), fd.Name()))
					} else if err := amongPath(c.desc, p); err != nil {
						errs = append(errs, fmt.Errorf("%s.%s: among %q: %w", md.Name(), fd.Name(), p, err))
					}
				}
				if m := fd.Message(); m != nil && !fd.IsMap() && !isAny(m) {
					walk(m)
				}
			}
		}
		walk(c.desc)
	}
	return joinSorted(errs)
}

// amongPath checks a path of field names from a component to strings.
func amongPath(md protoreflect.MessageDescriptor, path string) error {
	parts := strings.Split(path, ".")
	for i, p := range parts {
		fd := md.Fields().ByName(protoreflect.Name(p))
		if fd == nil {
			return fmt.Errorf("%s has no field %q", md.Name(), p)
		}
		last := i == len(parts)-1
		switch {
		case last && fd.Kind() != protoreflect.StringKind:
			return fmt.Errorf("%s.%s isn't a string", md.Name(), p)
		case !last && (fd.Message() == nil || fd.IsMap()):
			return fmt.Errorf("%s.%s isn't a message, so the path can't go on", md.Name(), p)
		}
		md = fd.Message()
	}
	return nil
}

// valuesAt is the strings at a path from a message, through lists.
func valuesAt(m protoreflect.Message, path string) []string {
	head, rest, more := strings.Cut(path, ".")
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(head))
	if fd == nil {
		return nil
	}
	if !more {
		return strs(anyList(fromProto(fd, m.Get(fd))))
	}
	var out []string
	for _, v := range list(fromProto(fd, m.Get(fd))) {
		if sub, ok := v.(protoreflect.Message); ok && sub.IsValid() {
			out = append(out, valuesAt(sub, rest)...)
		}
	}
	return out
}

// checkAmong checks the among fields in m, part of the component root:
// each value must be at its path from root.
func checkAmong(where string, root, m protoreflect.Message) []error {
	var errs []error
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if p := among(fd); p != "" {
			allowed := valuesAt(root, p)
			for _, v := range strs(anyList(fromProto(fd, m.Get(fd)))) {
				if !slices.Contains(allowed, v) {
					errs = append(errs, fmt.Errorf("%s: %s.%s is %q, which isn't one of %s (%s)", where, m.Descriptor().Name(), fd.Name(), v, p, strings.Join(allowed, ", ")))
				}
			}
		}
		if fd.Message() == nil || fd.IsMap() || isAny(fd.Message()) {
			continue
		}
		for _, v := range list(fromProto(fd, m.Get(fd))) {
			if sub, ok := v.(protoreflect.Message); ok && sub.IsValid() {
				errs = append(errs, checkAmong(where, root, sub)...)
			}
		}
	}
	return errs
}

// joinSorted joins errors in the order of their text, so a load error
// reads the same every time.
func joinSorted(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

// groupOpt is a field's group annotation: whether it names groups, and
// whether its entity joins them.
func groupOpt(fd protoreflect.FieldDescriptor) (names, joins bool) {
	o, ok := fieldOption(fd, corepb.E_Group).(*corepb.GroupOptions)
	if !ok {
		return false, false
	}
	return true, o.GetJoins()
}

// checkGroupFields checks that every group annotation is on strings.
func (r *Registry) checkGroupFields() error {
	var errs []error
	for _, c := range r.comps {
		walkFields(c.desc, func(md protoreflect.MessageDescriptor, fd protoreflect.FieldDescriptor) {
			if names, _ := groupOpt(fd); names && fd.Kind() != protoreflect.StringKind {
				errs = append(errs, fmt.Errorf("%s.%s: group is for strings", md.Name(), fd.Name()))
			}
		})
	}
	return joinSorted(errs)
}

// walkFields calls f for each field of md and of the messages inside it,
// map values included, each message once.
func walkFields(md protoreflect.MessageDescriptor, f func(protoreflect.MessageDescriptor, protoreflect.FieldDescriptor)) {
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
			f(md, fd)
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

// groupNames collects the group names in m and the messages inside it,
// map values and components held in Any fields included: those its
// entity joins, and those it only names, with where each was named. A
// group name is written out in full: a reference path is an error.
func (g *Game) groupNames(where string, m protoreflect.Message, joined map[string]bool, named map[string][]string) []error {
	var errs []error
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		at := fmt.Sprintf("%s: %s.%s", where, m.Descriptor().Name(), fd.Name())
		if names, joins := groupOpt(fd); names && !fd.IsMap() {
			for _, v := range strs(anyList(fromProto(fd, m.Get(fd)))) {
				switch {
				case v == "":
				case isPath(v):
					errs = append(errs, fmt.Errorf("%s: %q: a group is named in full, not by a reference path", at, v))
				case joins:
					joined[v] = true
				default:
					named[v] = append(named[v], at)
				}
			}
		}
		var subs []protoreflect.Message
		switch {
		case fd.IsMap():
			if fd.MapValue().Message() != nil {
				m.Get(fd).Map().Range(func(_ protoreflect.MapKey, v protoreflect.Value) bool {
					subs = append(subs, v.Message())
					return true
				})
			}
		case fd.Message() != nil:
			for _, v := range list(fromProto(fd, m.Get(fd))) {
				if sub, ok := v.(protoreflect.Message); ok {
					subs = append(subs, sub)
				}
			}
		}
		for _, sub := range subs {
			if !sub.IsValid() {
				continue
			}
			if isAny(sub.Descriptor()) {
				c, err := g.reg.unpack(anyOf(sub))
				if err != nil {
					continue // checkEntityFields reports it
				}
				sub = c
			}
			errs = append(errs, g.groupNames(where, sub, joined, named)...)
		}
	}
	return errs
}
