package game

import "hotel-bellweather/internal/world"

// A property is a true/false value on one entity, shared by the party.
// Absent keys are false. Legacy world flags remain a separate namespace.
type property struct {
	owner entity
	name  string
}

func (s *State) matches(conditions []world.Condition) bool {
	for _, c := range conditions {
		e := s.authored[c.Entity]
		match := s.states[property{e, c.State}]
		switch {
		case c.Value != "" || c.Equals != "":
			match = c.Value == c.Equals
		case c.Is != "":
			match = s.stateOf(e) == c.Is
		case c.Running != "":
			_, match = s.runs[s.authored[c.Running]]
		case c.In != "":
			match = s.parent(e) == s.authored[c.In]
		}
		if match == c.Unset {
			return false
		}
	}
	return true
}

// The loader validates each operation and its target. The session commits
// the changes and deliveries together, including moves of offstage entities.
func (c *command) change(changes []world.Change) error {
	news, err := c.apply(c.actor, changes)
	c.out = append(c.out, news...)
	return err
}

// apply makes changes for actor. A moving room leaving or reaching a dock
// is news for the rooms beside it.
func (s *State) apply(actor entity, changes []world.Change) ([]Delivery, error) {
	var out []Delivery
	for _, change := range changes {
		e := s.authored[change.Entity]
		left := s.parent(e)
		_, docked := s.docks[left]
		switch {
		case change.Set != "":
			s.states[property{e, change.Set}] = true
		case change.Clear != "":
			delete(s.states, property{e, change.Clear})
		case change.Remove:
			delete(s.locations, e)
			if docked {
				out = append(out, s.dockNews(left, false)...)
				out = append(out, s.own(e, world.UndockedEvent, left)...)
			}
		default:
			dest := s.authored[change.MoveTo]
			if change.GiveToActor {
				dest = actor
			}
			if dest == left {
				continue
			}
			if err := s.move(e, dest); err != nil {
				return out, err
			}
			if docked {
				out = append(out, s.dockNews(left, false)...)
				out = append(out, s.own(e, world.UndockedEvent, left)...)
			}
			// The undocked handler runs at once and may have moved e on.
			if _, ok := s.docks[dest]; ok && s.parent(e) == dest {
				out = append(out, s.dockNews(dest, true)...)
				out = append(out, s.own(e, world.DockedEvent, dest)...)
			}
		}
	}
	return out, nil
}
