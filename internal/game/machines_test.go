package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hotel-bellweather/internal/world"
)

// porterWorld is the hotel with a porter who turns into a wolf: a state
// machine keeps whether he is a man or a wolf, and his behaviour does what
// the change means. A curtain lets the moonlight in, and a lamp listens to
// his changes from across the foyer.
const porterWorld = `
entities: {
  id: "porter"
  name: { value: "a porter" }
  location: { in: "foyer" }
  description: { text: { value: "A broad man leaning on a brass trolley." } }
  speech: {
    dialogue: "dialogue/clerk.textproto"
    sets: { name: "wolf" dialogue: "dialogue/wolf.textproto" }
  }
  state_machine: {
    states: { id: "man" values: { name: "mood" value: "calm" } }
    states: { id: "wolf" values: { name: "mood" value: "hungry" } values: { name: "howl" value: "yes" } }
    transitions: { name: "moonrise" from: "man" to: "wolf" }
    transitions: { name: "dawn" from: "wolf" to: "man" }
  }
  behaviour: {
    handlers: {
      event: "changed"
      run: {
        when: {
          conditions: { value: "$state" equals: "wolf" }
          then: { sequence: {
            steps: { rename: { value: "a wolf" } }
            steps: { speak: { set: "wolf" } }
            steps: { say: { text: { value: "The porter's jaw stretches into a muzzle." } } }
          } }
          otherwise: { sequence: {
            steps: { rename: { value: "a porter" } }
            steps: { speak: {} }
          } }
        }
      }
    }
  }
}
entities: {
  id: "curtain"
  name: { value: "curtain" }
  location: { in: "foyer" }
  description: { text: { value: "A heavy velvet curtain over the tall window." } }
  scenery: {}
  usable: {
    actions: {
      verb: VERB_OPEN
      result: { value: "You pull the curtain aside. Moonlight falls across the foyer." }
      observation: { value: "pulls the curtain aside, and moonlight falls across the foyer." }
      send: { to: { entity: "porter" } event: "moonrise" }
    }
  }
}
entities: {
  id: "lamp"
  name: { value: "lamp" }
  location: { in: "foyer" }
  description: { text: { value: "A green-shaded desk lamp." } }
  scenery: {}
  behaviour: {
    handlers: {
      event: "changed"
      from: { entity: "porter" }
      conditions: { value: "$howl" equals: "yes" }
      run: { say: { text: { value: "The lamp flickers." } } }
    }
  }
}
`

const wolfDialogue = `# proto-message: bellweather.world.v2.Dialogue
lines: { on: LINE_ON_GREETING text: { value: "The wolf only growls." } }
lines: { on: LINE_ON_ANYTHING text: { value: "The wolf bares its teeth." } }
`

