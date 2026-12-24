package world

import (
	"fmt"
	"slices"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

func conditions(list []*worldpb.Condition) []Condition {
	var out []Condition
	for _, c := range list {
		out = append(out, Condition{Entity: c.GetEntity(), State: c.GetState(), Unset: c.GetUnset(), In: c.GetIn(), Running: c.GetRunning(), Value: c.GetValue(), Equals: c.GetEquals(), Is: c.GetIs()})
	}
	return out
}

func changes(list []*worldpb.Change) []Change {
	var out []Change
	for _, c := range list {
		out = append(out, Change{Entity: c.GetEntity(), Set: c.GetSet(), Clear: c.GetClear(), MoveTo: c.GetMoveTo(), Remove: c.GetRemove(), GiveToActor: c.GetGiveToActor()})
	}
	return out
}

// Custom commands must be reachable after the parser expands aliases.
func loadActions(u *worldpb.Usable) (map[string]Action, error) {
	actions := map[string]Action{}
	for _, a := range u.GetActions() {
		verb := Verbs[a.GetVerb()]
		if cmd := a.GetCommand(); cmd != "" {
			const reserved = "help start look go say shout map inventory talk ask open use take drop n s e w x l i north south east west up down examine describe"
			if a.GetVerb() != worldpb.Verb_VERB_UNSPECIFIED || !identifier.MatchString(cmd) || slices.Contains(strings.Fields(reserved), cmd) {
				return nil, fmt.Errorf("invalid or reserved action command %q", cmd)
			}
			verb = cmd
		}
		if verb == "" {
			return nil, fmt.Errorf("action without a verb")
		}
		if _, dup := actions[verb]; dup {
			return nil, fmt.Errorf("two %s actions", verb)
		}
		action := Action{Result: text(a.GetResult()), Observation: text(a.GetObservation()), Flag: a.GetFlag(), Repeat: text(a.GetRepeat()),
			Undo: text(a.GetUndo()), UndoObservation: text(a.GetUndoObservation()), State: a.GetState(), RequiresItem: a.GetRequiresItem(),
			Blocked: text(a.GetBlocked()), Conditions: conditions(a.GetConditions()), Changes: changes(a.GetChanges()), UndoChanges: changes(a.GetUndoChanges())}
		if a.GetSend() != nil {
			step, err := loadStep(&worldpb.Step{Node: &worldpb.Step_Send{Send: a.GetSend()}})
			if err != nil {
				return nil, fmt.Errorf("action send: %w", err)
			}
			action.Send = step
		}
		if ef := a.GetEffect(); ef != nil {
			action.Effect = &Effect{Room: ef.GetRoom(), Text: text(ef.GetText())}
		}
		for _, l := range a.GetLater() {
			if l.GetAfterMs() < 0 {
				return nil, fmt.Errorf("later after_ms can't be negative")
			}
			later := Later{AfterMS: int64(l.GetAfterMs()), Changes: changes(l.GetChanges())}
			if ef := l.GetEffect(); ef != nil {
				later.Effect = &Effect{Room: ef.GetRoom(), Text: text(ef.GetText())}
			}
			if len(later.Changes) == 0 && later.Effect == nil {
				return nil, fmt.Errorf("a later step needs changes or an effect")
			}
			action.Later = append(action.Later, later)
		}
		actions[verb] = action
	}
	return actions, nil
}

type stateKey struct{ entity, name string }

func (w *World) validateContainers() error {
	// Each chain ends at a room, offstage, or a previously checked chain.
	checked := map[string]bool{}
	for id := range w.Containers {
		var path []string
		for parent := id; w.Containers[parent]; {
			if done, seen := checked[parent]; seen {
				if !done {
					return fmt.Errorf("container %s: location cycle", parent)
				}
				break
			}
			checked[parent] = false
			path = append(path, parent)
			parent = w.Spawn[parent]
		}
		for _, node := range path {
			checked[node] = true
		}
	}
	return nil
}

func (w *World) validateBehaviors(flags map[string]bool) error {
	if err := w.validateContainers(); err != nil {
		return err
	}
	if w.SayHops < 0 {
		return fmt.Errorf("say_hops must be nonnegative")
	}
	if w.ShoutHops < 0 {
		return fmt.Errorf("shout_hops must be nonnegative")
	}
	for id, n := range w.Speech {
		if n.Clarification != "" && !strings.Contains(n.Clarification, "{choices}") {
			return fmt.Errorf("npc %s: clarification needs {choices}", id)
		}
	}
	// Collect writers before checking readers so forward references work.
	states := map[stateKey]bool{}
	if err := w.collectStates(flags, states); err != nil {
		return err
	}
	w.collectBehaviourStates(states)
	if err := w.validateConditions(states); err != nil {
		return err
	}
	if err := w.validateBehaviours(states); err != nil {
		return err
	}
	if err := w.validateMachines(states); err != nil {
		return err
	}
	return w.validateBeats(flags, states)
}

func (w *World) collectStates(flags map[string]bool, states map[stateKey]bool) error {
	for id, actions := range w.Actions {
		for verb, a := range actions {
			if err := w.validateAction(a); err != nil {
				return fmt.Errorf("action %s/%s: %w", id, verb, err)
			}
			if a.Flag != "" {
				flags[a.Flag] = true
			}
			if a.State != "" {
				if _, owned := w.Behaviours[id]; owned {
					return fmt.Errorf("action %s/%s: %s has a behaviour, so only the behaviour changes its state", id, verb, id)
				}
				states[stateKey{id, a.State}] = true
			}
			for _, list := range a.changeLists() {
				for _, c := range list {
					if err := w.validateChange(c); err != nil {
						return fmt.Errorf("action %s/%s: %w", id, verb, err)
					}
					if _, owned := w.Behaviours[c.Entity]; owned {
						return fmt.Errorf("action %s/%s: %s has a behaviour, so only the behaviour changes it: send it an event instead", id, verb, c.Entity)
					}
					if c.Set != "" {
						states[stateKey{c.Entity, c.Set}] = true
					}
				}
			}
		}
	}
	return nil
}

func (w *World) checkConditions(states map[stateKey]bool, id string, list []Condition) error {
	for _, c := range list {
		if c.Value != "" || c.Equals != "" {
			return fmt.Errorf("entity %s: only a behaviour can compare values", id)
		}
		if c.Running != "" {
			if _, ok := w.Behaviours[c.Running]; !ok || c.Entity != "" || c.State != "" || c.In != "" || c.Is != "" {
				return fmt.Errorf("entity %s: a running condition names an entity with a behaviour, and nothing else", id)
			}
			continue
		}
		if c.Is != "" {
			if m, ok := w.Machines[c.Entity]; !ok || !m.Has(c.Is) || c.State != "" || c.In != "" {
				return fmt.Errorf("entity %s: an is condition names an entity with a state machine and one of its states", id)
			}
			continue
		}
		if c.In != "" {
			if c.State != "" || !w.locatable(c.Entity) || !w.validParent(c.Entity, c.In) {
				return fmt.Errorf("entity %s: invalid location condition on %s", id, c.Entity)
			}
			continue
		}
		if !states[stateKey{c.Entity, c.State}] {
			return fmt.Errorf("entity %s: unknown state %s.%s", id, c.Entity, c.State)
		}
	}
	return nil
}

func (w *World) validateConditions(states map[stateKey]bool) error {
	for id, actions := range w.Actions {
		for _, a := range actions {
			if err := w.checkConditions(states, id, a.Conditions); err != nil {
				return err
			}
			for _, list := range a.changeLists() {
				for _, c := range list {
					if c.Clear != "" && !states[stateKey{c.Entity, c.Clear}] {
						return fmt.Errorf("entity %s: cannot clear unknown state %s.%s", id, c.Entity, c.Clear)
					}
				}
			}
		}
	}
	for id, list := range w.ButtonWorksIf {
		if err := w.checkConditions(states, id, list); err != nil {
			return err
		}
	}
	for id, d := range w.Descriptions {
		for _, a := range d.Additions {
			if err := w.checkConditions(states, id, a.Conditions); err != nil {
				return err
			}
		}
	}
	var exits []Exit
	for _, d := range w.Docks {
		for _, x := range d.Exits {
			exits = append(exits, x)
		}
	}
	for _, r := range w.Rooms {
		for _, x := range r.Exits {
			exits = append(exits, x)
		}
	}
	for _, x := range exits {
		if err := w.checkConditions(states, x.ID, x.TraverseIf); err != nil {
			return err
		}
		if err := w.checkConditions(states, x.ID, x.Conditions); err != nil {
			return err
		}
	}
	for id, c := range w.Clocks {
		needsFar := c.Broadcast || c.SoundHops > 0
		if c.IntervalMS < 0 || c.SoundHops < 0 || c.Near == "" || (needsFar && c.Far == "") {
			return fmt.Errorf("invalid clock %s: check interval_ms, sound_hops and chime text", id)
		}
		if err := w.checkConditions(states, id, c.Conditions); err != nil {
			return err
		}
	}
	return nil
}

func (w *World) portable(id string) bool { return w.Portable[id] }

// thing is whether id is in the world rather than part of its layout.
func (w *World) thing(id string) bool { return w.Things[id] }

func (w *World) room(id string) bool { _, ok := w.Rooms[id]; return ok }

func (w *World) validParent(id, parent string) bool {
	if w.Rooms[id].Dock != "" {
		_, dock := w.Docks[parent]
		return dock
	}
	_, room := w.Rooms[parent]
	return room || (id != parent && w.Containers[parent] && w.portable(id))
}

// changeLists are all the changes an action can make, now or later.
func (a Action) changeLists() [][]Change {
	lists := [][]Change{a.Changes, a.UndoChanges}
	for _, l := range a.Later {
		lists = append(lists, l.Changes)
	}
	return lists
}

func (w *World) validateAction(a Action) error {
	if a.Result == "" || a.Observation == "" {
		return fmt.Errorf("missing result or observation")
	}
	if a.RequiresItem != "" && !w.portable(a.RequiresItem) {
		return fmt.Errorf("requires_item %q must be portable", a.RequiresItem)
	}
	if a.Flag != "" && a.State != "" {
		return fmt.Errorf("choose either flag or state")
	}
	if a.Flag != "" && !identifier.MatchString(a.Flag) || a.State != "" && !identifier.MatchString(a.State) {
		return fmt.Errorf("invalid flag or state")
	}
	once := a.Flag != "" || a.State != ""
	if once && a.Repeat == "" && a.Undo == "" {
		return fmt.Errorf("expected repeat or undo text")
	}
	if a.Undo == "" && (a.UndoObservation != "" || len(a.UndoChanges) > 0) {
		return fmt.Errorf("undo_observation and undo_changes require undo")
	}
	if a.Undo != "" && (a.UndoObservation == "" || !once || a.Effect != nil) {
		return fmt.Errorf("a switch needs a flag or state, undo and undo_observation, and no effect")
	}
	if a.Effect != nil && (!once || !w.room(a.Effect.Room) || a.Effect.Text == "") {
		return fmt.Errorf("invalid effect")
	}
	for _, l := range a.Later {
		if l.Effect != nil && (!w.room(l.Effect.Room) || l.Effect.Text == "") {
			return fmt.Errorf("invalid later effect")
		}
	}
	return nil
}

func (w *World) validateChange(c Change) error {
	n := 0
	for _, present := range []bool{c.Set != "", c.Clear != "", c.MoveTo != "", c.Remove, c.GiveToActor} {
		if present {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("change on %q needs exactly one operation", c.Entity)
	}
	thing := w.thing(c.Entity)
	_, room := w.Rooms[c.Entity]
	door := w.Exits[c.Entity]
	if c.Set != "" || c.Clear != "" {
		if (!thing && !room && !door) || !identifier.MatchString(c.Set+c.Clear) {
			return fmt.Errorf("invalid state target or name on %q", c.Entity)
		}
		return nil
	}
	if room && w.Rooms[c.Entity].Dock != "" {
		// A moving room goes from dock to dock, or is removed to travel.
		if c.GiveToActor || (c.MoveTo != "" && !w.validParent(c.Entity, c.MoveTo)) {
			return fmt.Errorf("a moving room can only move to a dock or be removed: %q", c.Entity)
		}
		return nil
	}
	if !thing {
		return fmt.Errorf("cannot move %q", c.Entity)
	}
	if c.GiveToActor && !w.portable(c.Entity) {
		return fmt.Errorf("cannot give nonportable entity %q", c.Entity)
	}
	if c.MoveTo != "" && !w.validParent(c.Entity, c.MoveTo) {
		return fmt.Errorf("unknown destination %q", c.MoveTo)
	}
	return nil
}
