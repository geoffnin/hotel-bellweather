package core

import (
	"fmt"
	"slices"
	"strings"

	"hotel-bellweather/internal/core/corepb"
)

// system is a loaded system and the package it came from.
type system struct {
	*corepb.System
	pkg string
	// script is set for a system from systems.ts, whose function runs
	// instead of steps.
	script *scriptSystem
}

// run is one system running for one entity. It is a stack of frames, the
// step lists it is inside, so a wait can park it and pick up later.
type run struct {
	sys  *system
	sig  *Signal
	self Entity
	vars map[string]any
	// stopped is the signal's set of entities a stop step ended it for.
	stopped map[Entity]bool
	stack   []frame
	// key is the run's one_at_a_time group, or "".
	key string
}

type frame struct {
	steps []*corepb.Step
	i     int
	// For a for_each: the name, the entities and which one is bound, and
	// what the name held before, put back when the loop ends.
	as    string
	items []Entity
	k     int
	prev  any
	had   bool
}

// pendingRun is a signal waiting for a busy one_at_a_time group.
type pendingRun struct {
	sys     *system
	sig     *Signal
	self    Entity
	stopped map[Entity]bool
}

// timer is a parked run or a Timer's next tick.
type timer struct {
	at  int64
	seq int
	run *run
	// For a tick: the entity and its Timer's generation.
	tick Entity
	gen  int
}

// begin starts a new command or timer: a fresh budget of signals.
func (g *Game) begin() { g.count = 0 }

// raise queues a signal caused by handling cause (nil for the world).
func (g *Game) raise(cause *Signal, name string, from Entity, args map[string]any) {
	s := &Signal{Name: name, From: from, Args: args}
	if cause != nil {
		s.By, s.depth, s.origin = cause.By, cause.depth+1, cause.origin
	} else {
		s.By = g.worldEntity()
	}
	if s.depth > maxDepth {
		g.log.Error("signal chain too deep, dropped", "signal", name, "at", from)
		return
	}
	if g.count >= maxSignals {
		g.log.Error("too many signals for one command, dropped", "signal", name, "at", from)
		return
	}
	g.count++
	g.queue = append(g.queue, s)
}

// drain handles queued signals in order until none are left.
func (g *Game) drain() {
	for len(g.queue) > 0 {
		s := g.queue[0]
		g.queue = g.queue[1:]
		g.dispatch(s)
	}
}

// dispatch runs each system on the signal, in order, for the entities its
// query matches when its turn comes.
func (g *Game) dispatch(s *Signal) {
	stopped := map[Entity]bool{}
	for _, sys := range g.reg.systems[s.Name] {
		for _, self := range g.matches(sys, s) {
			if stopped[self] {
				continue
			}
			g.start(sys, s, self, stopped)
		}
	}
}

// matches lists the entities a system runs for on a signal.
func (g *Game) matches(sys *system, s *Signal) []Entity {
	q := sys.GetFor()
	var candidates []Entity
	if q.GetFrom() {
		candidates = []Entity{s.From}
	} else {
		candidates = g.With(q.GetHas()...)
	}
	var out []Entity
	for _, e := range candidates {
		if g.queryHolds(q, "self", e, signalVars(s, e)) && (sys.script == nil || g.scriptWhere(sys, s, e)) {
			out = append(out, e)
		}
	}
	return out
}

func signalVars(s *Signal, self Entity) map[string]any {
	vars := map[string]any{"self": self, "from": s.From, "by": s.By}
	for k, v := range s.Args {
		vars[k] = v
	}
	return vars
}

// start begins a run, unless its one_at_a_time group is busy.
func (g *Game) start(sys *system, s *Signal, self Entity, stopped map[Entity]bool) {
	if sys.script != nil {
		g.runScript(sys, s, self, stopped)
		return
	}
	r := newRun(sys, s, self, stopped, sys.GetDo())
	if one := sys.GetOneAtATime(); one != nil {
		r.key = strings.Join([]string{sys.pkg, sys.GetOn(), sys.GetName(), text(g.resolve(one.GetPer(), r.vars, 0))}, "\x00")
		if queued, busy := g.busy[r.key]; busy {
			if one.GetBusy() == corepb.Busy_BUSY_QUEUE {
				g.busy[r.key] = append(queued, pendingRun{sys, s, self, stopped})
				return
			}
			// Dropped: run the when_busy steps in a run of their own.
			g.exec(newRun(sys, s, self, stopped, one.GetWhenBusy()))
			return
		}
		g.busy[r.key] = nil
	}
	g.exec(r)
}

