package core

import (
	"slices"

	"google.golang.org/protobuf/types/dynamicpb"
)

// system is a system a package's systems.ts registered with system().
type system struct {
	name string
	// on is the signal it runs on.
	on string
	// at is whether it runs for the signal's own entity (at:) rather than
	// every entity with the components (for:).
	at  bool
	has []string
	// where is whether it has a where filter.
	where bool
	// chain is whether its function takes next: it passes the signal on
	// to the systems after it only by calling next.
	chain bool
	pkg   string
	// file is its systems.ts, as errors name it.
	file string
}

// timer is a script's wait, or a Timer's next tick.
type timer struct {
	at  int64
	seq int
	// For a wait: the promise to resolve, and the run it belongs to.
	wait *waiting
	// For a tick: the entity, which of its Timers, and that Timer's
	// generation.
	tick  Entity
	timer *dynamicpb.Message
	gen   int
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
		g.record(Trace{Kind: TraceProblem, Signal: name, Entity: from, Text: "signal chain too deep, dropped"})
		return
	}
	if g.count >= maxSignals {
		g.log.Error("too many signals for one command, dropped", "signal", name, "at", from)
		g.record(Trace{Kind: TraceProblem, Signal: name, Entity: from, Text: "too many signals for one command, dropped"})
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

// dispatch runs each system on the signal, in order, for the entities it
// matches when its turn comes.
//
// The systems that run for one entity form its chain. A system that
// doesn't take next passes the signal on when it returns, unless it
// returns stop. One that takes next runs the rest of the chain itself, by
// calling next, and ends it by not calling it.
func (g *Game) dispatch(s *Signal) {
	g.record(Trace{Kind: TraceSignal, Signal: s.Name, Entity: s.From, By: s.By, Depth: s.depth, Args: traceArgs(s.Args)})
	list := g.reg.systems[s.Name]
	done := map[Entity]bool{}
	for i, sys := range list {
		for _, self := range g.matches(sys, s, done) {
			if !done[self] && g.runScript(list, i, s, self) {
				done[self] = true
			}
		}
	}
}

// matches lists the entities a system runs for on a signal, leaving out
// those whose chain has ended, before running its where filter.
func (g *Game) matches(sys *system, s *Signal, done map[Entity]bool) []Entity {
	candidates := []Entity{s.From}
	if !sys.at {
		candidates = g.With(sys.has...)
	}
	var out []Entity
	for _, e := range candidates {
		if !done[e] && g.hasAll(e, sys.has) && g.scriptWhere(sys, s, e) {
			out = append(out, e)
		}
	}
	return out
}

// runRest runs the systems from list[i] on for one entity, as next does:
// those that match it now, until one ends the chain.
func (g *Game) runRest(list []*system, i int, s *Signal, self Entity) {
	for ; i < len(list); i++ {
		sys := list[i]
		if sys.at && self != s.From || !g.hasAll(self, sys.has) || !g.scriptWhere(sys, s, self) {
			continue
		}
		if g.runScript(list, i, s, self) {
			return
		}
	}
}

func (g *Game) hasAll(e Entity, components []string) bool {
	if !g.Exists(e) {
		return false
	}
	for _, c := range components {
		if !g.Has(e, c) {
			return false
		}
	}
	return true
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

// startTimer schedules the first tick of one of e's Timers.
func (g *Game) startTimer(e Entity, m *dynamicpb.Message) {
	g.timerGen[m]++
	every, _ := g.rawMsg(m, "every_ms").(int64)
	if every <= 0 {
		g.log.Error("Timer needs every_ms above 0", "entity", e)
		return
	}
	g.later(&timer{at: g.now + every, tick: e, timer: m, gen: g.timerGen[m]})
}

// Advance moves the clock to now, resuming the waits and raising the
// Timer signals that fall due on the way, each with its own signal
// budget.
//
// It handles at most maxTimers timers in one call, so a script that keeps
// waiting no time at all can't hold up the game. The rest wait for the
// next call, and the clock stops at the last one handled.
func (g *Game) Advance(now int64) {
	for n := 0; len(g.timers) > 0 && g.timers[0].at <= now; n++ {
		if n == maxTimers {
			g.log.Error("too many timers fell due at once; the rest wait", "at", g.timers[0].at)
			return
		}
		t := g.timers[0]
		g.timers = g.timers[1:]
		g.now = max(g.now, t.at)
		g.begin()
		if t.wait != nil {
			g.resume(t.wait)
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

func (g *Game) tick(t *timer) {
	e, m := t.tick, t.timer
	if g.timerGen[m] != t.gen || !g.holds(e, m) {
		return
	}
	signal, _ := g.rawMsg(m, "signal").(string)
	g.raise(nil, signal, e, nil)
	every, _ := g.rawMsg(m, "every_ms").(int64)
	if every > 0 {
		g.later(&timer{at: t.at + every, tick: e, timer: m, gen: t.gen})
	}
}
