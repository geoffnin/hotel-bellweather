package game

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"hotel-bellweather/internal/world"
)

// Behaviours are behaviour written in the world: an entity's handlers for
// the events sent to it, each a tree of steps. A run is made of fibers,
// one per branch under way: a parallel or a for each starts one per child
// and carries on when all of them finish. A fiber is a stack of frames,
// the steps it is inside. A wait doesn't block anything: it puts a resume
// for the fiber on the game's timer queue, and when that is due the fiber
// picks up at the step after the wait. While any fiber is under way the
// run is too, so events from elsewhere are dropped or queued, but events
// about the entity's own changes start a fiber of their own at once.

// event is what happened: its name, the player whose action caused it
// ($by, empty for the engine's own), the entity that raised it for
// listeners (empty for an event sent straight to a behaviour), and its
// arguments.
type event struct {
	name string
	by   entity
	from entity
	args map[string]string
}

// envelope is an event on its way to one behaviour, with what decides how
// it is handled there. Nothing in it changes once made.
type envelope struct {
	event
	// answer is the ask waiting for the answer, if the event was asked.
	answer reply
	// atOnce is set on the engine's news about the entity's own changes:
	// it is handled even while a run is under way.
	atOnce bool
	// handlers are, for an event with from, the handlers whose from heard
	// it when it was raised, so a press that waits in a queue still
	// reaches them if the button moves meanwhile.
	handlers []int
}

// reply names the fiber of an ask waiting for an answer. id is the ask's
// own number, so an answer that comes after the asker's run is gone can't
// reach a fiber that took its place.
type reply struct {
	owner entity
	fiber int
	id    int
}

// frame is one step a fiber is inside: how far through its children it
// is, and the arguments it sees.
type frame struct {
	step    *world.Step
	i       int
	started bool
	// waited is set while a for each's gap between two entities runs.
	waited bool
	// items are the entities a for each goes over, found when it starts.
	items []string
	args  map[string]string
}

// fiber is one branch of a run.
type fiber struct {
	stack []frame
	// parent is the fiber waiting for this one, 0 for none; waiting counts
	// the children this one waits for.
	parent, waiting int
	actor           entity
	// reply is the ask that started the run, kept on its first fiber
	// until the run answers it.
	reply reply
	// While an ask of this fiber's is under way: its number, the answers
	// still to come, whether any refused, and the first reason given.
	ask, asking int
	refused     bool
	why         string
}

// run is a behaviour's fibers under way.
type run struct {
	fibers map[int]*fiber
	last   int
}

// maxDepth bounds a chain of sends, so two behaviours that keep messaging
// each other can't hang the game.
const maxDepth = 16

// maxDrain bounds the queued events one end starts.
const maxDrain = 64

func cloneRuns(runs map[entity]*run) map[entity]*run {
	out := map[entity]*run{}
	for e, r := range runs {
		n := &run{fibers: map[int]*fiber{}, last: r.last}
		for id, f := range r.fibers {
			// Frames' items and args are never changed once made, so the
			// copies can share them.
			c := *f
			c.stack = slices.Clone(f.stack)
			n.fibers[id] = &c
		}
		out[e] = n
	}
	return out
}

func cloneQueues(q map[entity][]envelope) map[entity][]envelope {
	out := maps.Clone(q)
	for e, events := range out {
		out[e] = slices.Clone(events)
	}
	return out
}

// own raises an engine event at e about its own change, such as docking.
func (s *State) own(e entity, name string, dock entity) []Delivery {
	return s.send(e, envelope{event: event{name: name, args: map[string]string{"dock": string(dock)}}, atOnce: true})
}

// send delivers ev to e's behaviour. An ask nobody takes up is refused.
func (s *State) send(e entity, ev envelope) []Delivery {
	if m, ok := s.machines[e]; ok && m.Takes(ev.name) {
		return s.transition(e, m, ev)
	}
	wf, ok := s.behaviours[e]
	if !ok {
		return s.answer(ev.answer, false, "")
	}
	// Behind a run, or behind events still waiting their turn.
	if _, busy := s.runs[e]; (busy || len(s.queued[e]) > 0) && !ev.atOnce {
		// An ask queued behind a run that is itself waiting, however
		// indirectly, on the asker would never be answered.
		if wf.Queue && (ev.answer.owner == "" || !s.waitsOn(e, ev.answer.owner)) {
			s.queued[e] = append(slices.Clone(s.queued[e]), ev)
			return nil
		}
		return s.answer(ev.answer, false, "")
	}
	return s.handle(e, ev)
}

