package game

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"hotel-bellweather/internal/world"
)

// Workflows are behaviour written in the world: an entity's handlers for
// the events sent to it. A run changes only its own entity, one step at a
// time. A wait doesn't block anything: it queues a resume event for the
// entity, like any other timer, and when that is due the run picks up at
// the step after the wait. Meanwhile the run is still under way, so other
// events for the entity are dropped, or queued if the workflow says so.

// event is something sent to a workflow: a name, the player whose action
// raised it (if any), and named arguments.
type event struct {
	name  string
	actor entity
	args  map[string]string
}

// run is a workflow's run under way: which handler, the next step, and the
// event that started it.
type run struct {
	handler, step int
	event
}

// maxDepth bounds a chain of sends, so two workflows that keep messaging
// each other can't hang the game.
const maxDepth = 16

// send delivers ev to e's workflow.
func (s *State) send(e entity, ev event, depth int) []Delivery {
	wf, ok := s.workflows[e]
	if !ok || depth > maxDepth {
		return nil
	}
	if _, busy := s.runs[e]; busy {
		if wf.Queue {
			s.queued[e] = append(slices.Clone(s.queued[e]), ev)
		}
		return nil
	}
	for i, h := range wf.Handlers {
		if h.Event == ev.name && s.matchesWith(h.Conditions, ev.args) {
			s.runs[e] = run{handler: i, event: ev}
			return s.proceed(e, depth)
		}
	}
	return nil
}

// resume is due when a run's wait is over.
func (s *State) resume(e entity) []Delivery {
	if _, ok := s.runs[e]; !ok {
		return nil
	}
	return s.proceed(e, 0)
}

// proceed runs e's steps from where its run stands, up to a wait or the
// end. When the run ends, the next queued event starts.
func (s *State) proceed(e entity, depth int) []Delivery {
	r := s.runs[e]
	steps := s.workflows[e].Handlers[r.handler].Steps
	var out []Delivery
	for r.step < len(steps) {
		step := steps[r.step]
		r.step++
		s.runs[e] = r
		if !s.matchesWith(step.Conditions, r.args) {
			continue
		}
		switch {
		case step.WaitMS > 0:
			s.later(pending{at: s.LastTime + step.WaitMS, resume: e})
			return out
		case step.Say != "":
			if ids := s.audience(s.roomOf(e), entity{}); len(ids) > 0 {
				out = append(out, s.Event(ids, "world", "effect", step.Say, nil))
			}
		case step.Send != nil:
			out = append(out, s.send(s.authored[step.Send.To], event{step.Send.Event, r.actor, step.Send.Args}, depth+1)...)
		default:
			change := world.Change{Entity: e.id, Set: step.Set, Clear: step.Clear, MoveTo: arg(step.MoveTo, r.args), Remove: step.Remove}
			news, err := s.apply(r.actor, []world.Change{change})
			out = append(out, news...)
			if err != nil {
				// A move that can't happen any more, such as to a dock
				// taken meanwhile, ends the run.
				r.step = len(steps)
			}
		}
	}
	delete(s.runs, e)
	for len(s.queued[e]) > 0 {
		next := s.queued[e][0]
		s.queued[e] = s.queued[e][1:]
		if len(s.queued[e]) == 0 {
			delete(s.queued, e)
		}
		out = append(out, s.send(e, next, depth+1)...)
		if _, started := s.runs[e]; started {
			break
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
	if !slices.ContainsFunc(conditions, func(c world.Condition) bool { return strings.HasPrefix(c.In, "$") }) {
		return s.matches(conditions)
	}
	filled := slices.Clone(conditions)
	for i := range filled {
		filled[i].In = arg(filled[i].In, args)
	}
	return s.matches(filled)
}

// roomOf is the room e is in, or e itself if it is a room.
func (s *State) roomOf(e entity) entity {
	for e != (entity{}) {
		if _, ok := s.rooms[e]; ok {
			return e
		}
		e = s.parent(e)
	}
	return entity{}
}

// later queues a timer in due order.
func (s *State) later(p pending) {
	s.pending = append(s.pending, p)
	slices.SortStableFunc(s.pending, func(a, b pending) int { return cmp.Compare(a.at, b.at) })
}

func cloneQueues(q map[entity][]event) map[entity][]event {
	out := maps.Clone(q)
	for e, events := range out {
		out[e] = slices.Clone(events)
	}
	return out
}
