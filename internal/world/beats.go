package world

import (
	"fmt"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Beat is one step of the story outline. Only what the loader checks and
// playtests read is kept here; the prose stays in the entity.
type Beat struct {
	Order         int
	TargetMinutes int
	LateMinutes   int
	Needs         []string
	Reached       Reached
	Ending        bool
	// Carries are the later beats this one changes.
	Carries []string
	// Next are the beats its outcomes lead to, best first.
	Next []string
}

// Reached is what reaches a beat: the lobby, the start, a flag,
// conditions or a room a player walks into.
type Reached struct {
	Lobby      bool
	Start      bool
	Flag       string
	Conditions []Condition
	Enters     string
}

func beat(b *worldpb.Beat) Beat {
	r := b.GetReached()
	out := Beat{Order: int(b.GetOrder()), TargetMinutes: int(b.GetTargetMinutes()), LateMinutes: int(b.GetLateMinutes()),
		Needs: b.GetNeeds(), Ending: b.GetEnding(),
		Reached: Reached{Lobby: r.GetLobby(), Start: r.GetStart(), Flag: r.GetFlag(), Conditions: conditions(r.GetConditions()), Enters: r.GetEnters()}}
	for _, t := range b.GetTurns() {
		if t.GetKind() == worldpb.TurnKind_TURN_KIND_CARRY {
			out.Carries = append(out.Carries, t.GetTo())
		}
	}
	for _, o := range b.GetOutcomes() {
		if o.GetNext() != "" {
			out.Next = append(out.Next, o.GetNext())
		}
	}
	return out
}

func (w *World) validateBeats(flags map[string]bool, states map[stateKey]bool) error {
	lobby := ""
	for _, id := range Keys(w.Beats) {
		b, e := w.Beats[id], w.entities[id]
		fail := func(format string, a ...any) error {
			return fmt.Errorf("beat %s: %s", id, fmt.Sprintf(format, a...))
		}
		if b.Order < 0 || b.TargetMinutes < 0 || b.LateMinutes < 0 {
			return fail("order and minutes can't be negative")
		}
		if b.LateMinutes != 0 && b.LateMinutes < b.TargetMinutes {
			return fail("late_minutes comes before target_minutes")
		}
		for _, n := range b.Needs {
			if _, ok := w.Beats[n]; !ok || n == id {
				return fail("needs %q, which isn't another beat", n)
			}
		}
		r, set := b.Reached, 0
		for _, on := range []bool{r.Lobby, r.Start, r.Flag != "", len(r.Conditions) > 0, r.Enters != ""} {
			if on {
				set++
			}
		}
		if set > 1 {
			return fail("reached takes one of lobby, start, flag, conditions or enters")
		}
		if r.Lobby {
			if lobby != "" {
				return fail("%s is reached in the lobby too; only one beat can be", lobby)
			}
			lobby = id
			if b.Order == 0 || b.TargetMinutes > 0 || b.LateMinutes > 0 || len(b.Needs) > 0 || text(e.GetBeat().GetPressure()) != "" {
				return fail("the lobby beat opens the story: it has an order, and no needs, times or pressure")
			}
		}
		if r.Flag != "" && !flags[r.Flag] {
			return fail("reached by unknown flag %s", r.Flag)
		}
		if _, ok := w.Rooms[r.Enters]; r.Enters != "" && !ok {
			return fail("reached by entering %q, which isn't a room", r.Enters)
		}
		for _, c := range r.Conditions {
			// The editor tracks beats from states and places; a run under
			// way is momentary and isn't story state.
			if c.Running != "" {
				return fail("a beat is reached by states or places, not by a behaviour running")
			}
		}
		if err := w.checkConditions(states, id, r.Conditions); err != nil {
			return err
		}
		for _, t := range e.GetBeat().GetTurns() {
			if strings.TrimSpace(text(t.GetThen())) == "" {
				return fail("every turn needs then")
			}
			carry := t.GetKind() == worldpb.TurnKind_TURN_KIND_CARRY
			if _, ok := w.Beats[t.GetTo()]; carry && (!ok || t.GetTo() == id) {
				return fail("carries forward to %q, which isn't another beat", t.GetTo())
			}
			if !carry && t.GetTo() != "" {
				return fail("only a carry turn names a beat it changes")
			}
		}
		for _, n := range b.Next {
			if _, ok := w.Beats[n]; !ok || n == id {
				return fail("an outcome leads to %q, which isn't another beat", n)
			}
		}
	}
	for _, id := range Keys(w.Beats) {
		if b := w.Beats[id]; lobby != "" && b.Order > 0 && b.Order <= w.Beats[lobby].Order && id != lobby {
			return fmt.Errorf("beat %s: comes no later than the lobby beat %s, which opens the story", id, lobby)
		}
	}
	return nil
}