// waitsOn reports whether e is waiting on asker's answer, directly or
// through others: asker's run, or an ask queued for it, was asked by e or
// by something waiting on e.
func (s *State) waitsOn(e, asker entity) bool {
	seen := map[entity]bool{}
	next := []entity{asker}
	for len(next) > 0 {
		x := next[0]
		next = next[1:]
		if seen[x] {
			continue
		}
		seen[x] = true
		var askers []entity
		if r := s.runs[x]; r != nil {
			for _, f := range r.fibers {
				askers = append(askers, f.reply.owner)
			}
		}
		for _, q := range s.queued[x] {
			askers = append(askers, q.answer.owner)
		}
		for _, a := range askers {
			if a == e {
				return true
			}
			if a != "" {
				next = append(next, a)
			}
		}
	}
	return false
}

// handle starts the run of e's first handler for ev.
func (s *State) handle(e entity, ev envelope) []Delivery {
	if s.depth >= maxDepth {
		return s.answer(ev.answer, false, "")
	}
	s.depth++
	defer func() { s.depth-- }()
	for i, h := range s.behaviours[e].Handlers {
		// A handler with from hears only what its sources raise, as they
		// were when it was raised, and one without only what is sent to it.
		if (h.From != nil) != (ev.from != "") || h.From != nil && !slices.Contains(ev.handlers, i) {
			continue
		}
		args := maps.Clone(ev.args)
		if args == nil {
			args = map[string]string{}
		}
		args[world.ByArg] = string(ev.by)
		if h.Event == ev.name && s.matchesWith(h.Conditions, args) {
			return s.spawn(e, 0, ev.by, ev.answer, frame{step: h.Run, args: args})
		}
	}
	return s.answer(ev.answer, false, "")
}

// find works out a behaviour's query against the game as it is now: where
// things and moving rooms are comes from the game, the rest from the world
// file.
func (s *State) find(query world.Query, args map[string]string) []string {
	return s.findIn(query, args, func(id, component, field string) (string, bool) {
		if component != "location" || field != "in" {
			return "", false
		}
		// Only things and moving rooms have a location the game keeps, empty
		// while they are offstage. Fixed rooms and docks keep the world
		// file's.
		e, ok := s.authored[id]
		if !ok || !s.isThing(e) && !slices.Contains(s.moving, e) {
			return "", false
		}
		return string(s.parent(e)), true
	})
}

// hears reports whether e's handler h listens to source.
func (s *State) hears(e entity, h world.Handler, source entity) bool {
	if h.From.Entity != "" {
		return s.authored[h.From.Entity] == source
	}
	return slices.Contains(s.find(s.behaviours[e].Queries[h.From.Query], nil), string(source))
}

// heardBy lists e's handlers for an event that hear source now.
func (s *State) heardBy(e, source entity, name string) []int {
	var out []int
	for i, h := range s.behaviours[e].Handlers {
		if h.From != nil && h.Event == name && s.hears(e, h, source) {
			out = append(out, i)
		}
	}
	return out
}

// press raises a button's pressed at every behaviour that listens for
// presses. Each handler's from, run now, decides whether it hears this
// one, and the event keeps that decision for when it is handled.
func (s *State) press(button, actor entity) []Delivery {
	var out []Delivery
	for _, e := range s.listeners {
		if heard := s.heardBy(e, button, world.PressedEvent); len(heard) > 0 {
			ev := envelope{handlers: heard, event: event{name: world.PressedEvent, by: actor, from: button, args: map[string]string{
				"button": string(button), "value": s.buttons[button], world.WorksArg: strconv.FormatBool(s.matches(s.buttonWorksIf[button])),
			}}}
			out = append(out, s.send(e, ev)...)
		}
	}
	return out
}

