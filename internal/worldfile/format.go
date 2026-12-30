package worldfile

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"
)

// lineWidth is how long a component may be and still go on one line.
const lineWidth = 100

// Format writes one entity block in the house style of the world files:
//
//	entity {
//	  id: "foyer"
//	  component { [std.names.Names] { name: "the Foyer" } }
//	  component { [std.description.Description] {
//	    text: "…"
//	    additions { text: "…" when { on: "phone" has: ["Answered"] } }
//	  } }
//	}
//
// types resolves the messages that Any fields hold.
//
// old[i], when given, is component i as the file had it: its Lead (the
// comments above it) is kept, and its Text, if not "", is written as it
// is in place of a formatted one, for a component that hasn't changed.
func Format(id string, components []proto.Message, types *protoregistry.Types, old ...Part) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "entity {\n  id: %s\n", quote(id))
	f := formatter{types: types}
	for i, c := range components {
		if i < len(old) {
			b.WriteString(old[i].Lead)
			if old[i].Text != "" {
				b.WriteString(old[i].Text)
				continue
			}
		}
		m := c.ProtoReflect()
		head := fmt.Sprintf("  component { [%s] {", m.Descriptor().FullName())
		fields, err := f.fields(m)
		if err != nil {
			return "", err
		}
		inline := strings.Join(fields, " ")
		switch {
		case len(fields) == 0:
			b.WriteString(head + "} }\n")
		case len(head)+len(inline)+5 <= lineWidth:
			b.WriteString(head + " " + inline + " } }\n")
		default:
			b.WriteString(head + "\n")
			for _, l := range fields {
				b.WriteString("    " + l + "\n")
			}
			b.WriteString("  } }\n")
		}
	}
	b.WriteString("}\n")
	return b.String(), nil
}

type formatter struct {
	types *protoregistry.Types
}

// fields renders each set field of m inline, in declaration order. A
// repeated message field gives one entry per element.
func (f formatter) fields(m protoreflect.Message) ([]string, error) {
	var out []string
	fds := m.Descriptor().Fields()
	for i := range fds.Len() {
		fd := fds.Get(i)
		if !m.Has(fd) {
			continue
		}
		v := m.Get(fd)
		name := string(fd.Name())
		switch {
		case fd.IsMap():
			type entry struct {
				k protoreflect.MapKey
				v protoreflect.Value
			}
			var es []entry
			v.Map().Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
				es = append(es, entry{k, v})
				return true
			})
			slices.SortFunc(es, func(a, b entry) int { return cmp.Compare(a.k.String(), b.k.String()) })
			for _, e := range es {
				key, err := f.scalar(fd.MapKey(), e.k.Value())
				if err != nil {
					return nil, err
				}
				val, err := f.value(fd.MapValue(), e.v)
				if err != nil {
					return nil, err
				}
				sep := ": "
				if fd.MapValue().Kind() == protoreflect.MessageKind {
					sep = " "
				}
				out = append(out, fmt.Sprintf("%s { key: %s value%s%s }", name, key, sep, val))
			}
		case fd.IsList() && fd.Kind() == protoreflect.MessageKind:
			l := v.List()
			for j := range l.Len() {
				s, err := f.message(l.Get(j).Message())
				if err != nil {
					return nil, err
				}
				out = append(out, name+" "+s)
			}
		case fd.IsList():
			l := v.List()
			items := make([]string, l.Len())
			for j := range l.Len() {
				s, err := f.scalar(fd, l.Get(j))
				if err != nil {
					return nil, err
				}
				items[j] = s
			}
			out = append(out, name+": ["+strings.Join(items, ", ")+"]")
		default:
			s, err := f.value(fd, v)
			if err != nil {
				return nil, err
			}
			if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
				out = append(out, name+" "+s)
			} else {
				out = append(out, name+": "+s)
			}
		}
	}
	return out, nil
}

func (f formatter) value(fd protoreflect.FieldDescriptor, v protoreflect.Value) (string, error) {
	if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
		return f.message(v.Message())
	}
	return f.scalar(fd, v)
}

// message renders a message inline as { ... }; an Any shows the message
// it holds, as [type] { ... }.
func (f formatter) message(m protoreflect.Message) (string, error) {
	if m.Descriptor().FullName() == "google.protobuf.Any" {
		fds := m.Descriptor().Fields()
		url := m.Get(fds.ByName("type_url")).String()
		mt, err := f.types.FindMessageByURL(url)
		if err != nil {
			return "", fmt.Errorf("an Any holds %s, which no package defines", url)
		}
		inner := dynamicpb.NewMessage(mt.Descriptor())
		if err := (proto.UnmarshalOptions{Resolver: f.types}).Unmarshal(m.Get(fds.ByName("value")).Bytes(), inner); err != nil {
			return "", err
		}
		s, err := f.message(inner)
		if err != nil {
			return "", err
		}
		return "{ [" + url + "] " + s + " }", nil
	}
	fields, err := f.fields(m)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 {
		return "{}", nil
	}
	return "{ " + strings.Join(fields, " ") + " }", nil
}

func (f formatter) scalar(fd protoreflect.FieldDescriptor, v protoreflect.Value) (string, error) {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return quote(v.String()), nil
	case protoreflect.BytesKind:
		return quoteBytes(v.Bytes()), nil
	case protoreflect.BoolKind:
		return strconv.FormatBool(v.Bool()), nil
	case protoreflect.EnumKind:
		if ev := fd.Enum().Values().ByNumber(v.Enum()); ev != nil {
			return string(ev.Name()), nil
		}
		return strconv.Itoa(int(v.Enum())), nil
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return strconv.FormatInt(v.Int(), 10), nil
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return strconv.FormatUint(v.Uint(), 10), nil
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		x := v.Float()
		switch {
		case math.IsInf(x, 1):
			return "inf", nil
		case math.IsInf(x, -1):
			return "-inf", nil
		case math.IsNaN(x):
			return "nan", nil
		}
		bits := 64
		if fd.Kind() == protoreflect.FloatKind {
			bits = 32
		}
		return strconv.FormatFloat(x, 'g', -1, bits), nil
	}
	return "", fmt.Errorf("%s: can't write a %s", fd.FullName(), fd.Kind())
}

// quote writes a text-format string, keeping UTF-8 as it is.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			fmt.Fprintf(&b, `\%03o`, s[i])
			i++
			continue
		}
		writeRune(&b, r, s[i:i+n])
		i += n
	}
	b.WriteByte('"')
	return b.String()
}

func quoteBytes(bs []byte) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range bs {
		if c < 0x80 {
			writeRune(&b, rune(c), string(c))
		} else {
			fmt.Fprintf(&b, `\%03o`, c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func writeRune(b *strings.Builder, r rune, raw string) {
	switch r {
	case '"':
		b.WriteString(`\"`)
	case '\\':
		b.WriteString(`\\`)
	case '\n':
		b.WriteString(`\n`)
	case '\r':
		b.WriteString(`\r`)
	case '\t':
		b.WriteString(`\t`)
	default:
		if r < 0x20 || r == 0x7f {
			fmt.Fprintf(b, `\%03o`, r)
		} else {
			b.WriteString(raw)
		}
	}
}