func newRun(sys *system, s *Signal, self Entity, stopped map[Entity]bool, steps []*corepb.Step) *run {
	return &run{sys: sys, sig: s, self: self, vars: signalVars(s, self), stopped: stopped,
		stack: []frame{{steps: steps}}}
}

// end finishes a run. In a one_at_a_time group, the next queued signal
// starts, and the group stays busy until the queue is empty.
func (g *Game) end(r *run) {
	if r.key == "" {
		return
	}
	queued := g.busy[r.key]
	if len(queued) == 0 {
		delete(g.busy, r.key)
		return
	}
	next := queued[0]
	g.busy[r.key] = queued[1:]
	nr := newRun(next.sys, next.sig, next.self, next.stopped, next.sys.GetDo())
	nr.key = r.key
	g.exec(nr)
}

// exec carries on a run until it ends or waits.
func (g *Game) exec(r *run) {
	for len(r.stack) > 0 {
		f := &r.stack[len(r.stack)-1]
		if f.i >= len(f.steps) {
			if f.items != nil && f.k+1 < len(f.items) {
				f.k++
				f.i = 0
				r.vars[f.as] = f.items[f.k]
				continue
			}
			if f.items != nil {
				if f.had {
					r.vars[f.as] = f.prev
				} else {
					delete(r.vars, f.as)
				}
			}
			r.stack = r.stack[:len(r.stack)-1]
			continue
		}
		step := f.steps[f.i]
		f.i++
		if !g.step(r, step) {
			return
		}
	}
	g.end(r)
}

// step does one step. It returns false when the run has parked or ended.
func (g *Game) step(r *run, step *corepb.Step) bool {
	v := func(s string) any { return g.value(s, r.vars) }
	ent := func(s string) Entity { return text(v(s)) }
	var err error
	switch x := step.GetStep().(type) {
	case *corepb.Step_Move:
		// Only a literal "" means offstage: a path that finds nothing is
		// a mistake, not a way off the map.
		to := ent(x.Move.GetTo())
		if to == "" && x.Move.GetTo() != "" {
			err = fmt.Errorf("move: %s finds no holder", x.Move.GetTo())
		} else {
			err = g.move(ent(x.Move.GetEntity()), to, ent(x.Move.GetVia()), r.sig)
		}
	case *corepb.Step_Attach:
		err = g.attach(ent(x.Attach.GetEntity()), x.Attach.GetComponent(), r.sig)
	case *corepb.Step_Detach:
		err = g.detach(ent(x.Detach.GetEntity()), x.Detach.GetComponent(), r.sig)
	case *corepb.Step_Set:
		e, component, field := g.fieldOf(x.Set.GetField(), r.vars)
		val := v(x.Set.GetValue())
		if vals := x.Set.GetValues(); len(vals) > 0 || x.Set.GetValue() == "" && g.isList(e, component, field) {
			// A value that is a list adds all its items, as a reference
			// in a list does.
			list := []any{}
			for _, s := range vals {
				if l, ok := v(s).([]any); ok {
					list = append(list, l...)
				} else if item := v(s); item != nil {
					list = append(list, item)
				}
			}
			val = list
		}
		err = g.set(e, component, field, val, r.sig)
	case *corepb.Step_Raise:
		args := map[string]any{}
		for _, a := range x.Raise.GetArgs() {
			args[a.GetName()] = v(a.GetValue())
		}
		g.raise(r.sig, x.Raise.GetSignal(), ent(x.Raise.GetAt()), args)
	case *corepb.Step_Tell:
		g.tell(r, x.Tell)
	case *corepb.Step_Stop:
		r.stopped[r.self] = true
		r.stack = nil
		g.end(r)
		return false
	case *corepb.Step_When:
		branch := x.When.GetElse()
		if g.holds(x.When.GetIf(), r.vars) {
			branch = x.When.GetThen()
		}
		r.stack = append(r.stack, frame{steps: branch})
	case *corepb.Step_ForEach:
		q := x.ForEach.GetQuery()
		var items []Entity
		for _, e := range g.With(q.GetHas()...) {
			if g.queryHolds(q, x.ForEach.GetAs(), e, r.vars) {
				items = append(items, e)
			}
		}
		if len(items) > 0 {
			as := x.ForEach.GetAs()
			prev, had := r.vars[as]
			r.vars[as] = items[0]
			r.stack = append(r.stack, frame{steps: x.ForEach.GetDo(), as: as, items: items, prev: prev, had: had})
		}
	case *corepb.Step_Let:
		r.vars[x.Let.GetName()] = g.number(x.Let, r.vars)
	case *corepb.Step_Wait:
		ms := g.number(x.Wait.GetMs(), r.vars)
		g.later(&timer{at: g.now + max(ms, 0), run: r})
		return false
	}
	if err != nil {
		// A failed write ends the run, so nothing after it reports a
		// change that didn't happen.
		g.log.Error("step failed, run ended", "system", r.sys.GetName(), "self", r.self, "err", err)
		r.stack = nil
		g.end(r)
		return false
	}
	return true
}

