package core

import (
	"maps"
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
)

// A server tries each operation on the live game and keeps it only if
// the operation succeeds. Begin starts a journal of what the game had
// before each change; Rollback puts all of it back, and Commit drops it.
//
// The journal keeps whole components, copied the first time something
// changes them, the game's few counters, its random number generator's
// state and its timers. It is not a
// copy of the game: a script paused in `await wait()` lives in the
// JavaScript engine, which can't be copied, and stays where it is. A
// rolled-back operation's own waits go with its timers, so they never
// resume.
type journal struct {
	// comps holds each changed component type's list as it was: nil if
	// the entity had none. Entities made since Begin are in made instead.
	comps map[Entity]map[string]*saved
	made  map[Entity]bool

	next, ids, tseq int
	now             int64
	rng             uint64
	timers          []*timer
	timerGen        map[*dynamicpb.Message]int
	// trace is how long the trace was.
	trace int
}

// saved is a list of components as it was: the messages themselves, so
// a script's reference to one still works after a rollback, and copies
// of what they held.
type saved struct {
	list, was []*dynamicpb.Message
}

// Begin starts journaling changes, for Rollback or Commit. Begin while a
// journal is open starts it again, dropping what it held.
func (g *Game) Begin() {
	g.journal = &journal{
		comps: map[Entity]map[string]*saved{}, made: map[Entity]bool{},
		next: g.next, ids: g.ids, tseq: g.tseq, now: g.now, rng: g.rng,
		timers: slices.Clone(g.timers), timerGen: maps.Clone(g.timerGen),
		trace: len(g.trace),
	}
}

// Commit keeps the changes since Begin.
func (g *Game) Commit() { g.journal = nil }

// Rollback undoes every change since Begin: components, new entities,
// timers and waits.
func (g *Game) Rollback() {
	j := g.journal
	if j == nil {
		return
	}
	g.journal = nil
	for e := range j.made {
		for name := range g.comps[e] {
			delete(g.byComp[name], e)
		}
		delete(g.comps, e)
		delete(g.seq, e)
	}
	for e, cs := range j.comps {
		for name, s := range cs {
			if s == nil {
				g.remove(e, name)
				continue
			}
			for i, m := range s.list {
				proto.Reset(m)
				proto.Merge(m, s.was[i])
			}
			g.comps[e][name] = s.list
			if g.byComp[name] == nil {
				g.byComp[name] = map[Entity]struct{}{}
			}
			g.byComp[name][e] = struct{}{}
		}
	}
	g.next, g.ids, g.tseq, g.now, g.rng = j.next, j.ids, j.tseq, j.now, j.rng
	g.timers, g.timerGen = j.timers, j.timerGen
	g.queue = nil
	if j.trace <= len(g.trace) {
		g.trace = g.trace[:j.trace]
	}
}

// touch records an entity's components of a type before their first
// change since Begin.
func (g *Game) touch(e Entity, name string) {
	j := g.journal
	if j == nil || j.made[e] {
		return
	}
	cs := j.comps[e]
	if cs == nil {
		cs = map[string]*saved{}
		j.comps[e] = cs
	}
	if _, ok := cs[name]; ok {
		return
	}
	l := g.comps[e][name]
	if len(l) == 0 {
		cs[name] = nil
		return
	}
	s := &saved{list: slices.Clone(l)}
	for _, m := range l {
		s.was = append(s.was, proto.Clone(m).(*dynamicpb.Message))
	}
	cs[name] = s
}
