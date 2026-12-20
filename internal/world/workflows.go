package world

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A workflow is behaviour owned by its entity. It reacts to events with a
// tree of steps: flow nodes (sequence, parallel, for each, when, call) that
// hold other steps, and actions that do one thing. Actions change only the
// workflow's own entity; anything else that should change gets an event,
// and its own workflow decides. That keeps one writer per entity, so the
// loader can check every write without running anything.
//
// Steps find the entities they act on through targets, and a target can
// be a query: a node of the workflow whose only job is to return the
// entities it is configured to find, worked out afresh each time a step
// asks. Activities are named steps the workflow's handlers share. Both
// are data inside the workflow component, not entities.

// StepKind is which node a step is.
type StepKind int

const (
	StepSequence StepKind = iota + 1
	StepParallel
	StepForEach
	StepWhen
	StepCall
	StepSet
	StepClear
	StepMove
	StepSay
	StepSend
	StepWait
	StepAsk
	StepDone
	StepRefuse
	StepTell
	StepLet
	StepRename
	StepSpeak
)

// Let kinds: what a let works out.
const (
	LetWhere      = "where"
	LetLevel      = "level"
	LetDifference = "difference"
	LetProduct    = "product"
)

// Step is one node of a workflow. Which fields mean anything depends on
// Kind.
type Step struct {
	Kind StepKind
	// Steps are a sequence's or parallel's children.
	Steps []*Step
	// Target is what a for each goes over, where a say is heard, or where a
	// send goes.
	Target *Target
	// As is the argument a for each binds each entity to.
	As     string
	InTurn bool
	GapMS  int64
	Each   *Step
	// Conditions, Then and Otherwise make a when.
	Conditions      []Condition
	Then, Otherwise *Step
	// Activity is what a call runs; Args are a call's or a send's values.
	Activity string
	Args     map[string]string
	// Key is the state a set or clear changes, or the dialogue set a speak
	// switches to.
	Key      string
	MoveTo   string
	Offstage bool
	Text     string
	Event    string
	WaitMS   int64
	// Wait is a wait's time as a value, such as `$time`, when WaitMS is 0.
	Wait string
	// Done and Refused are what an ask runs after its answers.
	Done, Refused *Step
	// Except is who a tell leaves out.
	Except *Target
	// Let: the name As is bound to, what kind of value (Let*), and its
	// operands A and B, or Target for where.
	Let, A, B string
}

// Target names entities: Self, an entity id, an argument, or a query.
type Target struct {
	Self               bool
	Entity, Arg, Query string
	// Args are a query's values.
	Args map[string]string
}

// Workflow is an entity's behaviour: handlers for the events sent to it.
type Workflow struct {
	// Queue keeps events that arrive during a run for when it ends;
	// otherwise they are dropped.
	Queue      bool
	Handlers   []Handler
	Queries    map[string]Query
	Activities map[string]Activity
}

// Handler runs its step for an event when its conditions hold.
type Handler struct {
	Event      string
	Conditions []Condition
	Run        *Step
	// From is what the handler listens to, for events other entities
	// raise, such as a button's pressed. Nil for events sent to it.
	From *Target
}

// Query finds the entities with all of With whose fields match Where.
type Query struct {
	With   []string
	Where  []Match
	Select string
	Params []string
}

// Match compares Component.Field with a value or `$param`; Not matches
// when they differ.
type Match struct {
	Component, Field, Equals string
	Not                      bool
}

// Activity is a shared step, run by a call.
type Activity struct {
	Params []string
	Run    *Step
}

// Engine events, raised at a room's workflow when it docks or leaves a
// dock, with the argument `dock`.
const (
	DockedEvent   = "docked"
	UndockedEvent = "undocked"
	// PressedEvent is raised by a button a player presses, at the handlers
	// whose From finds it, with the arguments `button` and `value`.
	PressedEvent = "pressed"
)

func loadArgs(list []*worldpb.Arg) map[string]string {
	out := map[string]string{}
	for _, a := range list {
		out[a.GetName()] = a.GetValue()
	}
	return out
}

func loadTarget(t *worldpb.Target) (*Target, error) {
	if t == nil {
		return nil, nil
	}
	switch of := t.GetOf().(type) {
	case *worldpb.Target_Self:
		return &Target{Self: of.Self}, nil
	case *worldpb.Target_Entity:
		return &Target{Entity: of.Entity}, nil
	case *worldpb.Target_Arg:
		return &Target{Arg: of.Arg}, nil
	case *worldpb.Target_Query:
		return &Target{Query: of.Query.GetQuery(), Args: loadArgs(of.Query.GetArgs())}, nil
	}
	return nil, fmt.Errorf("a target needs self, entity, arg or query")
}

