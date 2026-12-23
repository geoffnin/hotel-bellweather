package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"hotel-bellweather/internal/core/corepb"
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

// holds evaluates a condition: true when every part holds.
func (g *Game) holds(c *corepb.Condition, vars map[string]any) bool {
	if c == nil {
		return true
	}
	for _, ok := range g.parts(c.GetHas(), c.GetCompare(), c.GetWhere(), c.GetAll(), c.GetAny(), c.GetNot(), c.GetNextToVisited(), vars) {
		if !ok() {
			return false
		}
	}
	return true
}

// anyHolds is true when one part of the condition holds.
func (g *Game) anyHolds(c *corepb.Condition, vars map[string]any) bool {
	for _, ok := range g.parts(c.GetHas(), c.GetCompare(), c.GetWhere(), c.GetAll(), c.GetAny(), c.GetNot(), c.GetNextToVisited(), vars) {
		if ok() {
			return true
		}
	}
	return false
}

func (g *Game) parts(has []*corepb.Has, compare []*corepb.Compare, where []*corepb.Where,
	all, anyOf, not []*corepb.Condition, next []*corepb.NextToVisited, vars map[string]any,
) []func() bool {
	var out []func() bool
	for _, n := range next {
		out = append(out, func() bool {
			return g.NextToVisited(text(g.value(n.GetPlayer(), vars)), text(g.value(n.GetRoom(), vars)))
		})
	}
	for _, h := range has {
		out = append(out, func() bool { return g.Has(text(g.value(h.GetEntity(), vars)), h.GetComponent()) })
	}
	for _, c := range compare {
		out = append(out, func() bool { return g.compare(c, vars) })
	}
	for _, w := range where {
		out = append(out, func() bool {
			e, in := text(g.value(w.GetEntity(), vars)), text(g.value(w.GetIn(), vars))
			for at := g.Holder(e); at != ""; at = g.Holder(at) {
				if at == in {
					return true
				}
			}
			return false
		})
	}
	for _, c := range all {
		out = append(out, func() bool { return g.holds(c, vars) })
	}
	for _, c := range anyOf {
		out = append(out, func() bool { return g.anyHolds(c, vars) })
	}
	for _, c := range not {
		out = append(out, func() bool { return !g.holds(c, vars) })
	}
	return out
}

func (g *Game) compare(c *corepb.Compare, vars map[string]any) bool {
	if op, ok := c.GetOp().(*corepb.Compare_Contains); ok {
		l, _ := g.value(c.GetA(), vars).([]any)
		item := text(g.value(op.Contains, vars))
		return slices.ContainsFunc(l, func(x any) bool { return text(x) == item })
	}
	a := text(g.value(c.GetA(), vars))
	var b string
	var want func(int) bool
	switch op := c.GetOp().(type) {
	case *corepb.Compare_Equals:
		b, want = op.Equals, func(n int) bool { return n == 0 }
	case *corepb.Compare_Differs:
		b, want = op.Differs, func(n int) bool { return n != 0 }
	case *corepb.Compare_Greater:
		b, want = op.Greater, func(n int) bool { return n > 0 }
	case *corepb.Compare_Less:
		b, want = op.Less, func(n int) bool { return n < 0 }
	default:
		return false
	}
	b = text(g.value(b, vars))
	x, errA := strconv.ParseInt(a, 10, 64)
	y, errB := strconv.ParseInt(b, 10, 64)
	if errA == nil && errB == nil {
		switch {
		case x < y:
			return want(-1)
		case x > y:
			return want(1)
		}
		return want(0)
	}
	return want(strings.Compare(a, b))
}

// queryHolds reports whether e passes a query, bound as `$as`.
func (g *Game) queryHolds(q *corepb.Query, as string, e Entity, vars map[string]any) bool {
	for _, c := range q.GetHas() {
		if !g.Has(e, c) {
			return false
		}
	}
	old, had := vars[as]
	vars[as] = e
	defer func() {
		if had {
			vars[as] = old
		} else {
			delete(vars, as)
		}
	}()
	for _, ok := range g.parts(nil, q.GetCompare(), q.GetWhere(), q.GetAll(), q.GetAny(), q.GetNot(), nil, vars) {
		if !ok() {
			return false
		}
	}
	return true
}

