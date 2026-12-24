package core

import (
	"strings"
)

// resolve reads a path: a variable, then pairs of component and field
// names, such as `$from.button.car`. A field holding an entity id is
// followed to that entity; a field holding a list maps the rest of the
// path over it, leaving out Hidden entities. A missing component or
// variable gives nil.
func (g *Game) resolve(path string, vars map[string]any, depth int) any {
	tokens := strings.Split(strings.TrimPrefix(path, "$"), ".")
	v, ok := vars[tokens[0]]
	if !ok {
		return nil
	}
	rest := tokens[1:]
	if len(rest)%2 != 0 {
		return nil
	}
	for i := 0; i < len(rest); i += 2 {
		v = g.read(v, g.reg.componentName(rest[i]), rest[i+1], depth)
	}
	return v
}

func (g *Game) read(v any, component, field string, depth int) any {
	switch x := v.(type) {
	case string:
		if !g.Exists(x) {
			return nil
		}
		return g.readField(x, component, field, depth)
	case []any:
		// Mapping a path over a list of entities leaves out Hidden ones,
		// so a listed inventory never shows what is hidden.
		var out []any
		for _, item := range x {
			if e, ok := item.(string); ok && g.Has(e, cHidden) {
				continue
			}
			r := g.read(item, component, field, depth)
			if l, ok := r.([]any); ok {
				out = append(out, l...)
			} else if r != nil {
				out = append(out, r)
			}
		}
		return out
	}
	return nil
}

// value is a path's value, or the string itself when it isn't a path.
func (g *Game) value(s string, vars map[string]any) any {
	if isPath(s) {
		return g.resolve(s, vars, 0)
	}
	return s
}

// deliver appends a line to each player's stream: stream, or else the
// command stream of the player whose command started the chain and the
// world stream of everyone else.
func (g *Game) deliver(sig *Signal, players []Entity, msg, stream, style string, runs []Run) {
	for _, p := range players {
		s := stream
		if s == "" {
			s = "world"
			if p == sig.origin {
				s = "command"
			}
		}
		g.append(p, s, msg, style, runs)
	}
}

func (g *Game) playersIn(rooms map[Entity]bool) []Entity {
	var out []Entity
	for _, p := range g.With(cPlayer) {
		if room := g.roomOf(p); room != "" && rooms[room] {
			out = append(out, p)
		}
	}
	return out
}

// within finds the rooms up to n steps from room through exits that
// aren't Hidden.
func (g *Game) within(room Entity, n int) map[Entity]bool {
	seen := map[Entity]bool{}
	if room == "" {
		return seen
	}
	seen[room] = true
	frontier := []Entity{room}
	for range n {
		var next []Entity
		for _, r := range frontier {
			for _, x := range g.Contents(r) {
				if !g.Has(x, cExit) || g.Has(x, cHidden) {
					continue
				}
				to := text(g.readField(x, cExit, "to", 0))
				if to != "" && !seen[to] {
					seen[to] = true
					next = append(next, to)
				}
			}
		}
		frontier = next
	}
	return seen
}