// spawn starts a fiber of e's run at a frame and runs it as far as it goes.
func (s *State) spawn(e entity, parent int, actor entity, asked reply, start frame) []Delivery {
	r := s.runs[e]
	if r == nil {
		r = &run{fibers: map[int]*fiber{}}
		s.runs[e] = r
	}
	r.last++
	id := r.last
	r.fibers[id] = &fiber{stack: []frame{start}, parent: parent, actor: actor, reply: asked}
	return s.advance(e, id)
}

// resume is due when a fiber's wait is over. Fiber 0 is never a fiber:
// it carries on draining a long queue.
func (s *State) resume(e entity, id int) []Delivery {
	if id == 0 {
		return s.drain(e)
	}
	if r := s.runs[e]; r == nil || r.fibers[id] == nil {
		return nil
	}
	return s.advance(e, id)
}

// advance runs fiber id of e's run until it waits or ends.
func (s *State) advance(e entity, id int) []Delivery {
	var out []Delivery
	for {
		f := s.runs[e].fibers[id]
		if len(f.stack) == 0 {
			return append(out, s.end(e, id)...)
		}
		top := &f.stack[len(f.stack)-1]
		step, args := top.step, top.args
		pop := func() { f.stack = f.stack[:len(f.stack)-1] }
		push := func(next *world.Step, args map[string]string) {
			f.stack = append(f.stack, frame{step: next, args: args})
		}
		switch step.Kind {
		case world.StepSequence:
			if top.i < len(step.Steps) {
				top.i++
				push(step.Steps[top.i-1], args)
			} else {
				pop()
			}
		case world.StepParallel:
			if top.started {
				pop()
				continue
			}
			top.started = true
			var children []frame
			for _, c := range step.Steps {
				children = append(children, frame{step: c, args: args})
			}
			if len(children) > 0 {
				return append(out, s.fork(e, id, children)...)
			}
		case world.StepForEach:
			if !top.started {
				top.started = true
				for _, t := range s.targets(e, step.Target, args) {
					top.items = append(top.items, string(t))
				}
			}
			bind := func(item string) map[string]string {
				inner := maps.Clone(args)
				if inner == nil {
					inner = map[string]string{}
				}
				inner[step.As] = item
				return inner
			}
			switch {
			case !step.InTurn && top.i == 0 && len(top.items) > 0:
				top.i = len(top.items)
				var children []frame
				for _, item := range top.items {
					children = append(children, frame{step: step.Each, args: bind(item)})
				}
				return append(out, s.fork(e, id, children)...)
			case !step.InTurn || top.i == len(top.items):
				pop()
			case top.i > 0 && step.GapMS > 0 && !top.waited:
				top.waited = true
				s.later(pending{at: s.now() + step.GapMS, resume: e, fiber: id})
				return out
			default:
				top.waited = false
				top.i++
				push(step.Each, bind(top.items[top.i-1]))
			}
		case world.StepWhen:
			pop()
			if s.matchesWith(step.Conditions, args) {
				push(step.Then, args)
			} else if step.Otherwise != nil {
				push(step.Otherwise, args)
			}
		case world.StepCall:
			pop()
			given := map[string]string{}
			for name, value := range step.Args {
				given[name] = arg(value, args)
			}
			push(s.behaviours[e].Activities[step.Activity].Run, given)
		case world.StepWait:
			pop()
			ms := step.WaitMS
			if step.Wait != "" {
				ms = waitMS(arg(step.Wait, args))
			}
			s.later(pending{at: s.now() + ms, resume: e, fiber: id})
			return out
		case world.StepAsk:
			if !top.started {
				top.started = true
				out = append(out, s.ask(e, id, step, args)...)
				if f.asking > 0 {
					return out
				}
				continue
			}
			// Every answer is in.
			pop()
			switch {
			case !f.refused:
				if step.Done != nil {
					push(step.Done, args)
				}
			case step.Refused != nil:
				inner := maps.Clone(args)
				if inner == nil {
					inner = map[string]string{}
				}
				inner[world.WhyArg] = f.why
				// The refused branch is where this fiber goes instead of
				// carrying on: it ends the fiber's way through.
				f.stack = []frame{{step: step.Refused, args: inner}}
			default:
				// Nothing handles a refusal, so the run stops here.
				f.stack = nil
			}
		case world.StepDone, world.StepRefuse:
			pop()
			ok := step.Kind == world.StepDone
			out = append(out, s.answer(s.takeReply(e, id), ok, step.Text)...)
			if !ok {
				f.stack = nil
			}
		case world.StepLet:
			pop()
			inner := maps.Clone(args)
			if inner == nil {
				inner = map[string]string{}
			}
			inner[step.As] = s.let(e, step, args)
			// The name holds for the steps after it in the frame below.
			if n := len(f.stack); n > 0 {
				f.stack[n-1].args = inner
			}
		default:
			pop()
			news, ok := s.perform(e, f.actor, step, args)
			out = append(out, news...)
			if !ok {
				// A change that can't happen any more, such as a move to a
				// dock taken meanwhile, ends this branch.
				f.stack = nil
			}
		}
	}
}

