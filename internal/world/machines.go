package world

import (
	"fmt"
	"slices"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A state machine is the states an entity can be in and the transitions
// between them. It only keeps the state. When the state changes it raises
// ChangedEvent, and behaviours that handle it do whatever the change means.

// StateMachine is an entity's states, the first one where it starts, and
// the transitions between them, in the order they are tried.
type StateMachine struct {
	States      []string
	Transitions []Transition
	// Values are what each state stands for, by state and name.
	Values map[string]map[string]string
}

// Transition leads from any of From (any state when empty) to To when an
// event called Name arrives and its conditions hold.
type Transition struct {
	Name       string
	From       []string
	To         string
	Conditions []Condition
}

// Machine events and their arguments.
const (
	// ChangedEvent is raised when a machine's state changes, at its own
	// behaviour and at the handlers whose From finds it, with StateArg,
	// FromArg, TransitionArg and MachineArg.
	ChangedEvent = "changed"
	// BecomeEvent sets a machine's state directly to its StateArg.
	BecomeEvent   = "become"
	StateArg      = "state"
	FromArg       = "from"
	TransitionArg = "transition"
	MachineArg    = "machine"
)

// changedArgs are the arguments a changed event carries.
var changedArgs = []string{StateArg, FromArg, TransitionArg, MachineArg}

// ValueNames are the names of every state's values, sorted.
func (m StateMachine) ValueNames() []string {
	seen := map[string]bool{}
	for _, values := range m.Values {
		for name := range values {
			seen[name] = true
		}
	}
	return Keys(seen)
}

// Args are what changed carries on entering state, besides the state,
// where it came from, the transition and the machine: every value name the
// machine has, empty where state doesn't give it.
func (m StateMachine) Args(state string) map[string]string {
	out := map[string]string{}
	for _, name := range m.ValueNames() {
		out[name] = m.Values[state][name]
	}
	return out
}

// Has reports whether state is one of the machine's states.
func (m StateMachine) Has(state string) bool { return slices.Contains(m.States, state) }

// Takes reports whether the machine handles an event: become, or the name
// of one of its transitions.
// A machine with no states, such as a missing one, takes nothing.
func (m StateMachine) Takes(event string) bool {
	return len(m.States) > 0 && event == BecomeEvent || slices.ContainsFunc(m.Transitions, func(t Transition) bool { return t.Name == event })
}

// Leaves reports whether t can be taken from state.
func (t Transition) Leaves(state string) bool {
	return len(t.From) == 0 || slices.Contains(t.From, state)
}

func loadMachine(p *worldpb.StateMachine) (StateMachine, error) {
	var m StateMachine
	for _, s := range p.GetStates() {
		if !identifier.MatchString(s.GetId()) || m.Has(s.GetId()) {
			return m, fmt.Errorf("state ids must be unique identifiers, not %q", s.GetId())
		}
		m.States = append(m.States, s.GetId())
		for _, v := range s.GetValues() {
			name := v.GetName()
			if !identifier.MatchString(name) || name == ByArg || slices.Contains(changedArgs, name) || m.Values[s.GetId()][name] != "" || v.GetValue() == "" {
				return m, fmt.Errorf("state %s: values need a value and a unique identifier for a name, other than %s and $%s, not %q", s.GetId(), ByArg, strings.Join(changedArgs, ", "), name)
			}
			if m.Values == nil {
				m.Values = map[string]map[string]string{}
			}
			if m.Values[s.GetId()] == nil {
				m.Values[s.GetId()] = map[string]string{}
			}
			m.Values[s.GetId()][name] = v.GetValue()
		}
	}
	if len(m.States) == 0 {
		return m, fmt.Errorf("needs a state")
	}
	for _, t := range p.GetTransitions() {
		name := t.GetName()
		if !identifier.MatchString(name) || name == BecomeEvent || name == ChangedEvent {
			return m, fmt.Errorf("transition names are identifiers other than %s and %s, not %q", BecomeEvent, ChangedEvent, name)
		}
		for _, s := range append(slices.Clone(t.GetFrom()), t.GetTo()) {
			if !m.Has(s) {
				return m, fmt.Errorf("transition %s: unknown state %q", name, s)
			}
		}
		m.Transitions = append(m.Transitions, Transition{Name: name, From: slices.Clone(t.GetFrom()), To: t.GetTo(), Conditions: conditions(t.GetConditions())})
	}
	return m, nil
}

// validateMachines checks transitions' conditions once every state key is
// known.
func (w *World) validateMachines(states map[stateKey]bool) error {
	for _, id := range Keys(w.Machines) {
		for _, t := range w.Machines[id].Transitions {
			if err := w.checkConditions(states, id, t.Conditions); err != nil {
				return fmt.Errorf("state machine %s, transition %s: %w", id, t.Name, err)
			}
		}
	}
	return nil
}

// checkMachineSend checks an event sent straight to an entity's machine:
// a become names one of its states, as a value or an argument.
func (w *World) checkMachineSend(from, to string, s *Step) error {
	if s.Event != BecomeEvent {
		return nil
	}
	state, ok := s.Args[StateArg]
	if !ok {
		return fmt.Errorf("%s sends %s to %s without the argument %s", from, BecomeEvent, to, StateArg)
	}
	if !strings.HasPrefix(state, "$") && !w.Machines[to].Has(state) {
		return fmt.Errorf("%s sends %s to %s, which has no state %q", from, BecomeEvent, to, state)
	}
	return nil
}
