package core

import (
	"maps"
	"reflect"
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Clone copies a game between commands, so a server can try an operation
// on the copy and throw it away if the operation fails. Components,
// indexes, parked runs and pending timers are copied; the registry and
// the logger are shared, and so are the parts that never change after
// they are made (systems, steps and signals).
func (g *Game) Clone() *Game {
	n := *g
	n.comps = make(map[Entity]map[string]*dynamicpb.Message, len(g.comps))
	for e, cs := range g.comps {
		m := make(map[string]*dynamicpb.Message, len(cs))
		for name, c := range cs {
			m[name] = proto.Clone(c).(*dynamicpb.Message)
		}
		n.comps[e] = m
	}
	n.seq = maps.Clone(g.seq)
	n.byComp = make(map[string]map[Entity]struct{}, len(g.byComp))
	for c, es := range g.byComp {
		n.byComp[c] = maps.Clone(es)
	}
	n.queue = slices.Clone(g.queue)
	n.timerGen = maps.Clone(g.timerGen)

	// Runs of one signal share its stopped set, so each set is copied
	// once and the copies shared the same way.
	stopped := map[uintptr]map[Entity]bool{}
	copyStopped := func(s map[Entity]bool) map[Entity]bool {
		if s == nil {
			return nil
		}
		p := reflect.ValueOf(s).Pointer()
		if c, ok := stopped[p]; ok {
			return c
		}
		c := maps.Clone(s)
		stopped[p] = c
		return c
	}
	n.timers = make([]*timer, len(g.timers))
	for i, t := range g.timers {
		c := *t
		if t.run != nil {
			r := *t.run
			r.vars = maps.Clone(t.run.vars)
			r.stopped = copyStopped(t.run.stopped)
			r.stack = slices.Clone(t.run.stack)
			c.run = &r
		}
		n.timers[i] = &c
	}
	n.busy = make(map[string][]pendingRun, len(g.busy))
	for k, runs := range g.busy {
		c := slices.Clone(runs)
		for i := range c {
			c[i].stopped = copyStopped(c[i].stopped)
		}
		n.busy[k] = c
	}
	return &n
}