// fork starts a child fiber per frame; fiber id carries on when they have
// all ended.
func (s *State) fork(e entity, id int, children []frame) []Delivery {
	f := s.runs[e].fibers[id]
	f.waiting = len(children)
	var out []Delivery
	for _, c := range children {
		out = append(out, s.spawn(e, id, f.actor, reply{}, c)...)
	}
	return out
}

// end removes a finished fiber. Its parent carries on once all its
// children have ended; when no fiber is left, the run is over and the
// next queued event starts. A run asked for something that ends without
// refusing has done it, and its asker hears so once the run is cleared
// away.
func (s *State) end(e entity, id int) []Delivery {
	r := s.runs[e]
	f := r.fibers[id]
	delete(r.fibers, id)
	if p := r.fibers[f.parent]; p != nil {
		if p.waiting--; p.waiting == 0 {
			return s.advance(e, f.parent)
		}
		return nil
	}
	if len(r.fibers) > 0 {
		return s.answer(f.reply, true, "")
	}
	delete(s.runs, e)
	out := s.answer(f.reply, true, "")
	return append(out, s.drain(e)...)
}

// drain starts e's queued events in turn while no run is under way. Only
// the outermost drain loops, at its own depth, so a long queue doesn't use
// up the send budget. After maxDrain events it hands the rest to the timer
// queue, due a millisecond after the time being caught up to, so two
// queues feeding each other go on at maxDrain events a poll instead of
// hanging the game, and nothing queued is left behind.
func (s *State) drain(e entity) []Delivery {
	if s.draining[e] {
		return nil
	}
	if s.draining == nil {
		s.draining = map[entity]bool{}
	}
	s.draining[e] = true
	defer delete(s.draining, e)
	var out []Delivery
	for n := 0; len(s.queued[e]) > 0 && s.runs[e] == nil; n++ {
		if n == maxDrain {
			s.later(pending{at: max(s.now(), s.LastTime) + 1, resume: e})
			return out
		}
		next := s.queued[e][0]
		s.queued[e] = s.queued[e][1:]
		out = append(out, s.handle(e, next)...)
	}
	if len(s.queued[e]) == 0 {
		delete(s.queued, e)
	}
	return out
}

// perform does one action step for owner, reporting whether it happened.
func (s *State) perform(owner, actor entity, step *world.Step, args map[string]string) ([]Delivery, bool) {
	switch step.Kind {
	case world.StepSay:
		rooms := []entity{s.roomOf(owner)}
		if step.Target != nil {
			// Saying it at a thing, such as the button just pressed, says
			// it in the thing's room.
			rooms = nil
			for _, t := range s.targets(owner, step.Target, args) {
				if r := s.roomOf(t); r != "" && !slices.Contains(rooms, r) {
					rooms = append(rooms, r)
				}
			}
		}
		var out []Delivery
		for _, room := range rooms {
			if ids := s.audience(room, entity("")); len(ids) > 0 {
				out = append(out, s.Event(ids, "world", "effect", step.Text, nil))
			}
		}
		return out, true
	case world.StepSend:
		return s.raise(owner, actor, step, args), true
	case world.StepTell:
		return s.tell(owner, step, args), true
	case world.StepRename:
		s.renamed[owner] = step.Text
		return nil, true
	case world.StepSpeak:
		if step.Key == "" {
			delete(s.speaking, owner)
		} else {
			s.speaking[owner] = step.Key
		}
		return nil, true
	}
	change := world.Change{Entity: string(owner), Set: step.Key, Remove: step.Offstage, MoveTo: arg(step.MoveTo, args)}
	if step.Kind == world.StepClear {
		change.Set, change.Clear = "", step.Key
	}
	out, err := s.apply(actor, []world.Change{change})
	return out, err == nil
}

