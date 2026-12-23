package core

import (
	"fmt"
	"maps"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/core/corepb"
)

// checkSystem checks a system before the game runs: its signal and
// components exist, and every path names variables in scope and real
// components and fields.
func (r *Registry) checkSystem(s *system) []error {
	c := &checker{reg: r, where: fmt.Sprintf("%s: system %q", s.pkg, s.GetName())}
	if s.script != nil {
		c.where = fmt.Sprintf("%s: system %q", s.script.file, s.GetName())
	}
	sig := r.signals[s.GetOn()]
	if sig == nil {
		c.fail("no signal %q", s.GetOn())
		return c.errs
	}
	scope := map[string]bool{"self": true, "from": true, "by": true}
	fields := sig.Fields()
	for i := range fields.Len() {
		scope[string(fields.Get(i).Name())] = true
	}
	q := s.GetFor()
	if !q.GetFrom() && len(q.GetHas()) == 0 {
		c.fail("its query needs `from: true` or a component in `has`")
	}
	c.query(q, scope)
	if s.script != nil {
		return c.errs
	}
	if one := s.GetOneAtATime(); one != nil {
		c.path(one.GetPer(), scope)
		c.steps(one.GetWhenBusy(), maps.Clone(scope))
	}
	c.steps(s.GetDo(), scope)
	return c.errs
}

type checker struct {
	reg   *Registry
	where string
	errs  []error
}

func (c *checker) fail(f string, a ...any) {
	c.errs = append(c.errs, fmt.Errorf("%s: %s", c.where, fmt.Sprintf(f, a...)))
}

func (c *checker) path(s string, scope map[string]bool) {
	if isPath(s) {
		if err := c.reg.checkPath(s, scope); err != nil {
			c.fail("%v", err)
		}
	}
}

func (c *checker) component(name string) {
	if c.reg.comps[name] == nil {
		c.fail("no component %q", name)
	}
}

func (c *checker) query(q *corepb.Query, scope map[string]bool) {
	for _, h := range q.GetHas() {
		c.component(h)
	}
	c.cond(&corepb.Condition{Compare: q.GetCompare(), Where: q.GetWhere(), All: q.GetAll(), Any: q.GetAny(), Not: q.GetNot()}, scope)
}

func (c *checker) cond(x *corepb.Condition, scope map[string]bool) {
	for _, h := range x.GetHas() {
		c.path(h.GetEntity(), scope)
		c.component(h.GetComponent())
	}
	for _, cmp := range x.GetCompare() {
		c.path(cmp.GetA(), scope)
		switch op := cmp.GetOp().(type) {
		case *corepb.Compare_Equals:
			c.path(op.Equals, scope)
		case *corepb.Compare_Differs:
			c.path(op.Differs, scope)
		case *corepb.Compare_Greater:
			c.path(op.Greater, scope)
		case *corepb.Compare_Less:
			c.path(op.Less, scope)
		case *corepb.Compare_Contains:
			c.path(op.Contains, scope)
		default:
			c.fail("compare needs equals, differs, greater, less or contains")
		}
	}
	for _, w := range x.GetWhere() {
		c.path(w.GetEntity(), scope)
		c.path(w.GetIn(), scope)
	}
	for _, n := range x.GetNextToVisited() {
		c.path(n.GetPlayer(), scope)
		c.path(n.GetRoom(), scope)
	}
	for _, list := range [][]*corepb.Condition{x.GetAll(), x.GetAny(), x.GetNot()} {
		for _, sub := range list {
			c.cond(sub, scope)
		}
	}
}

func (c *checker) expr(x expr, scope map[string]bool) {
	for _, o := range []*corepb.Operands{x.GetAdd(), x.GetSub(), x.GetMul(), x.GetDiv(), x.GetMin(), x.GetMax()} {
		if o != nil {
			c.path(o.GetA(), scope)
			c.path(o.GetB(), scope)
		}
	}
	if x.GetAbs() != nil {
		c.expr(x.GetAbs(), scope)
	}
	c.path(x.GetValue(), scope)
}

func (c *checker) text(s string, scope map[string]bool) {
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		c.path("$"+m[1], scope)
	}
}

// steps checks a list of steps. Names a let or for_each brings in are in
// scope for the steps after it.
func (c *checker) steps(steps []*corepb.Step, scope map[string]bool) {
	for _, st := range steps {
		switch x := st.GetStep().(type) {
		case *corepb.Step_Move:
			c.path(x.Move.GetEntity(), scope)
			c.path(x.Move.GetTo(), scope)
			c.path(x.Move.GetVia(), scope)
		case *corepb.Step_Attach:
			c.path(x.Attach.GetEntity(), scope)
			c.component(x.Attach.GetComponent())
		case *corepb.Step_Detach:
			c.path(x.Detach.GetEntity(), scope)
			c.component(x.Detach.GetComponent())
		case *corepb.Step_Set:
			parts := strings.Split(x.Set.GetField(), ".")
			if !isPath(x.Set.GetField()) || len(parts) < 3 {
				c.fail("set: field %q must be a path ending in a component and field", x.Set.GetField())
			} else {
				c.path(x.Set.GetField(), scope)
			}
			if x.Set.GetValue() != "" && len(x.Set.GetValues()) > 0 {
				c.fail("set %s: give value or values, not both", x.Set.GetField())
			}
			c.path(x.Set.GetValue(), scope)
			for _, v := range x.Set.GetValues() {
				c.path(v, scope)
			}
		case *corepb.Step_Raise:
			if c.reg.signals[x.Raise.GetSignal()] == nil {
				c.fail("raise: no signal %q", x.Raise.GetSignal())
			}
			c.path(x.Raise.GetAt(), scope)
			for _, a := range x.Raise.GetArgs() {
				switch a.GetName() {
				case "self", "from", "by":
					c.fail("raise: an argument can't be called %s", a.GetName())
				}
				c.path(a.GetValue(), scope)
			}
		case *corepb.Step_Tell:
			to := x.Tell.GetTo()
			for _, s := range append([]string{to.GetOne(), to.GetHere(), to.GetHeard()}, to.GetExcept()...) {
				c.path(s, scope)
			}
			c.text(x.Tell.GetText(), scope)
			if s := x.Tell.GetStream(); s != "" && s != "command" && s != "world" {
				c.fail("tell: stream is command or world, not %q", s)
			}
		case *corepb.Step_When:
			c.cond(x.When.GetIf(), scope)
			c.steps(x.When.GetThen(), maps.Clone(scope))
			c.steps(x.When.GetElse(), maps.Clone(scope))
		case *corepb.Step_ForEach:
			inner := maps.Clone(scope)
			inner[x.ForEach.GetAs()] = true
			if x.ForEach.GetAs() == "" || len(x.ForEach.GetQuery().GetHas()) == 0 {
				c.fail("for_each needs `as` and a component in its query's `has`")
			}
			c.query(x.ForEach.GetQuery(), inner)
			c.steps(x.ForEach.GetDo(), inner)
		case *corepb.Step_Let:
			c.expr(x.Let, scope)
			scope[x.Let.GetName()] = true
		case *corepb.Step_Wait:
			c.expr(x.Wait.GetMs(), scope)
		case *corepb.Step_Stop:
		default:
			c.fail("an empty step")
		}
	}
}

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
		comp := r.comps[r.componentName(rest[i])]
		if comp == nil {
			return fmt.Errorf("%s: no component %q", path, rest[i])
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