// fieldOf splits a set step's path into the entity, component and field:
// `$g.exit.to` is g's Exit's to.
func (g *Game) fieldOf(path string, vars map[string]any) (Entity, string, string) {
	parts := strings.Split(path, ".")
	if len(parts) < 3 {
		return "", "", ""
	}
	n := len(parts)
	e := text(g.resolve(strings.Join(parts[:n-2], "."), vars, 0))
	return e, g.reg.componentName(parts[n-2]), parts[n-1]
}

// later puts a timer in the queue, in the order they are due.
func (g *Game) later(t *timer) {
	g.tseq++
	t.seq = g.tseq
	i, _ := slices.BinarySearchFunc(g.timers, t, func(a, b *timer) int {
		if a.at != b.at {
			if a.at < b.at {
				return -1
			}
			return 1
		}
		return a.seq - b.seq
	})
	g.timers = slices.Insert(g.timers, i, t)
}

// startTimer schedules the first tick of e's Timer.
func (g *Game) startTimer(e Entity) {
	g.timerGen[e]++
	every, _ := g.raw(e, cTimer, "every_ms").(int64)
	if every <= 0 {
		g.log.Error("Timer needs every_ms above 0", "entity", e)
		return
	}
	g.later(&timer{at: g.now + every, tick: e, gen: g.timerGen[e]})
}

// Advance moves the clock to now, resuming the waits and raising the
// Timer signals that fall due on the way, each with its own signal
// budget.
func (g *Game) Advance(now int64) {
	for len(g.timers) > 0 && g.timers[0].at <= now {
		t := g.timers[0]
		g.timers = g.timers[1:]
		g.now = max(g.now, t.at)
		g.begin()
		if t.run != nil {
			g.resume(t.run)
		} else {
			g.tick(t)
		}
		g.drain()
	}
	g.now = max(g.now, now)
}

// NextTimer is when the next wait or tick falls due, and whether there is
// one.
func (g *Game) NextTimer() (int64, bool) {
	if len(g.timers) == 0 {
		return 0, false
	}
	return g.timers[0].at, true
}

// resume carries on a parked run if its entity still matches the
// system's query.
func (g *Game) resume(r *run) {
	if !g.Exists(r.self) || !g.queryHolds(r.sys.GetFor(), "self", r.self, r.vars) {
		g.log.Info("run ended after a wait: its entity no longer matches", "system", r.sys.GetName(), "self", r.self)
		g.end(r)
		return
	}
	g.exec(r)
}

func (g *Game) tick(t *timer) {
	e := t.tick
	if g.timerGen[e] != t.gen || !g.Has(e, cTimer) {
		return
	}
	signal, _ := g.raw(e, cTimer, "signal").(string)
	g.raise(nil, signal, e, nil)
	every, _ := g.raw(e, cTimer, "every_ms").(int64)
	if every > 0 {
		g.later(&timer{at: t.at + every, tick: e, gen: t.gen})
	}
}
