package editor

import (
	"encoding/json"
	"path/filepath"
	"sort"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// The JSON the UI reads. Entities use protojson with the schema's own field
// names, so the UI and the textproto files spell fields the same way.
var (
	marshal   = protojson.MarshalOptions{UseProtoNames: true}
	unmarshal = protojson.UnmarshalOptions{}
)

// State is a snapshot of the working copy.
type State struct {
	World    string `json:"world"`
	Author   string `json:"author"`
	Revision int    `json:"revision"`
	Problem  string `json:"problem"`
	// Warnings are what is wrong but doesn't stop the world loading.
	Warnings  []string      `json:"warnings"`
	Dirty     bool          `json:"dirty"`
	Entities  []EntityState `json:"entities"`
	Dialogues []string      `json:"dialogues"`
	Flags     []string      `json:"flags"`
	// Facts is the story state the world reads and sets, and where.
	Facts Facts `json:"facts"`
	// Links are every relationship between the world's objects.
	Links []Link `json:"links"`
}

// EntityState is one row of the entity table.
type EntityState struct {
	ID string `json:"id"`
	// Template is the first template the components match, for the icon;
	// "" when none does.
	Template   string   `json:"template"`
	Components []string `json:"components"`
	// Issue says why the components are not a supported combination.
	Issue  string          `json:"issue,omitempty"`
	Entity json.RawMessage `json:"entity"`
}

// State returns the working copy.
func (w *Workspace) State() (State, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := State{
		World:     filepath.Base(w.root.Name()),
		Author:    w.author,
		Revision:  w.revision,
		Problem:   w.problem,
		Warnings:  append([]string{}, w.warnings...),
		Dirty:     w.unsaved(),
		Entities:  []EntityState{},
		Dialogues: append([]string{}, w.dialogues()...),
		Flags:     []string{},
	}
	flags := map[string]bool{}
	for _, e := range w.table.GetEntities() {
		data, err := marshal.Marshal(e)
		if err != nil {
			return State{}, err
		}
		names := world.Components(e)
		if names == nil {
			names = []string{}
		}
		row := EntityState{ID: e.GetId(), Template: templateOf(names), Components: names, Entity: data}
		if err := world.Check(names); err != nil {
			row.Issue = err.Error()
		}
		for _, a := range e.GetUsable().GetActions() {
			if a.GetFlag() != "" {
				flags[a.GetFlag()] = true
			}
		}
		s.Entities = append(s.Entities, row)
	}
	for f := range flags {
		s.Flags = append(s.Flags, f)
	}
	sort.Strings(s.Flags)
	talk := w.talks(s.Dialogues)
	s.Facts = IndexFacts(w.table.GetEntities(), talk)
	s.Links = IndexLinks(w.table.GetEntities(), talk, s.Facts)
	return s, nil
}

// decodeEntity reads an entity from the UI.
func decodeEntity(data []byte) (*worldpb.Entity, error) {
	e := &worldpb.Entity{}
	if err := unmarshal.Unmarshal(data, e); err != nil {
		return nil, err
	}
	return e, nil
}

// Schema describes the Entity message so the UI can build its forms from the
// schema instead of repeating it.
type Schema struct {
	// Components are the Entity fields other than id and name, in schema
	// order.
	Components []Component              `json:"components"`
	Rules      map[string]ComponentRule `json:"rules"`
	Templates  []template               `json:"templates"`
	Messages   map[string]MessageShape  `json:"messages"`
	Enums      map[string][]string      `json:"enums"`
}

// ComponentRule is the loader's rule for a component: what it can share an
// entity with, and what it needs.
type ComponentRule struct {
	With     []string `json:"with"`
	Requires []string `json:"requires"`
}

// Component is one component field of Entity.
type Component struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

// MessageShape lists a message's fields.
type MessageShape struct {
	Fields []Field `json:"fields"`
}

// Field is one field of a message.
type Field struct {
	Name string `json:"name"`
	// Type is string, bool, int, float, enum or message.
	Type     string `json:"type"`
	Repeated bool   `json:"repeated,omitempty"`
	Optional bool   `json:"optional,omitempty"`
	Message  string `json:"message,omitempty"`
	Enum     string `json:"enum,omitempty"`
	// Ref is the schema's (ref) option: components, "flag" or "dialogue".
	Ref string `json:"ref,omitempty"`
	// Oneof names the oneof the field belongs to, if any: at most one of
	// its fields is set, such as the kind of a workflow step.
	Oneof string `json:"oneof,omitempty"`
}

// BuildSchema describes worldpb.Entity and worldpb.Dialogue.
func BuildSchema() Schema {
	ts := make([]template, len(templates))
	for i, t := range templates {
		ts[i] = t
		ts[i].Starts = append([]string{}, world.Components(t.build("place", nil))...)
	}
	s := Schema{Rules: map[string]ComponentRule{}, Templates: ts, Messages: map[string]MessageShape{}, Enums: map[string][]string{}}
	for name, r := range world.Rules() {
		s.Rules[name] = ComponentRule{With: nonNil(r.With), Requires: nonNil(r.Requires)}
	}
	entity := (&worldpb.Entity{}).ProtoReflect().Descriptor()
	var describe func(protoreflect.MessageDescriptor)
	describe = func(md protoreflect.MessageDescriptor) {
		name := string(md.FullName())
		if _, done := s.Messages[name]; done {
			return
		}
		shape := MessageShape{Fields: []Field{}}
		s.Messages[name] = shape
		fields := md.Fields()
		for i := range fields.Len() {
			f := fields.Get(i)
			out := Field{Name: string(f.Name()), Repeated: f.IsList(), Optional: f.HasOptionalKeyword()}
			if opts := f.Options(); opts != nil {
				out.Ref, _ = proto.GetExtension(opts, worldpb.E_Ref).(string)
			}
			if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() {
				out.Oneof = string(o.Name())
			}
			switch f.Kind() {
			case protoreflect.StringKind:
				out.Type = "string"
			case protoreflect.BoolKind:
				out.Type = "bool"
			case protoreflect.FloatKind, protoreflect.DoubleKind:
				out.Type = "float"
			case protoreflect.EnumKind:
				out.Type = "enum"
				out.Enum = string(f.Enum().FullName())
				vals := f.Enum().Values()
				names := []string{}
				for j := range vals.Len() {
					names = append(names, string(vals.Get(j).Name()))
				}
				s.Enums[out.Enum] = names
			case protoreflect.MessageKind:
				out.Type = "message"
				out.Message = string(f.Message().FullName())
				describe(f.Message())
			default:
				out.Type = "int"
			}
			shape.Fields = append(shape.Fields, out)
		}
		s.Messages[name] = shape
	}
	describe(entity)
	// Dialogue files are edited with the same forms as entities.
	describe((&worldpb.Dialogue{}).ProtoReflect().Descriptor())
	fields := entity.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if f.Kind() != protoreflect.MessageKind || f.Name() == "name" {
			continue
		}
		s.Components = append(s.Components, Component{Name: string(f.Name()), Message: string(f.Message().FullName())})
	}
	return s
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