func loadStep(p *worldpb.Step) (*Step, error) {
	if p == nil {
		return nil, fmt.Errorf("missing step")
	}
	children := func(list []*worldpb.Step) ([]*Step, error) {
		var out []*Step
		for _, c := range list {
			s, err := loadStep(c)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
	var err error
	s := &Step{}
	switch n := p.GetNode().(type) {
	case *worldpb.Step_Sequence:
		s.Kind = StepSequence
		s.Steps, err = children(n.Sequence.GetSteps())
	case *worldpb.Step_Parallel:
		s.Kind = StepParallel
		s.Steps, err = children(n.Parallel.GetSteps())
	case *worldpb.Step_ForEach:
		f := n.ForEach
		s.Kind, s.As, s.InTurn, s.GapMS = StepForEach, f.GetAs(), f.GetInTurn(), int64(f.GetGapMs())
		if s.As == "" {
			s.As = "each"
		}
		if s.Target, err = loadTarget(f.GetOver()); err == nil {
			s.Each, err = loadStep(f.GetEach())
		}
	case *worldpb.Step_When:
		s.Kind, s.Conditions = StepWhen, conditions(n.When.GetConditions())
		if s.Then, err = loadStep(n.When.GetThen()); err == nil && n.When.GetOtherwise() != nil {
			s.Otherwise, err = loadStep(n.When.GetOtherwise())
		}
	case *worldpb.Step_Call:
		s.Kind, s.Activity, s.Args = StepCall, n.Call.GetActivity(), loadArgs(n.Call.GetArgs())
	case *worldpb.Step_Set:
		s.Kind, s.Key = StepSet, n.Set
	case *worldpb.Step_Clear:
		s.Kind, s.Key = StepClear, n.Clear
	case *worldpb.Step_Move:
		s.Kind, s.MoveTo, s.Offstage = StepMove, n.Move.GetTo(), n.Move.GetOffstage()
	case *worldpb.Step_Say:
		s.Kind, s.Text = StepSay, text(n.Say.GetText())
		s.Target, err = loadTarget(n.Say.GetTo())
	case *worldpb.Step_Send:
		s.Kind, s.Event, s.Args = StepSend, n.Send.GetEvent(), loadArgs(n.Send.GetArgs())
		s.Target, err = loadTarget(n.Send.GetTo())
	case *worldpb.Step_WaitMs:
		s.Kind, s.WaitMS = StepWait, int64(n.WaitMs)
	case *worldpb.Step_Wait:
		s.Kind, s.Wait = StepWait, n.Wait
	case *worldpb.Step_Ask:
		a := n.Ask
		s.Kind, s.Event, s.Args = StepAsk, a.GetEvent(), loadArgs(a.GetArgs())
		if s.Target, err = loadTarget(a.GetTo()); err != nil {
			break
		}
		if a.GetDone() != nil {
			if s.Done, err = loadStep(a.GetDone()); err != nil {
				break
			}
		}
		if a.GetRefused() != nil {
			s.Refused, err = loadStep(a.GetRefused())
		}
	case *worldpb.Step_Done:
		s.Kind = StepDone
	case *worldpb.Step_Refuse:
		s.Kind, s.Text = StepRefuse, n.Refuse
	case *worldpb.Step_Tell:
		s.Kind, s.Text = StepTell, text(n.Tell.GetText())
		if s.Target, err = loadTarget(n.Tell.GetTo()); err == nil {
			s.Except, err = loadTarget(n.Tell.GetExcept())
		}
	case *worldpb.Step_Let:
		l := n.Let
		s.Kind, s.As = StepLet, l.GetAs()
		switch of := l.GetOf().(type) {
		case *worldpb.Let_Where:
			s.Let = LetWhere
			s.Target, err = loadTarget(of.Where)
		case *worldpb.Let_Level:
			s.Let, s.A = LetLevel, of.Level
		case *worldpb.Let_Difference:
			s.Let, s.A, s.B = LetDifference, of.Difference.GetA(), of.Difference.GetB()
		case *worldpb.Let_Product:
			s.Let, s.A, s.B = LetProduct, of.Product.GetA(), of.Product.GetB()
		default:
			err = fmt.Errorf("let %s needs a value", s.As)
		}
	case *worldpb.Step_Rename:
		s.Kind, s.Text = StepRename, text(n.Rename)
	case *worldpb.Step_Speak:
		s.Kind, s.Key = StepSpeak, n.Speak.GetSet()
	default:
		return nil, fmt.Errorf("empty step")
	}
	return s, err
}

func loadWorkflow(wf *worldpb.Workflow) (Workflow, error) {
	var out Workflow
	switch wf.GetOverlap() {
	case worldpb.Overlap_OVERLAP_UNSPECIFIED, worldpb.Overlap_OVERLAP_DROP:
	case worldpb.Overlap_OVERLAP_QUEUE:
		out.Queue = true
	default:
		return out, fmt.Errorf("unknown overlap %v", wf.GetOverlap())
	}
	if len(wf.GetHandlers()) == 0 {
		return out, fmt.Errorf("needs a handler")
	}
	out.Queries, out.Activities = map[string]Query{}, map[string]Activity{}
	for _, q := range wf.GetQueries() {
		if _, dup := out.Queries[q.GetName()]; dup || !identifier.MatchString(q.GetName()) {
			return out, fmt.Errorf("query names must be unique identifiers, not %q", q.GetName())
		}
		query, err := loadQuery(q)
		if err != nil {
			return out, fmt.Errorf("query %s: %w", q.GetName(), err)
		}
		out.Queries[q.GetName()] = query
	}
	for _, a := range wf.GetActivities() {
		if _, dup := out.Activities[a.GetName()]; dup || !identifier.MatchString(a.GetName()) {
			return out, fmt.Errorf("activity names must be unique identifiers, not %q", a.GetName())
		}
		activity, err := loadActivity(a)
		if err != nil {
			return out, fmt.Errorf("activity %s: %w", a.GetName(), err)
		}
		out.Activities[a.GetName()] = activity
	}
	for _, h := range wf.GetHandlers() {
		if !identifier.MatchString(h.GetEvent()) {
			return out, fmt.Errorf("invalid event name %q", h.GetEvent())
		}
		run, err := loadStep(h.GetRun())
		if err != nil {
			return out, fmt.Errorf("handler for %s: %w", h.GetEvent(), err)
		}
		from, err := loadTarget(h.GetFrom())
		if err != nil {
			return out, fmt.Errorf("handler for %s: from: %w", h.GetEvent(), err)
		}
		if from != nil && (from.Self || from.Arg != "") {
			return out, fmt.Errorf("handler for %s: from must name an entity or a query", h.GetEvent())
		}
		if from == nil && h.GetEvent() == PressedEvent || from != nil && h.GetEvent() != PressedEvent && h.GetEvent() != ChangedEvent {
			return out, fmt.Errorf("handler for %s: a handler for %s needs from, and only it and %s can have one", h.GetEvent(), PressedEvent, ChangedEvent)
		}
		out.Handlers = append(out.Handlers, Handler{Event: h.GetEvent(), Conditions: conditions(h.GetConditions()), Run: run, From: from})
	}
	return out, nil
}

func loadQuery(q *worldpb.Query) (Query, error) {
	out := Query{With: slices.Clone(q.GetWith()), Select: q.GetSelect(), Params: slices.Clone(q.GetParams())}
	entity := (&worldpb.Entity{}).ProtoReflect().Descriptor()
	if len(out.With) == 0 {
		return out, fmt.Errorf("needs at least one component in with")
	}
	for _, c := range out.With {
		if _, ok := rules[c]; !ok {
			return out, fmt.Errorf("unknown component %q", c)
		}
	}
	for _, p := range out.Params {
		if !identifier.MatchString(p) {
			return out, fmt.Errorf("invalid param %q", p)
		}
	}
	field := func(path string, kinds ...protoreflect.Kind) (string, string, error) {
		component, name, _ := strings.Cut(path, ".")
		if !slices.Contains(out.With, component) {
			return "", "", fmt.Errorf("field %q must belong to a component in with", path)
		}
		f := entity.Fields().ByName(protoreflect.Name(component)).Message().Fields().ByName(protoreflect.Name(name))
		if f == nil || f.IsList() || f.IsMap() || !slices.Contains(kinds, f.Kind()) {
			return "", "", fmt.Errorf("%q is not a field that can be compared", path)
		}
		return component, name, nil
	}
	scalars := []protoreflect.Kind{protoreflect.StringKind, protoreflect.BoolKind, protoreflect.Int32Kind, protoreflect.EnumKind}
	for _, m := range q.GetWhere() {
		component, name, err := field(m.GetField(), scalars...)
		if err != nil {
			return out, err
		}
		if p, ok := strings.CutPrefix(m.GetEquals(), "$"); ok && !slices.Contains(out.Params, p) {
			return out, fmt.Errorf("%s isn't one of the params", m.GetEquals())
		}
		out.Where = append(out.Where, Match{component, name, m.GetEquals(), m.GetNot()})
	}
	if out.Select != "" {
		if _, _, err := field(out.Select, protoreflect.StringKind); err != nil {
			return out, err
		}
	}
	return out, nil
}

func loadActivity(a *worldpb.Activity) (Activity, error) {
	out := Activity{Params: slices.Clone(a.GetParams())}
	for _, p := range out.Params {
		if !identifier.MatchString(p) {
			return out, fmt.Errorf("invalid param %q", p)
		}
	}
	var err error
	out.Run, err = loadStep(a.GetRun())
	return out, err
}

// Find returns the entities a query finds with these values for its
// params, in the order of the world file.
func (w *World) Find(query Query, args map[string]string) []string {
	return w.FindLive(query, args, nil)
}

// FindLive is Find with some field values coming from a running game:
// live, when it reports ok, gives an entity's value of component.field.
func (w *World) FindLive(query Query, args map[string]string, live func(id, component, field string) (string, bool)) []string {
	// Filtering and select read a field the same way: live when the game
	// has it, else from the world file.
	value := func(id string, m protoreflect.Message, component, field string) string {
		if live != nil {
			if v, ok := live(id, component, field); ok {
				return v
			}
		}
		return fieldValue(m, component, field)
	}
	var out []string
	for _, id := range w.entityOrder {
		m := w.entities[id].ProtoReflect()
		fields := m.Descriptor().Fields()
		match := true
		for _, c := range query.With {
			match = match && m.Has(fields.ByName(protoreflect.Name(c)))
		}
		for _, cond := range query.Where {
			if !match {
				break
			}
			want := cond.Equals
			if p, ok := strings.CutPrefix(want, "$"); ok {
				want = args[p]
			}
			match = (value(id, m, cond.Component, cond.Field) == want) != cond.Not
		}
		if !match {
			continue
		}
		if query.Select == "" {
			out = append(out, id)
		} else if c, f, _ := strings.Cut(query.Select, "."); value(id, m, c, f) != "" {
			out = append(out, value(id, m, c, f))
		}
	}
	return out
}

// fieldValue is a component's field as text: an enum by its name.
func fieldValue(m protoreflect.Message, component, field string) string {
	c := m.Get(m.Descriptor().Fields().ByName(protoreflect.Name(component))).Message()
	f := c.Descriptor().Fields().ByName(protoreflect.Name(field))
	v := c.Get(f)
	if f.Kind() == protoreflect.EnumKind {
		return string(f.Enum().Values().ByNumber(v.Enum()).Name())
	}
	return v.String()
}

// collectWorkflowStates records the state keys workflows set on their own
// entities, through activities too, so conditions anywhere can read them.
func (w *World) collectWorkflowStates(states map[stateKey]bool) {
	for id, wf := range w.Workflows {
		for _, h := range wf.Handlers {
			wf.walk(h.Run, map[string]bool{}, func(s *Step) {
				if s.Kind == StepSet {
					states[stateKey{id, s.Key}] = true
				}
			})
		}
	}
}

// walk visits every step under s, following calls into activities once.
func (wf Workflow) walk(s *Step, called map[string]bool, visit func(*Step)) {
	if s == nil {
		return
	}
	visit(s)
	for _, c := range s.Steps {
		wf.walk(c, called, visit)
	}
	wf.walk(s.Each, called, visit)
	wf.walk(s.Then, called, visit)
	wf.walk(s.Otherwise, called, visit)
	wf.walk(s.Done, called, visit)
	wf.walk(s.Refused, called, visit)
	if s.Kind == StepCall && !called[s.Activity] {
		called[s.Activity] = true
		if a, ok := wf.Activities[s.Activity]; ok {
			wf.walk(a.Run, called, visit)
		}
	}
}

// stepCheck checks a step tree of one owner's workflow.
type stepCheck struct {
	w      *World
	wf     Workflow
	states map[stateKey]bool
	owner  string
	// free are the `$names` the tree uses that it doesn't bind itself,
	// moves those of them that say where the owner moves to, and parents
	// those that conditions test a location against, with the entities
	// they test.
	free, moves map[string]bool
	parents     map[string][]string
}

func newCheck(w *World, states map[stateKey]bool, owner string) *stepCheck {
	return &stepCheck{w: w, wf: w.Workflows[owner], states: states, owner: owner, free: map[string]bool{}, moves: map[string]bool{}, parents: map[string][]string{}}
}

func (c *stepCheck) name(value string, bound map[string]bool) (string, bool) {
	name, ok := strings.CutPrefix(value, "$")
	if ok && !bound[name] {
		c.free[name] = true
	}
	return name, ok
}

func (c *stepCheck) conditions(list []Condition, bound map[string]bool) error {
	var rest []Condition
	for _, cond := range list {
		if cond.Value != "" || cond.Equals != "" {
			if cond.Value == "" || cond.Equals == "" || cond.Entity != "" || cond.State != "" || cond.In != "" || cond.Running != "" || cond.Is != "" {
				return fmt.Errorf("a compare condition needs value and equals, and nothing else")
			}
			for _, v := range []string{cond.Value, cond.Equals} {
				if name, ok := c.name(v, bound); ok && !identifier.MatchString(name) {
					return fmt.Errorf("compare: invalid argument %s", v)
				}
			}
			continue
		}
		name, ok := c.name(cond.In, bound)
		if !ok {
			rest = append(rest, cond)
			continue
		}
		if cond.State != "" || cond.Running != "" || cond.Is != "" || !identifier.MatchString(name) || !c.w.locatable(cond.Entity) {
			return fmt.Errorf("invalid argument condition on %s", cond.Entity)
		}
		if !bound[name] {
			c.parents[name] = append(c.parents[name], cond.Entity)
		}
	}
	return c.w.checkConditions(c.states, c.owner, rest)
}

func (c *stepCheck) target(t *Target, bound map[string]bool) error {
	switch {
	case t == nil:
		return fmt.Errorf("needs a target")
	case t.Self:
	case t.Entity != "":
		if !c.w.exists(t.Entity) {
			return fmt.Errorf("unknown entity %q", t.Entity)
		}
	case t.Arg != "":
		c.name("$"+t.Arg, bound)
	case t.Query != "":
		q, ok := c.wf.Queries[t.Query]
		if !ok {
			return fmt.Errorf("unknown query %q", t.Query)
		}
		return c.args(t.Args, q.Params, bound, "query "+t.Query)
	default:
		return fmt.Errorf("needs a target")
	}
	return nil
}

// args checks values given for params: every param, nothing else.
func (c *stepCheck) args(args map[string]string, params []string, bound map[string]bool, what string) error {
	for _, p := range params {
		if args[p] == "" {
			return fmt.Errorf("%s needs a value for %s", what, p)
		}
	}
	for name, value := range args {
		if !slices.Contains(params, name) {
			return fmt.Errorf("%s has no param %s", what, name)
		}
		c.name(value, bound)
	}
	return nil
}

func (c *stepCheck) step(s *Step, bound map[string]bool) error {
	change := c.w.validateChange
	switch s.Kind {
	case StepSequence:
		// A let names a value for the steps after it in its own sequence,
		// and nowhere else.
		inner := maps.Clone(bound)
		for _, child := range s.Steps {
			if err := c.step(child, inner); err != nil {
				return err
			}
		}
	case StepParallel:
		// Branches run side by side, so none sees another's names.
		for _, child := range s.Steps {
			if err := c.step(child, maps.Clone(bound)); err != nil {
				return err
			}
		}
	case StepForEach:
		if err := c.target(s.Target, bound); err != nil {
			return err
		}
		if !identifier.MatchString(s.As) || s.GapMS < 0 || (s.GapMS > 0 && !s.InTurn) {
			return fmt.Errorf("for_each needs a valid as, and a gap only when in turn")
		}
		inner := map[string]bool{s.As: true}
		for k := range bound {
			inner[k] = true
		}
		return c.step(s.Each, inner)
	case StepWhen:
		if err := c.conditions(s.Conditions, bound); err != nil {
			return err
		}
		if err := c.step(s.Then, maps.Clone(bound)); err != nil {
			return err
		}
		if s.Otherwise != nil {
			return c.step(s.Otherwise, maps.Clone(bound))
		}
	case StepCall:
		a, ok := c.wf.Activities[s.Activity]
		if !ok {
			return fmt.Errorf("unknown activity %q", s.Activity)
		}
		if err := c.args(s.Args, a.Params, bound, "activity "+s.Activity); err != nil {
			return err
		}
		// A param the activity moves to is a move of the caller's too.
		// A param the activity moves to or tests a location against
		// constrains the caller's value the same way.
		use := c.activityUse(s.Activity)
		for param, value := range s.Args {
			name, ok := strings.CutPrefix(value, "$")
			if ok {
				if !bound[name] {
					c.moves[name] = c.moves[name] || use.moves[param]
					c.parents[name] = append(c.parents[name], use.parents[param]...)
				}
				continue
			}
			if use.moves[param] {
				if err := change(Change{Entity: c.owner, MoveTo: value}); err != nil {
					return fmt.Errorf("activity %s, %s: %w", s.Activity, param, err)
				}
			}
			if err := c.w.checkParent(use.parents[param], value); err != nil {
				return fmt.Errorf("activity %s, %s: %w", s.Activity, param, err)
			}
		}
	case StepSet:
		if !identifier.MatchString(s.Key) {
			return fmt.Errorf("invalid state %q", s.Key)
		}
		return change(Change{Entity: c.owner, Set: s.Key})
	case StepClear:
		if !c.states[stateKey{c.owner, s.Key}] {
			return fmt.Errorf("cannot clear unknown state %s.%s", c.owner, s.Key)
		}
		return change(Change{Entity: c.owner, Clear: s.Key})
	case StepMove:
		if (s.MoveTo == "") == !s.Offstage {
			return fmt.Errorf("a move needs either to or offstage")
		}
		if name, ok := c.name(s.MoveTo, bound); ok {
			if !bound[name] {
				c.moves[name] = true
			}
			// Each sender's value is checked as a move of the owner.
			return change(Change{Entity: c.owner, Remove: true})
		}
		return change(Change{Entity: c.owner, MoveTo: s.MoveTo, Remove: s.Offstage})
	case StepSay:
		if strings.TrimSpace(s.Text) == "" {
			return fmt.Errorf("say needs text")
		}
		if s.Target != nil {
			return c.target(s.Target, bound)
		}
	case StepSend:
		if !identifier.MatchString(s.Event) {
			return fmt.Errorf("invalid event name %q", s.Event)
		}
		if err := c.target(s.Target, bound); err != nil {
			return err
		}
		for name, value := range s.Args {
			if !identifier.MatchString(name) || value == "" {
				return fmt.Errorf("invalid argument %s=%q", name, value)
			}
			c.name(value, bound)
		}
	case StepWait:
		if s.Wait != "" {
			return c.duration(s.Wait, bound)
		}
		if s.WaitMS <= 0 {
			return fmt.Errorf("wait_ms must be positive")
		}
	case StepAsk:
		if !identifier.MatchString(s.Event) {
			return fmt.Errorf("invalid event name %q", s.Event)
		}
		if err := c.target(s.Target, bound); err != nil {
			return err
		}
		for name, value := range s.Args {
			if !identifier.MatchString(name) || value == "" {
				return fmt.Errorf("invalid argument %s=%q", name, value)
			}
			c.name(value, bound)
		}
		if s.Done != nil {
			if err := c.step(s.Done, maps.Clone(bound)); err != nil {
				return err
			}
		}
		if s.Refused != nil {
			// The refused branch also hears why: the first refusal's reason.
			inner := maps.Clone(bound)
			inner[WhyArg] = true
			if err := c.step(s.Refused, inner); err != nil {
				return err
			}
		}
	case StepTell:
		if strings.TrimSpace(s.Text) == "" {
			return fmt.Errorf("tell needs text")
		}
		if err := c.target(s.Target, bound); err != nil {
			return err
		}
		if s.Except != nil {
			if err := c.target(s.Except, bound); err != nil {
				return err
			}
		}
		for _, m := range placeholder.FindAllStringSubmatch(s.Text, -1) {
			c.name("$"+m[1], bound)
		}
	case StepRename:
		if strings.TrimSpace(s.Text) == "" || !c.w.thing(c.owner) {
			return fmt.Errorf("rename needs a name, and only a thing can be renamed")
		}
	case StepSpeak:
		sp, ok := c.w.Speech[c.owner]
		if !ok {
			return fmt.Errorf("speak needs speech on %s", c.owner)
		}
		if s.Key != "" && sp.Sets[s.Key] == nil {
			return fmt.Errorf("speak: %s has no dialogue set %q", c.owner, s.Key)
		}
	case StepLet:
		if !identifier.MatchString(s.As) {
			return fmt.Errorf("let needs a valid name, not %q", s.As)
		}
		var err error
		switch s.Let {
		case LetWhere:
			err = c.target(s.Target, bound)
		case LetLevel:
			if _, ok := c.name(s.A, bound); !ok && !c.w.exists(s.A) {
				err = fmt.Errorf("let %s: level of unknown entity %q", s.As, s.A)
			}
		default:
			if err = c.number(s.A, bound, "let "+s.As); err == nil {
				err = c.number(s.B, bound, "let "+s.As)
			}
		}
		if err != nil {
			return err
		}
		// The name holds for the steps after it.
		bound[s.As] = true
	}
	return nil
}

// ByArg is the argument every event carries: the entity that caused it.
const ByArg = "by"

// WorksArg is the argument a pressed event carries to say whether the
// button's works_if conditions hold: "true" or "false".
const WorksArg = "works"

// WhyArg is what an ask's refused branch hears: the reason given.
const WhyArg = "why"

// placeholder is `{name}` in a tell's text.
var placeholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// MaxWaitMS is the longest a wait worked out from a value lasts: a week.
const MaxWaitMS = 7 * 24 * 60 * 60 * 1000

// number checks a value that must be a number: a literal, or an argument.
func (c *stepCheck) number(value string, bound map[string]bool, what string) error {
	if _, ok := c.name(value, bound); ok {
		return nil
	}
	if n, err := strconv.ParseFloat(value, 64); err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return fmt.Errorf("%s: %q is not a number", what, value)
	}
	return nil
}

// duration checks a wait given as a value: a number, and for a literal,
// more than 0 ms and no more than MaxWaitMS.
func (c *stepCheck) duration(value string, bound map[string]bool) error {
	if err := c.number(value, bound, "wait"); err != nil || strings.HasPrefix(value, "$") {
		return err
	}
	if n, _ := strconv.ParseFloat(value, 64); n < 1 || n > MaxWaitMS {
		return fmt.Errorf("wait: %s ms must be from 1 to %d", value, MaxWaitMS)
	}
	return nil
}

// locatable reports whether a location condition can test id: things and
// moving rooms are the entities whose location changes.
func (w *World) locatable(id string) bool {
	return w.thing(id) || w.Rooms[id].Dock != ""
}

func (w *World) exists(id string) bool {
	_, ok := w.entities[id]
	return ok
}

// handlerUse is what a handler needs from the senders of its event.
type handlerUse struct {
	free, moves map[string]bool
	parents     map[string][]string
}

// checkParent reports whether every entity can be in parent.
func (w *World) checkParent(entities []string, parent string) error {
	for _, e := range entities {
		if !w.validParent(e, parent) {
			return fmt.Errorf("%s can't be in %q", e, parent)
		}
	}
	return nil
}

func (w *World) validateWorkflows(states map[stateKey]bool) error {
	for _, id := range Keys(w.Workflows) {
		wf := w.Workflows[id]
		for _, name := range Keys(wf.Activities) {
			a := wf.Activities[name]
			// An activity can't call itself, however indirectly.
			if wf.calls(a.Run, name) {
				return fmt.Errorf("workflow %s: activity %s calls itself", id, name)
			}
		}
		for _, name := range Keys(wf.Activities) {
			a := wf.Activities[name]
			c := newCheck(w, states, id)
			if err := c.step(a.Run, map[string]bool{}); err != nil {
				return fmt.Errorf("workflow %s, activity %s: %w", id, name, err)
			}
			for arg := range c.free {
				if !slices.Contains(a.Params, arg) {
					return fmt.Errorf("workflow %s: activity %s uses $%s, which isn't one of its params", id, name, arg)
				}
			}
		}
	}
	needs := map[[2]string][]handlerUse{}
	for _, id := range Keys(w.Workflows) {
		for _, h := range w.Workflows[id].Handlers {
			where := fmt.Sprintf("workflow %s, handler for %s", id, h.Event)
			c := newCheck(w, states, id)
			// Every event says who caused it: $by is always there,
			// empty for the engine's own events.
			if err := c.conditions(h.Conditions, map[string]bool{ByArg: true}); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if err := c.step(h.Run, map[string]bool{ByArg: true}); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if h.Event == DockedEvent || h.Event == UndockedEvent {
				for name := range c.free {
					if name != "dock" {
						return fmt.Errorf("%s: %s events carry only $dock, not $%s", where, h.Event, name)
					}
				}
			}
			if h.Event == ChangedEvent {
				if err := w.checkChanged(id, h, c); err != nil {
					return fmt.Errorf("%s: %w", where, err)
				}
				continue
			}
			if h.From != nil {
				if err := w.checkPressed(id, h, c); err != nil {
					return fmt.Errorf("%s: %w", where, err)
				}
			}
			if h.From != nil {
				// Only a button's press reaches it: a direct send must
				// find a handler without from.
				continue
			}
			needs[[2]string{id, h.Event}] = append(needs[[2]string{id, h.Event}], handlerUse{c.free, c.moves, c.parents})
		}
	}
	// A send straight to an entity must reach a handler, with every
	// argument the handler uses. Sends through a query or an argument
	// reach whatever they find at run time, and entities without a handler
	// for the event ignore it.
	check := func(from string, s *Step) error {
		if (s.Kind != StepSend && s.Kind != StepAsk) || s.Target == nil || s.Target.Entity == "" {
			return nil
		}
		to := s.Target.Entity
		if s.Event == ChangedEvent {
			return fmt.Errorf("%s sends %s, which only a state machine raises", from, ChangedEvent)
		}
		if m, ok := w.Machines[to]; ok && m.Takes(s.Event) {
			// The machine takes it before any workflow could.
			return w.checkMachineSend(from, to, s)
		}
		handlers, ok := needs[[2]string{to, s.Event}]
		if !ok {
			return fmt.Errorf("%s sends %s to %s, which has no workflow handler for it", from, s.Event, to)
		}
		for _, u := range handlers {
			for name := range u.free {
				value, ok := s.Args[name]
				if !ok {
					return fmt.Errorf("%s sends %s to %s without the argument %s", from, s.Event, to, name)
				}
				if strings.HasPrefix(value, "$") {
					continue
				}
				if u.moves[name] {
					if err := w.validateChange(Change{Entity: to, MoveTo: value}); err != nil {
						return fmt.Errorf("%s sends %s to %s: %w", from, s.Event, to, err)
					}
				}
				if err := w.checkParent(u.parents[name], value); err != nil {
					return fmt.Errorf("%s sends %s to %s: %w", from, s.Event, to, err)
				}
			}
		}
		return nil
	}
	for _, id := range Keys(w.Actions) {
		for verb, a := range w.Actions[id] {
			if a.Send == nil {
				continue
			}
			where := "action " + id + "/" + verb
			c := newCheck(w, states, id)
			if err := c.step(a.Send, map[string]bool{}); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if len(c.free) > 0 {
				return fmt.Errorf("%s: an action has no arguments to pass on", where)
			}
			if err := check(where, a.Send); err != nil {
				return err
			}
		}
	}
	var err error
	for _, id := range Keys(w.Workflows) {
		for _, h := range w.Workflows[id].Handlers {
			w.Workflows[id].walk(h.Run, map[string]bool{}, func(s *Step) {
				if err != nil {
					return
				}
				// A run sending to its own owner is dropped or queued
				// behind itself, never handled at once.
				// Its own state machine takes events at once, though.
				if (s.Kind == StepSend || s.Kind == StepAsk) && s.Target != nil && (s.Target.Self || s.Target.Entity == id) && !w.Machines[id].Takes(s.Event) {
					err = fmt.Errorf("workflow %s sends %s to itself; use an activity instead", id, s.Event)
					return
				}
				if (s.Kind == StepSend || s.Kind == StepAsk) && s.Target != nil && s.Target.Self {
					err = check("workflow "+id, &Step{Kind: s.Kind, Event: s.Event, Args: s.Args, Target: &Target{Entity: id}})
					return
				}
				err = check("workflow "+id, s)
			})
		}
	}
	return err
}

// Sources are the entities a handler's From finds: an entity, or what a
// query finds in the world file.
func (w *World) Sources(owner string, h Handler) []string {
	switch {
	case h.From == nil:
		return nil
	case h.From.Entity != "":
		return []string{h.From.Entity}
	default:
		return w.Find(w.Workflows[owner].Queries[h.From.Query], nil)
	}
}

// checkChanged checks a handler for changed: without from it hears its own
// entity's machine, with from the machines from finds, and it uses only
// the arguments changed carries.
func (w *World) checkChanged(owner string, h Handler, c *stepCheck) error {
	carried := func(machines []string) error {
		for name := range c.free {
			if slices.Contains(changedArgs, name) || slices.ContainsFunc(machines, func(m string) bool { return slices.Contains(w.Machines[m].ValueNames(), name) }) {
				continue
			}
			return fmt.Errorf("%s events carry $%s and the states' values, not $%s", ChangedEvent, strings.Join(changedArgs, ", $"), name)
		}
		return nil
	}
	if h.From == nil {
		if _, ok := w.Machines[owner]; !ok {
			return fmt.Errorf("%s has no state machine; use from to hear another entity's", owner)
		}
		if err := carried([]string{owner}); err != nil {
			return err
		}
		return w.checkChangedPlaces(owner, []string{owner}, c)
	}
	if q := h.From.Query; q != "" {
		query, ok := w.Workflows[owner].Queries[q]
		if !ok {
			return fmt.Errorf("from: unknown query %q", q)
		}
		if len(query.Params) > 0 {
			return fmt.Errorf("from: query %s has params, which from can't give", q)
		}
	}
	sources := w.Sources(owner, h)
	if len(sources) == 0 {
		return fmt.Errorf("from finds no state machine")
	}
	for _, e := range sources {
		if _, ok := w.Machines[e]; !ok {
			return fmt.Errorf("from finds %s, which has no state machine", e)
		}
	}
	if err := carried(sources); err != nil {
		return err
	}
	return w.checkChangedPlaces(owner, sources, c)
}

// checkChangedPlaces checks the changed arguments a handler moves to or
// tests a location against: $machine against each machine it hears, and a
// state value against every state's, which each state must then give.
// State names and transitions are never places.
func (w *World) checkChangedPlaces(owner string, machines []string, c *stepCheck) error {
	for _, name := range Keys(c.free) {
		if !c.moves[name] && len(c.parents[name]) == 0 {
			continue
		}
		var values []string
		switch name {
		case StateArg, FromArg, TransitionArg:
			return fmt.Errorf("$%s names a state or a transition, not a place", name)
		case MachineArg:
			values = machines
		default:
			for _, m := range machines {
				for _, st := range w.Machines[m].States {
					v, ok := w.Machines[m].Values[st][name]
					if !ok {
						return fmt.Errorf("$%s is used as a place, so every state of %s needs it, and %s has none", name, m, st)
					}
					values = append(values, v)
				}
			}
		}
		for _, v := range values {
			if c.moves[name] {
				if err := w.validateChange(Change{Entity: owner, MoveTo: v}); err != nil {
					return fmt.Errorf("$%s: %w", name, err)
				}
			}
			if err := w.checkParent(c.parents[name], v); err != nil {
				return fmt.Errorf("$%s: %w", name, err)
			}
		}
	}
	return nil
}

// checkPressed checks a handler for pressed: it listens to buttons, uses
// only $button and $value, and every button's value works where the
// handler moves to it or tests a location against it.
func (w *World) checkPressed(owner string, h Handler, c *stepCheck) error {
	if q := h.From.Query; q != "" {
		query, ok := w.Workflows[owner].Queries[q]
		if !ok {
			return fmt.Errorf("from: unknown query %q", q)
		}
		if len(query.Params) > 0 {
			return fmt.Errorf("from: query %s has params, which from can't give", q)
		}
	}
	sources := w.Sources(owner, h)
	if len(sources) == 0 {
		return fmt.Errorf("from finds no button")
	}
	for name := range c.free {
		if name != "button" && name != "value" && name != WorksArg {
			return fmt.Errorf("%s events carry only $button, $value and $%s, not $%s", PressedEvent, WorksArg, name)
		}
	}
	for _, b := range sources {
		value, ok := w.Buttons[b]
		if !ok {
			return fmt.Errorf("from finds %s, which isn't a button", b)
		}
		for name, v := range map[string]string{"button": b, "value": value} {
			if c.moves[name] {
				if err := w.validateChange(Change{Entity: owner, MoveTo: v}); err != nil {
					return fmt.Errorf("button %s: %w", b, err)
				}
			}
			if err := w.checkParent(c.parents[name], v); err != nil {
				return fmt.Errorf("button %s: %w", b, err)
			}
		}
	}
	return nil
}

// activityUse is what an activity of this workflow needs of its params:
// the ones it moves its owner to and the ones it tests locations against,
// through the activities it calls too.
func (c *stepCheck) activityUse(name string) handlerUse {
	inner := &stepCheck{w: c.w, wf: c.wf, moves: map[string]bool{}, parents: map[string][]string{}}
	inner.collect(c.wf.Activities[name].Run, map[string]bool{})
	return handlerUse{moves: inner.moves, parents: inner.parents}
}

// collect needs activity cycles rejected first. Names a for_each binds
// are its own, not params.
func (c *stepCheck) collect(s *Step, bound map[string]bool) {
	if s == nil {
		return
	}
	free := func(value string) (string, bool) {
		name, ok := strings.CutPrefix(value, "$")
		return name, ok && !bound[name]
	}
	if name, ok := free(s.MoveTo); ok && s.Kind == StepMove {
		c.moves[name] = true
	}
	for _, cond := range s.Conditions {
		if name, ok := free(cond.In); ok {
			c.parents[name] = append(c.parents[name], cond.Entity)
		}
	}
	inner := bound
	if s.Kind == StepForEach {
		inner = maps.Clone(bound)
		inner[s.As] = true
	}
	for _, child := range append(slices.Clone(s.Steps), s.Each, s.Then, s.Otherwise, s.Done, s.Refused) {
		c.collect(child, inner)
	}
	if s.Kind == StepCall {
		use := c.activityUse(s.Activity)
		for param, value := range s.Args {
			if name, ok := free(value); ok {
				c.moves[name] = c.moves[name] || use.moves[param]
				c.parents[name] = append(c.parents[name], use.parents[param]...)
			}
		}
	}
}

// calls reports whether s calls activity name, directly or through others.
func (wf Workflow) calls(s *Step, name string) bool {
	found := false
	wf.walk(s, map[string]bool{}, func(step *Step) {
		found = found || step.Kind == StepCall && step.Activity == name
	})
	return found
}
