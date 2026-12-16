package world

import (
	"fmt"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A workflow is behaviour owned by its entity. It reacts to events sent to
// it, reads any state, and changes only its own entity: anything else that
// wants it changed sends it an event. That keeps one writer per entity, so
// two workflows can't undo each other's changes, and the loader can check
// every write without running anything.

// Workflow is an entity's behaviour: handlers for the events sent to it.
type Workflow struct {
	// Queue keeps events that arrive during a run for when it ends;
	// otherwise they are dropped.
	Queue    bool
	Handlers []Handler
}

// Handler starts a run for an event when its conditions hold.
type Handler struct {
	Event      string
	Conditions []Condition
	Steps      []Step
}

// Step is one operation of a run, on the workflow's own entity.
type Step struct {
	Conditions []Condition
	Set, Clear string
	// MoveTo is a room, container or dock, or `$name` for an argument.
	MoveTo string
	Remove bool
	// Say is told to the players in the entity's room.
	Say  string
	Send *Send
	// WaitMS pauses the run; it resumes at the next step.
	WaitMS int64
}

// Send raises an event at an entity's workflow.
type Send struct {
	To, Event string
	Args      map[string]string
}

func send(s *worldpb.Send) *Send {
	if s == nil {
		return nil
	}
	out := &Send{To: s.GetTo(), Event: s.GetEvent(), Args: map[string]string{}}
	for _, a := range s.GetArgs() {
		out.Args[a.GetName()] = a.GetValue()
	}
	return out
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
	for _, h := range wf.GetHandlers() {
		if !identifier.MatchString(h.GetEvent()) {
			return out, fmt.Errorf("invalid event name %q", h.GetEvent())
		}
		if len(h.GetSteps()) == 0 {
			return out, fmt.Errorf("handler for %s needs a step", h.GetEvent())
		}
		handler := Handler{Event: h.GetEvent(), Conditions: conditions(h.GetConditions())}
		for _, s := range h.GetSteps() {
			if s.GetWaitMs() < 0 {
				return out, fmt.Errorf("handler for %s: wait_ms can't be negative", h.GetEvent())
			}
			handler.Steps = append(handler.Steps, Step{
				Conditions: conditions(s.GetConditions()), Set: s.GetSet(), Clear: s.GetClear(), MoveTo: s.GetMoveTo(),
				Remove: s.GetRemove(), Say: text(s.GetSay()), Send: send(s.GetSend()), WaitMS: int64(s.GetWaitMs()),
			})
		}
		out.Handlers = append(out.Handlers, handler)
	}
	return out, nil
}

// collectWorkflowStates records the state keys workflows set on their own
// entities, so conditions anywhere can read them.
func (w *World) collectWorkflowStates(states map[stateKey]bool) error {
	for id, wf := range w.Workflows {
		for _, h := range wf.Handlers {
			for _, s := range h.Steps {
				if s.Set != "" {
					states[stateKey{id, s.Set}] = true
				}
			}
		}
	}
	return nil
}

// args moves the conditions that compare a location with a `$name`
// argument into `into`, by name, to be checked against each sender's
// value, and returns the rest.
func args(list []Condition, into map[string][]Condition) ([]Condition, error) {
	var rest []Condition
	for _, c := range list {
		name, ok := strings.CutPrefix(c.In, "$")
		if !ok {
			rest = append(rest, c)
			continue
		}
		if c.State != "" || c.Running != "" || !identifier.MatchString(name) {
			return nil, fmt.Errorf("invalid argument condition on %s", c.Entity)
		}
		into[name] = append(into[name], c)
	}
	return rest, nil
}

// uses is what a handler needs from an event: each argument, and how it is
// used, to check what senders give it.
type uses struct {
	in   map[string][]Condition
	move map[string]bool
}

func (w *World) validateWorkflows(states map[stateKey]bool) error {
	needs := map[[2]string][]uses{}
	for _, id := range Keys(w.Workflows) {
		for _, h := range w.Workflows[id].Handlers {
			where := fmt.Sprintf("workflow %s, handler for %s", id, h.Event)
			u := uses{in: map[string][]Condition{}, move: map[string]bool{}}
			rest, err := args(h.Conditions, u.in)
			if err == nil {
				err = w.checkConditions(states, id, rest)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			for i, s := range h.Steps {
				if s.Conditions, err = args(s.Conditions, u.in); err == nil {
					err = w.checkStep(states, id, s)
				}
				if err != nil {
					return fmt.Errorf("%s, step %d: %w", where, i+1, err)
				}
				if strings.HasPrefix(s.MoveTo, "$") {
					u.move[s.MoveTo[1:]] = true
				}
			}
			needs[[2]string{id, h.Event}] = append(needs[[2]string{id, h.Event}], u)
		}
	}
	check := func(from string, s *Send) error {
		if s == nil {
			return nil
		}
		handlers, ok := needs[[2]string{s.To, s.Event}]
		if !ok {
			return fmt.Errorf("%s sends %s to %s, which has no workflow handler for it", from, s.Event, s.To)
		}
		for name, value := range s.Args {
			if !identifier.MatchString(name) || value == "" || strings.HasPrefix(value, "$") {
				return fmt.Errorf("%s sends %s an invalid argument %s=%q", from, s.To, name, value)
			}
		}
		for _, u := range handlers {
			for name := range u.move {
				value, ok := s.Args[name]
				if !ok {
					return fmt.Errorf("%s sends %s to %s without the argument %s", from, s.Event, s.To, name)
				}
				if err := w.validateChange(Change{Entity: s.To, MoveTo: value}); err != nil {
					return fmt.Errorf("%s sends %s to %s: %w", from, s.Event, s.To, err)
				}
			}
			for name, conds := range u.in {
				value, ok := s.Args[name]
				if !ok {
					return fmt.Errorf("%s sends %s to %s without the argument %s", from, s.Event, s.To, name)
				}
				for _, c := range conds {
					c.In = value
					if err := w.checkConditions(states, s.To, []Condition{c}); err != nil {
						return fmt.Errorf("%s sends %s to %s: %w", from, s.Event, s.To, err)
					}
				}
			}
		}
		return nil
	}
	for _, id := range Keys(w.Actions) {
		for verb, a := range w.Actions[id] {
			if err := check("action "+id+"/"+verb, a.Send); err != nil {
				return err
			}
		}
	}
	for _, id := range Keys(w.Workflows) {
		for _, h := range w.Workflows[id].Handlers {
			for _, s := range h.Steps {
				if err := check("workflow "+id, s.Send); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// checkStep checks one step of id's workflow: exactly one operation, on
// id itself.
func (w *World) checkStep(states map[stateKey]bool, id string, s Step) error {
	n := 0
	for _, present := range []bool{s.Set != "", s.Clear != "", s.MoveTo != "", s.Remove, s.Say != "", s.Send != nil, s.WaitMS > 0} {
		if present {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("needs exactly one operation")
	}
	if err := w.checkConditions(states, id, s.Conditions); err != nil {
		return err
	}
	switch {
	case s.Set != "":
		return w.validateChange(Change{Entity: id, Set: s.Set})
	case s.Clear != "":
		if !states[stateKey{id, s.Clear}] {
			return fmt.Errorf("cannot clear unknown state %s.%s", id, s.Clear)
		}
		return w.validateChange(Change{Entity: id, Clear: s.Clear})
	case s.Remove:
		return w.validateChange(Change{Entity: id, Remove: true})
	case strings.HasPrefix(s.MoveTo, "$"):
		if !identifier.MatchString(s.MoveTo[1:]) {
			return fmt.Errorf("invalid argument %q", s.MoveTo)
		}
		// Each sender's value is checked as a move of id.
		return w.validateChange(Change{Entity: id, Remove: true})
	case s.MoveTo != "":
		return w.validateChange(Change{Entity: id, MoveTo: s.MoveTo})
	case s.Send != nil:
		if s.Send.To == id {
			return fmt.Errorf("a workflow can't send to itself")
		}
	}
	return nil
}