// expr is what Expr and Let have in common: a whole-number expression.
type expr interface {
	GetValue() string
	GetAdd() *corepb.Operands
	GetSub() *corepb.Operands
	GetMul() *corepb.Operands
	GetDiv() *corepb.Operands
	GetMin() *corepb.Operands
	GetMax() *corepb.Operands
	GetAbs() *corepb.Expr
}

// number evaluates an expression. Anything that isn't a whole number
// counts as 0.
func (g *Game) number(x expr, vars map[string]any) int64 {
	n := func(s string) int64 {
		v, _ := strconv.ParseInt(text(g.value(s, vars)), 10, 64)
		return v
	}
	two := func(o *corepb.Operands) (int64, int64) { return n(o.GetA()), n(o.GetB()) }
	switch {
	case x.GetAdd() != nil:
		a, b := two(x.GetAdd())
		return a + b
	case x.GetSub() != nil:
		a, b := two(x.GetSub())
		return a - b
	case x.GetMul() != nil:
		a, b := two(x.GetMul())
		return a * b
	case x.GetDiv() != nil:
		a, b := two(x.GetDiv())
		if b == 0 {
			g.log.Error("division by zero")
			return 0
		}
		return a / b
	case x.GetMin() != nil:
		a, b := two(x.GetMin())
		return min(a, b)
	case x.GetMax() != nil:
		a, b := two(x.GetMax())
		return max(a, b)
	case x.GetAbs() != nil:
		v := g.number(x.GetAbs(), vars)
		if v < 0 {
			return -v
		}
		return v
	}
	return n(x.GetValue())
}

var placeholder = regexp.MustCompile(`\{([a-z_][a-z0-9_.]*)\}`)

// render fills a text's placeholders: `{by.names.name}` is the path
// `$by.names.name`. A bare variable naming an entity gives its name.
func (g *Game) render(s string, vars map[string]any) string {
	return placeholder.ReplaceAllStringFunc(s, func(m string) string {
		path := m[1 : len(m)-1]
		v := g.resolve("$"+path, vars, 0)
		if e, ok := v.(string); ok && !strings.Contains(path, ".") && g.Exists(e) {
			if name := text(g.readField(e, cNames, "name", 0)); name != "" {
				return name
			}
		}
		return text(v)
	})
}

// tell gives text to the players an audience finds.
func (g *Game) tell(r *run, t *corepb.Tell) {
	ent := func(s string) Entity { return text(g.value(s, r.vars)) }
	to := t.GetTo()
	var players []Entity
	switch {
	case to.GetOne() != "":
		if e := ent(to.GetOne()); g.Has(e, cPlayer) {
			players = []Entity{e}
		}
	case to.GetHere() != "":
		players = g.playersIn(map[Entity]bool{g.roomOf(ent(to.GetHere())): true})
	case to.GetHeard() != "":
		players = g.playersIn(g.within(g.roomOf(ent(to.GetHeard())), int(to.GetWithin())))
	}
	except := map[Entity]bool{}
	for _, x := range to.GetExcept() {
		except[ent(x)] = true
	}
	// A told line is a sentence, so it starts with a capital, even when
	// it starts with a name such as "the lift car".
	msg := capitalize(g.render(t.GetText(), r.vars))
	var told []Entity
	for _, p := range players {
		if !except[p] {
			told = append(told, p)
		}
	}
	g.deliver(r.sig, told, msg, t.GetStream(), t.GetStyle())
}

// deliver appends a line to each player's stream: stream, or else the
// command stream of the player whose command started the chain and the
// world stream of everyone else.
func (g *Game) deliver(sig *Signal, players []Entity, msg, stream, style string) {
	for _, p := range players {
		s := stream
		if s == "" {
			s = "world"
			if p == sig.origin {
				s = "command"
			}
		}
		g.append(p, s, msg, style)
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
