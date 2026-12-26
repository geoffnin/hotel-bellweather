package core

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// checkPath checks that a path starts with a variable in scope and then
// names components and their fields, following only entity fields.
func (r *Registry) checkPath(path string, scope map[string]bool) error {
	tokens := strings.Split(strings.TrimPrefix(path, "$"), ".")
	if !scope[tokens[0]] {
		return fmt.Errorf("%s: no variable $%s here", path, tokens[0])
	}
	rest := tokens[1:]
	if len(rest)%2 != 0 {
		return fmt.Errorf("%s: a path is a variable, then pairs of component and field", path)
	}
	for i := 0; i < len(rest); i += 2 {
		typ, name := splitSlot(r.componentName(rest[i]))
		comp := r.comps[typ]
		if comp == nil {
			return fmt.Errorf("%s: no component %q", path, rest[i])
		}
		if err := checkName(typ, name); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		fd := comp.desc.Fields().ByName(protoreflect.Name(rest[i+1]))
		if fd == nil {
			return fmt.Errorf("%s: %s has no field %q", path, comp.name, rest[i+1])
		}
		if i+2 < len(rest) {
			if _, ok := entityNeeds(fd); !ok {
				return fmt.Errorf("%s: %s.%s doesn't name an entity, so the path can't go on", path, comp.name, fd.Name())
			}
		}
	}
	return nil
}