// raise sends a send step's event to every entity its target finds.
func (s *State) raise(owner, actor entity, step *world.Step, args map[string]string) []Delivery {
	given := map[string]string{}
	for name, value := range step.Args {
		given[name] = arg(value, args)
	}
	var out []Delivery
	for _, to := range s.targets(owner, step.Target, args) {
		out = append(out, s.send(to, envelope{event: event{name: step.Event, by: actor, args: given}})...)
	}
	return out
}

// waitMS is a wait worked out from a value, in milliseconds. It is always
// at least 1, so a wait moves time on and two behaviours waiting on each
// other can't loop at one instant, and at most world.MaxWaitMS; a value
// that isn't a number waits the least.
func waitMS(value string) int64 {
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(n) {
		return 1
	}
	return int64(min(max(n, 1), world.MaxWaitMS))
}

// ask sends an ask step's event to every entity its target finds. Each
// answers in its own time; the fiber carries on once all have. An ask
// that finds nobody is refused.
func (s *State) ask(owner entity, id int, step *world.Step, args map[string]string) []Delivery {
	f := s.runs[owner].fibers[id]
	s.asks++
	// asking starts at one more than the asks, so answers given while
	// they are still being sent can't finish the ask early.
	f.ask, f.asking, f.refused, f.why = s.asks, 1, false, ""
	given := map[string]string{}
	for name, value := range step.Args {
		given[name] = arg(value, args)
	}
	to := s.targets(owner, step.Target, args)
	if len(to) == 0 {
		f.refused = true
	}
	var out []Delivery
	for _, t := range to {
		f.asking++
		out = append(out, s.send(t, envelope{event: event{name: step.Event, by: f.actor, args: given}, answer: reply{owner: owner, fiber: id, id: f.ask}})...)
	}
	f.asking--
	return out
}

// answer gives an asker one answer; the last one due carries it on.
func (s *State) answer(to reply, ok bool, why string) []Delivery {
	if to.owner == "" {
		return nil
	}
	r := s.runs[to.owner]
	if r == nil {
		return nil
	}
	f := r.fibers[to.fiber]
	if f == nil || f.ask != to.id || f.asking == 0 {
		return nil
	}
	if !ok && !f.refused {
		f.refused, f.why = true, why
	}
	if f.asking--; f.asking > 0 {
		return nil
	}
	return s.advance(to.owner, to.fiber)
}

// takeReply removes and returns the ask that started fiber id's run.
func (s *State) takeReply(e entity, id int) reply {
	r := s.runs[e]
	for f := r.fibers[id]; f != nil; f = r.fibers[f.parent] {
		if f.parent == 0 {
			to := f.reply
			f.reply = reply{}
			return to
		}
	}
	return reply{}
}

