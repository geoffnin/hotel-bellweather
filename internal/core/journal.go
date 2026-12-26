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
// changes them, and the game's few counters and its timers. It is not a
// copy of the game: a script paused in `await wait()` lives in the
// JavaScript engine, which can't be copied, and stays where it is. A
// rolled-back operation's own waits go with its timers, so they never
// resume.
type journal struct {
	// comps holds each changed component as it was: nil if the entity
	// didn't have it. Entities made since Begin are in made instead.
	comps map[Entity]map[string]*dynamicpb.Message
	made  map[Entity]bool

	next, ids, tseq int
	now             int64
	timers          []*timer
	timerGen        map[string]int
}

// Begin starts journaling changes, for Rollback or Commit. Begin while a
// journal is open starts it again, dropping what it held.
func (g *Game) Begin() {
	g.journal = &journal{
		comps: map[Entity]map[string]*dynamicpb.Message{}, made: map[Entity]bool{},
		next: g.next, ids: g.ids, tseq: g.tseq, now: g.now,
		timers: slices.Clone(g.timers), timerGen: maps.Clone(g.timerGen),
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
		for slot := range g.comps[e] {
			typ, _ := splitSlot(slot)
			delete(g.byComp[typ], e)
		}
		delete(g.comps, e)
		delete(g.seq, e)
	}
	for e, cs := range j.comps {
		for slot, m := range cs {
			if m == nil {
				g.remove(e, slot)
			} else {
				g.put(e, slot, m)
			}
		}
	}
	g.next, g.ids, g.tseq, g.now = j.next, j.ids, j.tseq, j.now
	g.timers, g.timerGen = j.timers, j.timerGen
	g.queue = nil
}

// touch records the component in a slot before its first change since
// Begin.
func (g *Game) touch(e Entity, name string) {
	j := g.journal
	if j == nil || j.made[e] {
		return
	}
	cs := j.comps[e]
	if cs == nil {
		cs = map[string]*dynamicpb.Message{}
		j.comps[e] = cs
	}
	if _, ok := cs[name]; ok {
		return
	}
	if m := g.comps[e][name]; m != nil {
		cs[name] = proto.Clone(m).(*dynamicpb.Message)
	} else {
		cs[name] = nil
	}
}
