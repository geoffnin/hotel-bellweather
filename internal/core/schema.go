package core

import (
	"io/fs"
	"log/slog"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// Schema is a world's compiled packages without its entities: what the
// world editor needs to read and write world.textproto, even while the
// entities in it don't load.
type Schema struct {
	reg *Registry
}

// LoadSchema compiles the standard packages in std and the world's own in
// its components directory, and orders their systems by the chains files.
func LoadSchema(std, world fs.FS) (*Schema, []string, error) {
	var own fs.FS
	if sub, err := fs.Sub(world, "components"); err == nil {
		own = sub
	}
	reg, all, warnings, err := loadPackages(std, own)
	if err != nil {
		return nil, nil, err
	}
	chains, err := readChains(std, world)
	if err != nil {
		return nil, nil, err
	}
	if err := reg.order(all, chains); err != nil {
		return nil, nil, err
	}
	return &Schema{reg: reg}, warnings, nil
}

// Types resolves the packages' messages, for reading and writing
// components in text or JSON.
func (s *Schema) Types() *protoregistry.Types { return s.reg.types }

// Check loads entities written as world.textproto against the packages,
// as a game would, and returns what is wrong with them.
func (s *Schema) Check(src []byte) error {
	_, err := newGame(s.reg, src, slog.New(slog.DiscardHandler))
	return err
}

// ComponentInfo describes one component type.
type ComponentInfo struct {
	Name    string
	Package string
	// Many says an entity can have several (ComponentOptions.many).
	Many bool
	Desc protoreflect.MessageDescriptor
}

// Components lists every component type, by package and then name.
func (s *Schema) Components() []ComponentInfo {
	var out []ComponentInfo
	for _, c := range s.reg.comps {
		out = append(out, ComponentInfo{Name: c.name, Package: c.pkg, Many: c.many, Desc: c.desc})
	}
	slices.SortFunc(out, func(a, b ComponentInfo) int {
		if c := strings.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// FieldInfo is what the kernel's annotations say about a field.
type FieldInfo struct {
	// Entity says the field names entities; Needs is the components they
	// must have.
	Entity bool
	Needs  []string
	// Among is the path in the component its values come from, or "".
	Among string
	// Owned says only systems in the field's own package may set it.
	Owned bool
	// Group says the field names groups; Joins says its entity joins them.
	Group, Joins bool
}

// Field reads a field's annotations.
func Field(fd protoreflect.FieldDescriptor) FieldInfo {
	needs, entity := entityNeeds(fd)
	group, joins := groupOpt(fd)
	return FieldInfo{Entity: entity, Needs: needs, Among: among(fd), Owned: owned(fd), Group: group, Joins: joins}
}