// let works out a let step's value.
func (s *State) let(owner entity, step *world.Step, args map[string]string) string {
	number := func(v string) float64 {
		n, _ := strconv.ParseFloat(arg(v, args), 64)
		return n
	}
	format := func(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
	switch step.Let {
	case world.LetWhere:
		if t := s.targets(owner, step.Target, args); len(t) > 0 {
			return s.placeOf(t[0])
		}
	case world.LetLevel:
		id := arg(step.A, args)
		floor := id
		if _, ok := s.floors[id]; !ok {
			floor = s.floorOf(s.entityOf(id))
		}
		if f, ok := s.floors[floor]; ok {
			return strconv.Itoa(f.Order)
		}
	case world.LetDifference:
		return format(math.Abs(number(step.A) - number(step.B)))
	case world.LetProduct:
		return format(number(step.A) * number(step.B))
	}
	return ""
}

// movable reports whether the game keeps e's location: players, things
// and rooms that dock. Everything else stays where the world file puts it.
func (s *State) movable(e entity) bool {
	_, player := s.players[e]
	return player || s.isThing(e) || slices.Contains(s.moving, e)
}

// placeOf is where e is: for things and moving rooms, where the game has
// them now (nowhere while offstage or between docks); for fixed rooms and
// docks, the floor, or zone, the world file puts them on.
func (s *State) placeOf(e entity) string {
	if s.movable(e) {
		return string(s.parent(e))
	}
	if r, ok := s.rooms[e]; ok {
		return cmp.Or(r.Floor, r.Zone)
	}
	if d, ok := s.docks[e]; ok {
		return cmp.Or(d.Floor, d.Zone)
	}
	return ""
}

// floorOf is the floor e is on: a fixed room's or dock's own, or for
// anything that moves, that of whatever it is in now. A room between
// docks is on no floor.
func (s *State) floorOf(e entity) string {
	for e != "" {
		if s.movable(e) {
			e = s.parent(e)
			continue
		}
		if f := s.rooms[e].Floor; f != "" {
			return f
		}
		return s.docks[e].Floor
	}
	return ""
}

// tell gives a tell step's text, with `{name}` filled in by the names of
// the entities args name, to each player its target finds, or to everyone
// in the room of anything else it finds, except the players except finds.
func (s *State) tell(owner entity, step *world.Step, args map[string]string) []Delivery {
	text := placeholder.ReplaceAllStringFunc(step.Text, func(m string) string {
		value := args[m[1:len(m)-1]]
		if name := s.name(s.entityOf(value)); name != "" {
			return name
		}
		return value
	})
	var except []string
	if step.Except != nil {
		for _, e := range s.targets(owner, step.Except, args) {
			except = append(except, e.clientID())
		}
	}
	var ids []string
	add := func(id string) {
		if !slices.Contains(except, id) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, t := range s.targets(owner, step.Target, args) {
		if _, ok := s.players[t]; ok {
			add(t.clientID())
			continue
		}
		for _, id := range s.audience(s.roomOf(t), entity("")) {
			add(id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return []Delivery{s.Event(ids, "world", "effect", text, nil)}
}

// placeholder is `{name}` in a tell's text.
var placeholder = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)

// entityOf is the entity an id names: an authored one or a player.
func (s *State) entityOf(id string) entity {
	if e, ok := s.authored[id]; ok {
		return e
	}
	if _, ok := s.players[entity(id)]; ok {
		return entity(id)
	}
	return ""
}

// targets are the entities a target names for owner.
func (s *State) targets(owner entity, t *world.Target, args map[string]string) []entity {
	var ids []string
	switch {
	case t.Self:
		return []entity{owner}
	case t.Entity != "":
		ids = []string{t.Entity}
	case t.Arg != "":
		ids = []string{args[t.Arg]}
	case t.Query != "":
		given := map[string]string{}
		for name, value := range t.Args {
			given[name] = arg(value, args)
		}
		ids = s.find(s.behaviours[owner].Queries[t.Query], given)
	}
	var out []entity
	for _, id := range ids {
		if e := s.entityOf(id); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// arg is value, or the argument it names as `$name`.
func arg(value string, args map[string]string) string {
	if name, ok := strings.CutPrefix(value, "$"); ok {
		return args[name]
	}
	return value
}

// matchesWith is matches with `$name` locations filled in from args.
func (s *State) matchesWith(conditions []world.Condition, args map[string]string) bool {
	if !slices.ContainsFunc(conditions, func(c world.Condition) bool {
		return strings.HasPrefix(c.In, "$") || strings.HasPrefix(c.Value, "$") || strings.HasPrefix(c.Equals, "$")
	}) {
		return s.matches(conditions)
	}
	filled := slices.Clone(conditions)
	for i := range filled {
		filled[i].In = arg(filled[i].In, args)
		filled[i].Value = arg(filled[i].Value, args)
		filled[i].Equals = arg(filled[i].Equals, args)
	}
	return s.matches(filled)
}

// roomOf is the room e is in, or e itself if it is a room.
func (s *State) roomOf(e entity) entity {
	for e != (entity("")) {
		if _, ok := s.rooms[e]; ok {
			return e
		}
		e = s.parent(e)
	}
	return entity("")
}

// now is the game time steps run at: when the timer that woke them was
// due, or the latest time.
func (s *State) now() int64 {
	if s.firing != 0 {
		return s.firing
	}
	return s.LastTime
}

// later queues a timer in due order.
func (s *State) later(p pending) {
	s.pending = append(s.pending, p)
	slices.SortStableFunc(s.pending, func(a, b pending) int { return cmp.Compare(a.at, b.at) })
}
