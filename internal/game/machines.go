package game

import (
	"hotel-bellweather/internal/world"
)

// A state machine takes the events named like its transitions, and
// become, before any behaviour sees them. It changes the entity's state and
// raises changed; whatever the change means is up to the behaviours that
// handle that.

// stateOf is the state e's machine is in: its first until it changes.
func (s *State) stateOf(e entity) string {
	if st, ok := s.machineStates[e]; ok {
		return st
	}
	if m, ok := s.machines[e]; ok {
		return m.States[0]
	}
	return ""
}

// transition handles an event e's machine takes. An ask is refused when
// no transition of that name leaves the current state with its conditions
// holding, or when a become names no state.
func (s *State) transition(e entity, m world.StateMachine, ev envelope) []Delivery {
	if s.depth >= maxDepth {
		return s.answer(ev.answer, false, "")
	}
	from, to := s.stateOf(e), ""
	if ev.name == world.BecomeEvent {
		if st := ev.args[world.StateArg]; m.Has(st) {
			to = st
		}
	} else {
		for _, t := range m.Transitions {
			if t.Name == ev.name && t.Leaves(from) && s.matches(t.Conditions) {
				to = t.To
				break
			}
		}
	}
	if to == "" {
		return s.answer(ev.answer, false, "")
	}
	// Becoming the state it is in changes nothing. A transition back into
	// its own state is a deliberate change, and is still raised.
	if ev.name == world.BecomeEvent && to == from {
		return s.answer(ev.answer, true, "")
	}
	s.machineStates[e] = to
	s.machineChanges[e]++
	s.depth++
	defer func() { s.depth-- }()
	args := m.Args(to)
	args[world.StateArg], args[world.FromArg], args[world.TransitionArg], args[world.MachineArg] = to, from, ev.name, string(e)
	out := s.changed(e, ev.by, args)
	// The asker carries on once the change's own handlers have started.
	return append(out, s.answer(ev.answer, true, "")...)
}

// changed raises changed at e's own behaviour, at once even mid-run, and
// at every handler whose from finds e.
//
// A handler can change the machine again before every listener has heard
// this change. The newer change tells every listener itself, so this one
// stops there: the last news each listener hears is the state the machine
// is in.
func (s *State) changed(e, actor entity, args map[string]string) []Delivery {
	var out []Delivery
	gen := s.machineChanges[e]
	if _, ok := s.behaviours[e]; ok {
		out = append(out, s.send(e, envelope{event: event{name: world.ChangedEvent, by: actor, args: args}, atOnce: true})...)
	}
	for _, l := range s.listeners {
		if s.machineChanges[e] != gen {
			break
		}
		if heard := s.heardBy(l, e, world.ChangedEvent); len(heard) > 0 {
			out = append(out, s.send(l, envelope{event: event{name: world.ChangedEvent, by: actor, from: e, args: args}, handlers: heard})...)
		}
	}
	return out
}

// speechOf is how e talks now: its speech with the dialogue set a speak
// step switched it to.
func (s *State) speechOf(e entity) (speech, bool) {
	n, ok := s.speech[e]
	if set := s.speaking[e]; ok && set != "" {
		if sp, isSpeech := n.dialogue.(world.Speech); isSpeech && sp.Sets[set] != nil {
			n.dialogue = *sp.Sets[set]
		}
	}
	return n, ok
}
