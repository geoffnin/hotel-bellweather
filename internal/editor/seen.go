package editor

import (
	"fmt"
	"slices"
	"strings"

	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/world"
)

// beatSeen is when a playtest first saw a beat happen, and what did it:
// the game's own record, so a beat is never missed between two looks.
type beatSeen struct {
	Beat string `json:"beat"`
	// Seq is the history entry that made it happen, or -1 if the change
	// isn't listed (the game being made, in the lobby).
	Seq int `json:"seq"`
	// Label is what caused that change: a command ("> ring bell"), the
	// start, the clock; empty for the lobby, which nothing causes.
	Label     string `json:"label"`
	ElapsedMS int64  `json:"elapsedMs"`
	// Why says what in the game showed it, in the author's words.
	Why string `json:"why"`
}

// beatHolds says whether a beat's observation holds in a game, and if so
// what shows it. A beat that isn't tracked never holds.
func beatHolds(o world.Observed, s game.Snapshot, names map[string]string) (bool, string) {
	name := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
	switch {
	case o.Lobby:
		return true, "players were in the lobby"
	case o.Start:
		return s.Started, "the game started"
	case o.Flag != "":
		return slices.Contains(s.Flags, o.Flag), o.Flag + " was set"
	case o.Enters != "":
		for _, p := range s.Players {
			if s.Locations[p.ID] == o.Enters {
				return true, fmt.Sprintf("%s walked into %s", p.Name, name(o.Enters))
			}
		}
		return false, ""
	case len(o.Conditions) > 0:
		var why []string
		for _, c := range o.Conditions {
			var holds bool
			var says string
			if c.In != "" {
				holds = s.Locations[c.Entity] == c.In
				says = fmt.Sprintf("%s is in %s", name(c.Entity), name(c.In))
			} else {
				holds = slices.Contains(s.States, c.Entity+"."+c.State)
				says = fmt.Sprintf("%s is %s", name(c.Entity), c.State)
			}
			if holds == c.Unset {
				return false, ""
			}
			if c.Unset {
				says = "not: " + says
			}
			why = append(why, says)
		}
		return true, strings.Join(why, " and ")
	}
	return false, ""
}

// see records the beats that hold for the first time in snap.
func (r *playRun) see(seq int, label string, snap game.Snapshot) {
	for _, id := range world.Keys(r.beats) {
		if slices.ContainsFunc(r.seen, func(b beatSeen) bool { return b.Beat == id }) {
			continue
		}
		o := r.beats[id].Observed
		if ok, why := beatHolds(o, snap, r.names); ok {
			s := beatSeen{Beat: id, Seq: seq, Label: label, ElapsedMS: snap.ElapsedMS, Why: why}
			// The lobby comes before anything is done; whatever the
			// game first reports didn't cause it.
			if o.Lobby {
				s.Seq, s.Label = -1, ""
			}
			r.seen = append(r.seen, s)
		}
	}
}
