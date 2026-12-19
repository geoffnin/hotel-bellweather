package world

import (
	"slices"
	"strings"
	"testing"
)

// The hotel's story loads as beats: intent with links into the world and,
// for most, a way for a playtest to tell they happened. The engine never
// reads them.
func TestBeatsAreChecked(t *testing.T) {
	const hotel = "../../worlds/hotel"
	w, err := Load(hotel)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Warnings) > 0 {
		t.Fatalf("the hotel has warnings: %v", w.Warnings)
	}
	if len(w.Beats) != 7 || w.Beats["beat-door"].Observed.Flag != "door-revealed" || !slices.Contains(w.Beats["beat-door"].Links, "bell#ring") {
		t.Fatalf("beats = %+v", w.Beats)
	}
	if !w.Beats["beat-ride"].Observed.Lobby {
		t.Fatal("the ride up isn't observed in the lobby")
	}
	if w.Things["beat-door"] {
		t.Fatal("a beat loaded as a thing in the world")
	}
	// A broken beat warns; the world still loads.
	for _, tc := range []struct{ name, old, new, want string }{
		{"an unknown flag", "flag: \"door-revealed\"\n    }\n  }", "flag: \"door-found\"\n    }\n  }", "observed by flag door-found"},
		{"a room that isn't one", "enters: \"hidden-room\"", "enters: \"bell\"", "isn't a room"},
		{"an unknown state", "observed: {\n      conditions: {\n        entity: \"board\"\n        state: \"live\"", "observed: {\n      conditions: {\n        entity: \"board\"\n        state: \"humming\"", "unknown state board.humming"},
		{"two ways to observe it", "start: true", "start: true\n      flag: \"door-revealed\"", "one of lobby, start"},
		{"a workflow running", "observed: {\n      conditions: {\n        entity: \"board\"\n        state: \"live\"", "observed: {\n      conditions: {\n        running: \"elevator\"", "not by a workflow running"},
		{"a link to nothing", "links: \"hallway-east\"", "links: \"hallway-far\"", "isn't an entity"},
		{"a link to an unknown action", "links: \"bell#ring\"", "links: \"bell#knock\"", "id the entity doesn't have"},
		{"a link to an unknown flag", "links: \"hallway-east\"", "links: \"flag:door-found\"", "which nothing sets"},
		{"a link to a file nobody speaks", "links: \"hallway-east\"", "links: \"file:dialogue/nobody.textproto\"", "isn't a dialogue file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string {
				if !strings.Contains(s, tc.old) {
					t.Fatalf("hotel has no %q", tc.old)
				}
				return strings.Replace(s, tc.old, tc.new, 1)
			})
			w, err := Load(root)
			if err != nil {
				t.Fatalf("a broken beat stopped the world loading: %v", err)
			}
			if !slices.ContainsFunc(w.Warnings, func(s string) bool { return strings.Contains(s, tc.want) }) {
				t.Fatalf("expected a warning containing %q, got %v", tc.want, w.Warnings)
			}
		})
	}
	// Ids on actions and handlers are identifiers, each used once.
	for _, tc := range []struct{ name, old, new, want string }{
		{"a duplicate id", "id: \"answer\"", "id: \"answer\"\n    }\n    actions: {\n      verb: VERB_OPEN\n      id: \"answer\"", "two of its actions or handlers"},
		{"a bad id", "id: \"ring\"", "id: \"Ring it\"", "isn't a valid action or handler id"},
		{"a beat with a location", "id: \"beat-arrival\"", "id: \"beat-arrival\"\n  location: {\n    in: \"foyer\"\n  }", "can't be combined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string {
				if !strings.Contains(s, tc.old) {
					t.Fatalf("hotel has no %q", tc.old)
				}
				return strings.Replace(s, tc.old, tc.new, 1)
			})
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
