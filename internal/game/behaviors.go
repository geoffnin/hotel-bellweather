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
		if c.In != "" {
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
	for _, change := range changes {
		e := c.authored[change.Entity]
		switch {
		case change.Set != "":
			c.states[property{e, change.Set}] = true
		case change.Clear != "":
			delete(c.states, property{e, change.Clear})
		case change.Remove:
			delete(c.locations, e)
		default:
			dest := c.authored[change.MoveTo]
			if change.GiveToActor {
				dest = c.actor
			}
			if err := c.move(e, dest); err != nil {
				return err
			}
		}
	}
	return nil
}
