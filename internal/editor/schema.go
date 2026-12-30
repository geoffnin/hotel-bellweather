package editor

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/core"
)

// Schema describes the component types, and the messages and enums their
// fields use, for the editor to draw a card for each.
type Schema struct {
	Components []ComponentType      `json:"components"`
	Messages   map[string]Message   `json:"messages"`
	Enums      map[string][]EnumVal `json:"enums"`
}

// ComponentType is one component.
type ComponentType struct {
	Message
	Package string `json:"package"`
	Many    bool   `json:"many"`
}

// Message is a message's fields, with its comment from schema.proto.
type Message struct {
	Name     string  `json:"name"`
	FullName string  `json:"full_name"`
	Comment  string  `json:"comment,omitempty"`
	Fields   []Field `json:"fields"`
}

// Field is one field.
type Field struct {
	Name string `json:"name"`
	// Kind is string, bool, int, uint, float, enum, message, any or bytes.
	Kind     string `json:"kind"`
	List     bool   `json:"list,omitempty"`
	Optional bool   `json:"optional,omitempty"`
	// Map, for a map field, is its key kind; Kind is the value's.
	Map     string   `json:"map,omitempty"`
	Message string   `json:"message,omitempty"`
	Enum    string   `json:"enum,omitempty"`
	Comment string   `json:"comment,omitempty"`
	Entity  bool     `json:"entity,omitempty"`
	Needs   []string `json:"needs,omitempty"`
	Among   string   `json:"among,omitempty"`
	Owned   bool     `json:"owned,omitempty"`
	Group   bool     `json:"group,omitempty"`
}

// EnumVal is one value of an enum.
type EnumVal struct {
	Name   string `json:"name"`
	Number int32  `json:"number"`
}

func describe(s *core.Schema) *Schema {
	out := &Schema{Components: []ComponentType{}, Messages: map[string]Message{}, Enums: map[string][]EnumVal{}}
	for _, c := range s.Components() {
		out.Components = append(out.Components, ComponentType{Message: out.message(c.Desc), Package: c.Package, Many: c.Many})
	}
	return out
}

func (s *Schema) message(md protoreflect.MessageDescriptor) Message {
	m := Message{Name: string(md.Name()), FullName: string(md.FullName()), Comment: comment(md), Fields: []Field{}}
	fds := md.Fields()
	for i := range fds.Len() {
		m.Fields = append(m.Fields, s.field(fds.Get(i)))
	}
	return m
}

func (s *Schema) field(fd protoreflect.FieldDescriptor) Field {
	info := core.Field(fd)
	f := Field{
		Name: string(fd.Name()), List: fd.IsList(), Optional: fd.HasOptionalKeyword(), Comment: comment(fd),
		Entity: info.Entity, Needs: info.Needs, Among: info.Among, Owned: info.Owned, Group: info.Group,
	}
	vd := fd
	if fd.IsMap() {
		f.Map = kind(fd.MapKey())
		vd = fd.MapValue()
	}
	f.Kind = kind(vd)
	switch f.Kind {
	case "message":
		md := vd.Message()
		f.Message = string(md.FullName())
		if _, ok := s.Messages[f.Message]; !ok {
			s.Messages[f.Message] = Message{} // claim it first: messages can nest themselves
			s.Messages[f.Message] = s.message(md)
		}
	case "enum":
		ed := vd.Enum()
		f.Enum = string(ed.FullName())
		if _, ok := s.Enums[f.Enum]; !ok {
			vals := []EnumVal{}
			for i := range ed.Values().Len() {
				v := ed.Values().Get(i)
				vals = append(vals, EnumVal{Name: string(v.Name()), Number: int32(v.Number())})
			}
			s.Enums[f.Enum] = vals
		}
	}
	return f
}

func kind(fd protoreflect.FieldDescriptor) string {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return "string"
	case protoreflect.BoolKind:
		return "bool"
	case protoreflect.BytesKind:
		return "bytes"
	case protoreflect.EnumKind:
		return "enum"
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return "float"
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "uint"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		if fd.Message().FullName() == "google.protobuf.Any" {
			return "any"
		}
		return "message"
	}
	return "int"
}

// comment is the comment above a declaration in its schema.proto, as one
// paragraph per blank-line-separated block.
func comment(d protoreflect.Descriptor) string {
	loc := d.ParentFile().SourceLocations().ByDescriptor(d)
	c := strings.TrimSpace(loc.LeadingComments)
	if c == "" {
		return ""
	}
	var paras []string
	for _, p := range strings.Split(c, "\n\n") {
		var words []string
		for _, l := range strings.Split(p, "\n") {
			words = append(words, strings.TrimSpace(l))
		}
		paras = append(paras, strings.Join(words, " "))
	}
	return strings.Join(paras, "\n")
}