// porterDir writes the porter world, with edit applied to its additions.
func porterDir(t *testing.T, edit func(string) string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../worlds/hotel")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "world.textproto")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	extra := porterWorld
	if edit != nil {
		extra = edit(extra)
	}
	if err := os.WriteFile(file, append(data, extra...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dialogue", "wolf.textproto"), []byte(wolfDialogue), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func porterGame(t *testing.T) *State {
	t.Helper()
	w, err := world.Load(porterDir(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	s := newGame(t, Compile(w), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	return s
}

func mentions(out []Delivery, text string) bool {
	for _, d := range out {
		for _, r := range d.Message.Runs {
			if strings.Contains(r.Text, text) {
				return true
			}
		}
		if strings.Contains(d.Message.Text, text) {
			return true
		}
	}
	return false
}

// A player's action sends the machine its transition's event. The machine
// changes state and raises changed; the porter's own behaviour renames him
// and switches his dialogue, and the lamp, listening from elsewhere, hears
// the state's values.
func TestStateMachineByTransition(t *testing.T) {
	s := porterGame(t)
	porter := entity("porter")
	if s.stateOf(porter) != "man" || s.name(porter) != "a porter" {
		t.Fatalf("starts as a man: %q %q", s.stateOf(porter), s.name(porter))
	}
	out := apply(t, s, "a", "open curtain", 0)
	if s.stateOf(porter) != "wolf" || s.name(porter) != "a wolf" {
		t.Fatalf("the moonlight turns him: %q %q", s.stateOf(porter), s.name(porter))
	}
	if !mentions(out, "jaw stretches") || !mentions(out, "lamp flickers") {
		t.Fatalf("his behaviour and the lamp react: %+v", out)
	}
	out = apply(t, s, "a", "talk wolf", 0)
	if !mentions(out, "only growls") {
		t.Fatalf("he speaks from the wolf set: %+v", out)
	}
	// No transition named moonrise leaves wolf: nothing changes, nothing
	// is raised.
	if out := s.send(porter, envelope{event: event{name: "moonrise"}}); len(out) != 0 || s.stateOf(porter) != "wolf" {
		t.Fatalf("moonrise from wolf does nothing: %+v", out)
	}
	out = s.send(porter, envelope{event: event{name: "dawn"}})
	if s.stateOf(porter) != "man" || s.name(porter) != "a porter" || mentions(out, "lamp flickers") {
		t.Fatalf("dawn turns him back, and the lamp keeps still: %q %+v", s.stateOf(porter), out)
	}
	if n, _ := s.speechOf(porter); !n.dialogue.(world.Speech).HasLines() || mentions(apply(t, s, "a", "talk porter", 0), "growls") {
		t.Fatal("he speaks from his own dialogue again")
	}
}

// become sets the state directly, whatever the transitions say; an is
// condition reads it; a copied game keeps its own state.
func TestStateMachineBecome(t *testing.T) {
	s := porterGame(t)
	porter := entity("porter")
	copied := s.Clone()
	s.send(porter, envelope{event: event{name: world.BecomeEvent, args: map[string]string{world.StateArg: "wolf"}}})
	if s.stateOf(porter) != "wolf" || copied.stateOf(porter) != "man" {
		t.Fatalf("become: %q, copy %q", s.stateOf(porter), copied.stateOf(porter))
	}
	if !s.matches([]world.Condition{{Entity: "porter", Is: "wolf"}}) || s.matches([]world.Condition{{Entity: "porter", Is: "man"}}) {
		t.Fatal("is reads the state")
	}
	if out := s.send(porter, envelope{event: event{name: world.BecomeEvent, args: map[string]string{world.StateArg: "wolf"}}}); len(out) != 0 {
		t.Fatalf("becoming the state it is in raises nothing: %+v", out)
	}
	s.send(porter, envelope{event: event{name: world.BecomeEvent, args: map[string]string{world.StateArg: "bear"}}})
	if s.stateOf(porter) != "wolf" {
		t.Fatal("become to an unknown state does nothing")
	}
	if snap := s.Snapshot(); snap.Machines["porter"] != "wolf" {
		t.Fatalf("snapshot: %v", snap.Machines)
	}
}

// A handler that changes the machine again before the listeners hear the
// first change leaves them with the newer one only: the lamp, listening
// for the wolf's howl, never hears a wolf that is already a man again.
func TestStateMachineNestedChange(t *testing.T) {
	w, err := world.Load(porterDir(t, func(s string) string {
		return strings.Replace(s, `steps: { rename: { value: "a wolf" } }`, `steps: { send: { to: { self: true } event: "become" args: { name: "state" value: "man" } } }`, 1)
	}))
	if err != nil {
		t.Fatal(err)
	}
	s := newGame(t, Compile(w), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	out := apply(t, s, "a", "open curtain", 0)
	if s.stateOf(entity("porter")) != "man" || mentions(out, "lamp flickers") {
		t.Fatalf("the porter is a man again and the lamp kept still: %q %+v", s.stateOf(entity("porter")), out)
	}
}

// The loader checks machines and the steps that serve them.
func TestStateMachinesAreChecked(t *testing.T) {
	for _, tc := range []struct{ name, old, new, want string }{
		{"a transition to an unknown state", `to: "man"`, `to: "bear"`, `unknown state "bear"`},
		{"a duplicate state", `states: { id: "wolf"`, `states: { id: "man"`, "unique identifiers"},
		{"a transition called become", `name: "dawn"`, `name: "become"`, "other than become"},
		{"a value named like an argument", `name: "mood" value: "calm"`, `name: "state" value: "calm"`, "values need"},
		{"a handler using an argument changed doesn't carry", `value: "$howl"`, `value: "$growl"`, "not $growl"},
		{"a listener of an entity without a machine", `from: { entity: "porter" }`, `from: { entity: "clerk" }`, "has no state machine"},
		{"a become to an unknown state", `event: "moonrise"`, `event: "become" args: { name: "state" value: "bear" }`, `no state "bear"`},
		{"a become without a state", `event: "moonrise"`, `event: "become"`, "without the argument state"},
		{"an unknown event", `event: "moonrise"`, `event: "sunset"`, "no behaviour handler"},
		{"a move to a state name", `steps: { speak: {} }`, `steps: { move: { to: "$state" } }`, "$state never names a place"},
		{"a move to a value that isn't a place", `steps: { speak: {} }`, `steps: { move: { to: "$mood" } }`, `unknown destination "calm"`},
		{"is mixed into a running condition", `conditions: { value: "$howl" equals: "yes" }`, `conditions: { running: "porter" is: "wolf" }`, "running condition"},
		{"an unknown dialogue set", `speak: { set: "wolf" }`, `speak: { set: "bear" }`, `no dialogue set "bear"`},
		{"an is condition on an unknown state", `conditions: { value: "$howl" equals: "yes" }`, `conditions: { entity: "porter" is: "bear" }`, "an is condition"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := porterDir(t, func(s string) string {
				if !strings.Contains(s, tc.old) {
					t.Fatalf("no %q", tc.old)
				}
				return strings.Replace(s, tc.old, tc.new, 1)
			})
			if _, err := world.Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

// A value used as a place must come from every machine a handler hears,
// and a machine's value may be called works, which only pressed reserves.
func TestMachineValuesAsPlaces(t *testing.T) {
	replace := func(s string, pairs ...string) string {
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(s, pairs[i]) {
				t.Fatalf("no %q", pairs[i])
			}
			s = strings.Replace(s, pairs[i], pairs[i+1], 1)
		}
		return s
	}
	works := porterDir(t, func(s string) string {
		return replace(s,
			`name: "mood" value: "calm"`, `name: "works" value: "foyer"`,
			`name: "mood" value: "hungry"`, `name: "works" value: "lounge"`,
			`steps: { speak: {} }`, `steps: { move: { to: "$works" } }`)
	})
	if _, err := world.Load(works); err != nil {
		t.Fatalf("a machine's value called works names a place: %v", err)
	}
	partial := porterDir(t, func(s string) string {
		return replace(s,
			`name: "mood" value: "calm"`, `name: "dest" value: "foyer"`,
			`name: "mood" value: "hungry"`, `name: "dest" value: "lounge"`,
			`from: { entity: "porter" }`, `from: { query: { query: "machines" } }`,
			`conditions: { value: "$howl" equals: "yes" }
      run: { say: { text: { value: "The lamp flickers." } } }`, `run: { move: { to: "$dest" } }
    }
    queries: { name: "machines" with: "state_machine"`) + `
entities: {
  id: "clock"
  name: { value: "clock" }
  location: { in: "foyer" }
  description: { text: { value: "A tall clock." } }
  scenery: {}
  state_machine: {
    states: { id: "tick" }
    states: { id: "tock" }
    transitions: { name: "swing" to: "tock" }
  }
}
`
	})
	if _, err := world.Load(partial); err == nil || !strings.Contains(err.Error(), "every source must always give it") {
		t.Fatalf("a place only one machine gives was accepted: %v", err)
	}
}
