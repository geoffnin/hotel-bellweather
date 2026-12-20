package editor

import (
	"fmt"
	"slices"
	"strings"

	"hotel-bellweather/internal/game"
)

// A change is one difference between two pictures of a running game, as
// the debugger lists it. Subject is what a breakpoint watches: an entity
// id, "flag:<name>", or "player:<id>".
type change struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// diff lists what changed from a to b.
func diff(a, b game.Snapshot) []change {
	var out []change
	add := func(subject, format string, args ...any) {
		out = append(out, change{subject, fmt.Sprintf(format, args...)})
	}
	if !a.Started && b.Started {
		add("", "the game starts")
	}
	if a.Ending == "" && b.Ending != "" {
		result := "lost"
		if b.Won {
			result = "won"
		}
		add("", "the game ends (%s): %s", result, b.Ending)
	}
	// Players go by their names.
	names := map[string]string{}
	for _, p := range append(slices.Clone(a.Players), b.Players...) {
		names[p.ID] = p.Name
	}
	name := func(e string) string {
		if n, ok := names[e]; ok {
			return n
		}
		return e
	}
	for _, e := range keys(a.Locations, b.Locations) {
		from, to := a.Locations[e], b.Locations[e]
		switch {
		case from == to:
		case from == "":
			add(e, "%s appears in %s", name(e), name(to))
		case to == "":
			add(e, "%s leaves play (was in %s)", name(e), name(from))
		default:
			add(e, "%s moves from %s to %s", name(e), name(from), name(to))
		}
	}
	for _, f := range added(a.Flags, b.Flags) {
		add("flag:"+f, "flag %s is set", f)
	}
	for _, f := range added(b.Flags, a.Flags) {
		add("flag:"+f, "flag %s is cleared", f)
	}
	for _, st := range added(a.States, b.States) {
		add(owner(st), "%s becomes true", st)
	}
	for _, st := range added(b.States, a.States) {
		add(owner(st), "%s is no longer true", st)
	}
	runs := func(s game.Snapshot) map[string]string {
		m := map[string]string{}
		for _, r := range s.Runs {
			var at []string
			for _, f := range r.Fibers {
				if len(f.Steps) > 0 {
					at = append(at, f.Steps[len(f.Steps)-1])
				}
			}
			m[r.Owner] = strings.Join(at, ", ")
		}
		return m
	}
	ra, rb := runs(a), runs(b)
	for _, o := range keys(ra, rb) {
		was, ok := ra[o]
		now, still := rb[o]
		switch {
		case !ok && still:
			add(o, "%s's behaviour starts (at %s)", o, now)
		case ok && !still:
			add(o, "%s's behaviour ends", o)
		case was != now:
			add(o, "%s's behaviour moves on to %s", o, now)
		}
	}
	for _, e := range keys(a.Rapport, b.Rapport) {
		if a.Rapport[e] != b.Rapport[e] {
			add(e, "rapport with %s goes from %d to %d", e, a.Rapport[e], b.Rapport[e])
		}
	}
	pa := map[string]bool{}
	for _, p := range a.Players {
		pa[p.ID] = p.Connected
	}
	for _, p := range b.Players {
		was, ok := pa[p.ID]
		switch {
		case !ok:
			add(p.ID, "%s joins", p.Name)
		case was != p.Connected && p.Connected:
			add(p.ID, "%s reconnects", p.Name)
		case was != p.Connected:
			add(p.ID, "%s disconnects", p.Name)
		}
	}
	return out
}

// owner is the entity of an "entity.state" string.
func owner(st string) string {
	if i := strings.LastIndex(st, "."); i > 0 {
		return st[:i]
	}
	return st
}

// keys are the keys of two maps, sorted, each once.
func keys[V any](a, b map[string]V) []string {
	var out []string
	for k := range a {
		out = append(out, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// added is what b has that a doesn't.
func added(a, b []string) []string {
	var out []string
	for _, x := range b {
		if !slices.Contains(a, x) {
			out = append(out, x)
		}
	}
	return out
}
