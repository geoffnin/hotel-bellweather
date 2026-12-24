package world

import (
	"strings"
	"testing"
)

// The hotel's story outline loads as beats, and the loader checks what
// each beat points at. The engine never reads them.
func TestBeatsAreChecked(t *testing.T) {
	const hotel = "../../tests/worlds/hotel-v2"
	w, err := Load(hotel)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Beats) != 9 || w.Beats["beat-door"].Reached.Flag != "door-revealed" || w.Beats["beat-door"].LateMinutes != 9 {
		t.Fatalf("beats = %+v", w.Beats)
	}
	if c := w.Beats["beat-matinee"].Carries; len(c) != 1 || c[0] != "beat-waking" {
		t.Fatalf("matinee carries = %v", c)
	}
	if !w.Beats["beat-ride"].Reached.Lobby {
		t.Fatal("the ride up isn't the lobby beat")
	}
	if n := w.Beats["beat-call"].Next; len(n) != 3 || n[0] != "beat-waking" || n[1] != "beat-coach-leaves" || n[2] != "beat-lights-out" {
		t.Fatalf("call outcomes lead to %v", n)
	}
	if w.Things["beat-door"] {
		t.Fatal("a beat loaded as a thing in the world")
	}
	for _, tc := range []struct{ name, old, new, want string }{
		{"an unknown flag", "flag: \"door-revealed\"\n    }", "flag: \"door-found\"\n    }", "unknown flag door-found"},
		{"a room that isn't one", "enters: \"hidden-room\"", "enters: \"bell\"", "isn't a room"},
		{"an unknown state", "entity: \"board\"\n        state: \"live\"\n      }\n    }\n    turns", "entity: \"board\"\n        state: \"humming\"\n      }\n    }\n    turns", "unknown state board.humming"},
		{"a need that isn't a beat", "needs: \"beat-arrival\"", "needs: \"foyer\"", "isn't another beat"},
		{"a carry to nowhere", "to: \"beat-waking\"", "to: \"beat-later\"", "isn't another beat"},
		{"late before the target", "late_minutes: 9", "late_minutes: 3", "late_minutes comes before"},
		{"two ways to reach it", "start: true", "start: true\n      flag: \"door-revealed\"", "one of lobby, start"},
		{"an outcome to nowhere", "next: \"beat-waking\"", "next: \"beat-later\"", "isn't another beat"},
		{"a workflow running", "entity: \"board\"\n        state: \"live\"\n      }\n    }\n    turns", "running: \"elevator\"\n      }\n    }\n    turns", "not by a workflow running"},
		{"two lobby beats", "start: true", "lobby: true", "only one beat can be"},
		{"a hurried lobby", "lobby: true\n    }", "lobby: true\n    }\n    target_minutes: 2", "no needs, times or pressure"},
		{"a beat before the lobby", "order: 2\n    story: {\n      value: \"Rain", "order: 1\n    story: {\n      value: \"Rain", "comes no later than the lobby beat"},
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
