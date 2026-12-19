package world

import (
	"fmt"
	"slices"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Beat is one step of the story as the author tells it: intent, never
// shown to players. Only what the loader checks and playtests read is kept
// here; the prose stays in the entity.
type Beat struct {
	// Links are what in the world makes it happen, as refs.
	Links []string
	// Observed says how a playtest can tell it has happened; zero means
	// it isn't tracked.
	Observed Observed
}

// Observed is how a playtest can tell a beat has happened: the lobby, the
// start, a flag, conditions or a room a player walks into.
type Observed struct {
	Lobby      bool
	Start      bool
	Flag       string
	Conditions []Condition
	Enters     string
}

func beat(b *worldpb.Beat) Beat {
	o := b.GetObserved()
	return Beat{Links: b.GetLinks(),
		Observed: Observed{Lobby: o.GetLobby(), Start: o.GetStart(), Flag: o.GetFlag(), Conditions: conditions(o.GetConditions()), Enters: o.GetEnters()}}
}

// checkBeats finds what is wrong with the beats. An unfinished outline
// mustn't stop the world loading, so these are warnings, not errors.
func (w *World) checkBeats(flags map[string]bool, states map[stateKey]bool) {
	for _, id := range Keys(w.Beats) {
		b := w.Beats[id]
		warn := func(format string, a ...any) {
			w.Warnings = append(w.Warnings, fmt.Sprintf("beat %s: %s", id, fmt.Sprintf(format, a...)))
		}
		for _, l := range b.Links {
			if why := w.badRef(l, flags, states); why != "" {
				warn("links to %s, %s", l, why)
			}
		}
		o, set := b.Observed, 0
		for _, on := range []bool{o.Lobby, o.Start, o.Flag != "", len(o.Conditions) > 0, o.Enters != ""} {
			if on {
				set++
			}
		}
		if set > 1 {
			warn("observed takes one of lobby, start, flag, conditions or enters")
		}
		if o.Flag != "" && !flags[o.Flag] && o.Flag != StartedFlag {
			warn("observed by flag %s, which nothing sets", o.Flag)
		}
		if _, ok := w.Rooms[o.Enters]; o.Enters != "" && !ok {
			warn("observed on entering %q, which isn't a room", o.Enters)
		}
		for _, c := range o.Conditions {
			// The editor watches states and places; a run under way is
			// momentary and isn't story state.
			if c.Running != "" {
				warn("observed by states or places, not by a workflow running")
				continue
			}
			if err := w.checkConditions(states, id, []Condition{c}); err != nil {
				warn("%s", strings.TrimPrefix(err.Error(), "entity "+id+": "))
			}
		}
	}
}

// badRef says why a link from a beat names nothing, or "".
func (w *World) badRef(ref string, flags map[string]bool, states map[stateKey]bool) string {
	kind, rest, _ := strings.Cut(ref, ":")
	switch kind {
	case "flag":
		if !flags[rest] && rest != StartedFlag {
			return "which nothing sets"
		}
	case "state":
		entity, key, _ := strings.Cut(rest, ".")
		if !states[stateKey{entity, key}] {
			return "a state nothing sets"
		}
	case "item":
		if !w.Portable[rest] {
			return "which isn't a thing players can carry"
		}
	case "file":
		file, line, hasLine := strings.Cut(rest, "#")
		d, ok := w.talk[file]
		if !ok {
			return "which isn't a dialogue file anyone speaks"
		}
		if hasLine && !slices.ContainsFunc(d.GetLines(), func(l *worldpb.Line) bool { return l.GetId() == line }) {
			return "a line id the file doesn't have"
		}
	default:
		entity, part, hasPart := strings.Cut(ref, "#")
		e, ok := w.entities[entity]
		if !ok {
			return "which isn't an entity"
		}
		if hasPart && !slices.Contains(momentIDs(e), part) {
			return "an action or handler id the entity doesn't have"
		}
	}
	return ""
}

// momentIDs are the stable ids of an entity's actions and workflow
// handlers.
func momentIDs(e *worldpb.Entity) []string {
	var ids []string
	for _, a := range e.GetUsable().GetActions() {
		if a.GetId() != "" {
			ids = append(ids, a.GetId())
		}
	}
	for _, h := range e.GetWorkflow().GetHandlers() {
		if h.GetId() != "" {
			ids = append(ids, h.GetId())
		}
	}
	return ids
}

// checkMomentIDs checks an entity's action and handler ids: identifiers,
// each used once, so links to them stay put when the lists are reordered.
func checkMomentIDs(e *worldpb.Entity) error {
	seen := map[string]bool{}
	for _, id := range momentIDs(e) {
		if !identifier.MatchString(id) {
			return fmt.Errorf("entity %s: %q isn't a valid action or handler id", e.GetId(), id)
		}
		if seen[id] {
			return fmt.Errorf("entity %s: two of its actions or handlers have the id %q", e.GetId(), id)
		}
		seen[id] = true
	}
	return nil
}
