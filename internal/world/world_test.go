package world

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

func TestIndependentWorldDirectories(t *testing.T) {
	w, err := Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	hotel, err := Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	if w.Entry != "atrium" || hotel.Entry != "foyer" || w.Fingerprint == hotel.Fingerprint {
		t.Fatal("content not isolated")
	}
	again, err := Load("../../tests/worlds/observatory")
	if err != nil || again.Fingerprint != w.Fingerprint {
		t.Fatal("unstable fingerprint", err)
	}
}

func TestHotelContentSurvivesConversion(t *testing.T) {
	w, err := Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	hallway := w.Rooms["hallway"]
	if e := hallway.Exits["east"]; e.To != "hidden-room" || !e.Sound || e.Requires != "door-revealed" {
		t.Fatalf("hallway east exit: %+v", e)
	}
	if w.Rooms["foyer"].Exits["east"].Sound {
		t.Fatal("the vault door must not carry sound")
	}
	if a := w.Actions["bell"]["use"]; a.Flag != "door-revealed" || a.Effect == nil || a.Effect.Room != "hallway" {
		t.Fatalf("bell action: %+v", a)
	}
	clerk := w.Speech["clerk"]
	never := func(int) int { return 0 }
	for _, tc := range []struct {
		topic   string
		tone    Tone
		rapport int
		flags   map[string]bool
		want    string
	}{
		{"key", ToneAsk, 0, nil, "I left the brass key in the {lounge}, beside the cold tea."},
		{"key", ToneCharm, 0, nil, "Between us?"},
		{"bell", ToneAsk, 0, map[string]bool{"door-revealed": true}, "It rang here."},
		{"hotel", ToneAsk, 2, nil, "Older than it looks"},
		{"radio", ToneAsk, 0, nil, "Couldn't say."},
		{"", ToneAsk, -1, nil, "You again."},
	} {
		l, ok := clerk.Pick(tc.topic, tc.tone, tc.rapport, tc.flags, never)
		if !ok || !strings.HasPrefix(l.Text, tc.want) {
			t.Errorf("%s %v %d: %q", tc.topic, tc.tone, tc.rapport, l.Text)
		}
	}
}

func TestLinesAreChecked(t *testing.T) {
	cases := []struct{ from, to, want string }{
		{`topic: "bell"`, `topic: "nobody"`, `topic "nobody" is not an entity`},
		{`{lounge}`, `{nowhere}`, `{nowhere} is not an entity`},
		{`on: LINE_ON_ANYTHING`, `on: LINE_ON_GREETING`, "needs a greeting line and an anything line"},
		{`rapport_at_least: 2`, `flags: "no-such-flag"`, `unknown flag "no-such-flag"`},
	}
	for _, tc := range cases {
		dir := copyWorld(t, "../../worlds/hotel", "dialogue/clerk.textproto", func(s string) string { return strings.Replace(s, tc.from, tc.to, 1) })
		if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s -> %s: %v", tc.from, tc.to, err)
		}
	}
}

// questionHotel is the hotel with the clerk's dialogue as questions and
// phrasings, as it was before topic dialogue, for the matcher's checks.
func questionHotel(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../worlds/hotel")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/clerk-questions.textproto")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dialogue", "clerk.textproto"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// copyWorld copies a world into a temporary directory and applies one edit.
func copyWorld(t *testing.T, src, file string, edit func(string) string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, file)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		changed := edit(string(data))
		if changed == string(data) {
			t.Fatalf("edit did not change %s", file)
		}
		if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		return root
	}
	// No edit: replace the file with a symlink that leaves the world directory.
	outside := filepath.Join(t.TempDir(), filepath.Base(file))
	if err := os.WriteFile(outside, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestInvalidWorldsFailBeforeListening(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		edit func(string) string
		want string
	}{
		{"missing exit", manifestFile, func(s string) string {
			return strings.Replace(s, `to: "gallery"`, `to: "missing"`, 1)
		}, "unknown exit target"},
		{"unknown flag", manifestFile, func(s string) string {
			return strings.Replace(s, `requires: "annex-open"`, `requires: "missing"`, 1)
		}, "unknown flag"},
		{"unknown field", manifestFile, func(s string) string {
			return strings.Replace(s, `id: "atrium"`, `id: "atrium"`+"\n  colour: \"red\"", 1)
		}, `world.textproto: proto:`},
		{"wrong header", manifestFile, func(s string) string {
			return strings.Replace(s, "bellweather.world.v2.Collection", "bellweather.world.v1.Area", 1)
		}, `first line must be "# proto-message: bellweather.world.v2.Collection"`},
		{"escape", manifestFile, nil, "escapes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, "../../tests/worlds/observatory", tc.file, tc.edit)
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestInvalidDialogueFailsAtLoad(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(string) string
		want string
	}{
		{"unknown clarification question", func(s string) string {
			return strings.Replace(s, `questions: "bell"`, `questions: "missing"`, 1)
		}, `clarification 1 names unknown question "missing"`},
		{"clarification without phrasings", func(s string) string {
			return strings.Replace(s, "phrasings: {\n    value: \"[about] the (key and the bell|bell and the key)\"\n  }\n", "", 1)
		}, "clarification 1 needs at least one phrasing"},
		{"phrasing with a line break", func(s string) string {
			return strings.Replace(s, `value: "what is the [reception] bell for"`, `value: "what is the [reception] bell for\n- topic:key"`, 1)
		}, "question bell has a phrasing with a line break"},
		{"malformed phrasing", func(s string) string {
			return strings.Replace(s, `value: "what is the [reception] bell for"`, `value: "what is the [reception bell for"`, 1)
		}, `question bell phrasing "what is the [reception bell for": invalid trigger`},
		{"phrasing in two questions", func(s string) string {
			return strings.Replace(s, `value: "(where does|where did) the hallway lead"`, `value: "what is the [reception] bell for"`, 1)
		}, "duplicate trigger"},
		{"unknown flag", func(s string) string {
			return strings.ReplaceAll(s, "door-revealed", "missing")
		}, "unknown flag"},
		{"ending the game", func(s string) string {
			return strings.Replace(s, "  variant: {\n    when_flag: \"door-revealed\"", "  sets: \""+WonFlag+"\"\n  variant: {\n    when_flag: \"door-revealed\"", 1)
		}, "only an action can end the game"},
		{"escape", nil, "escapes directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := filepath.Join("dialogue", "clerk.textproto")
			root := copyWorld(t, questionHotel(t), rel, tc.edit)
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "npc clerk") ||
				!strings.Contains(err.Error(), rel) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected contextual error containing %q for %s, got %v", tc.want, rel, err)
			}
		})
	}
}

func TestWorldFingerprintIncludesDialogueFiles(t *testing.T) {
	src := questionHotel(t)
	before, err := Load(src)
	if err != nil {
		t.Fatal(err)
	}
	root := copyWorld(t, src, filepath.Join("dialogue", "clerk.textproto"), func(s string) string {
		return strings.Replace(s, "where can i find", "where do i find", 1)
	})
	after, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if before.Fingerprint == after.Fingerprint {
		t.Fatal("dialogue changes must change the world fingerprint")
	}
}

func TestStartingRoom(t *testing.T) {
	single := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, `start: "shuttle"`, `start: "atrium"`, 1)
	})
	if w, err := Load(single); err != nil || w.StartingRoom != w.Entry {
		t.Fatalf("single zone: %v", err)
	}
	invalid := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, `start: "shuttle"`, `start: "missing"`, 1)
	})
	if _, err := Load(invalid); err == nil || !strings.Contains(err.Error(), "unknown spawn start room") {
		t.Fatalf("bad start: %v", err)
	}
}

func TestEntityTableRules(t *testing.T) {
	const obs = "../../tests/worlds/observatory"
	for _, tc := range []struct {
		name string
		file string
		edit func(string) string
		want string
	}{
		{"duplicate id", manifestFile, func(s string) string {
			return strings.Replace(s, `id: "shuttle"`, `id: "atrium"`, 1)
		}, "duplicate entity atrium"},
		{"unsupported combination", manifestFile, func(s string) string {
			return strings.Replace(s, `id: "coin"`, `id: "coin"`+"\n  scenery: {}", 1)
		}, "entity coin has portable and scenery, which can't be combined yet"},
		{"missing requirement", manifestFile, func(s string) string {
			return strings.Replace(s, `id: "coin"`, `id: "coin"`+"\n  intro: {}", 1)
		}, "entity coin has intro, which needs world too"},
		{"two of world, zone, room and exit", manifestFile, func(s string) string {
			return strings.Replace(s, `id: "annex"`, `id: "annex"`+"\n  zone: {}", 1)
		}, "has zone and room, which can't be combined yet"},
		{"room outside a zone", manifestFile, func(s string) string {
			return strings.Replace(s, `in: "observatory"`, `in: "gallery"`, 1)
		}, "location must name a zone"},
		{"clashing directions", manifestFile, func(s string) string {
			return strings.Replace(s, `direction: "north"`, `direction: "east"`, 1)
		}, "room atrium has two east exits"},
		{"old include", manifestFile, func(s string) string {
			return strings.Replace(s, "entities: {", "include: \"other.textproto\"\nentities: {", 1)
		}, "include is no longer supported"},
		{"old include after a brace", manifestFile, func(s string) string {
			return strings.Replace(s, "\n}\nentities: {", "\n} include: \"other.textproto\"\nentities: {", 1)
		}, "include is no longer supported"},
		{"old include with a comment before its colon", manifestFile, func(s string) string {
			return strings.Replace(s, "entities: {", "include # old\n: \"other.textproto\"\nentities: {", 1)
		}, "include is no longer supported"},
		{"details on an item", manifestFile, func(s string) string {
			return strings.Replace(s, `value: "TEST COIN: only one per game."
    }`, `value: "TEST COIN: only one per game."
    }
    details: { names: "edge" text: { value: "Milled." } }`, 1)
		}, "supported on rooms only"},
		{"a detail without a name", manifestFile, func(s string) string {
			return strings.Replace(s, `value: "TEST ATRIUM: a switch and a keeper."
    }`, `value: "TEST ATRIUM: a switch and a keeper."
    }
    details: { text: { value: "Nameless." } }`, 1)
		}, "a detail needs a name and text"},
		{"two detail names alike", manifestFile, func(s string) string {
			return strings.Replace(s, `value: "TEST ATRIUM: a switch and a keeper."
    }`, `value: "TEST ATRIUM: a switch and a keeper."
    }
    details: { names: "floor" text: { value: "A." } }
    details: { names: "Floor" text: { value: "B." } }`, 1)
		}, "unique in the room"},
		{"two player templates", manifestFile, func(s string) string {
			return strings.Replace(s, "entities: {", "entities: { id: \"p1\" player: {} }\nentities: { id: \"p2\" player: {} }\nentities: {", 1)
		}, "at most one entity with the player component"},
		{"old ride field", manifestFile, func(s string) string {
			return strings.Replace(s, "  intro: {\n", "  intro: {\n    ride: { value: \"Bump.\" }\n", 1)
		}, "the intro field ride is now waiting"},
		{"old workflow field", manifestFile, func(s string) string {
			return strings.Replace(s, "  portable: {}\n", "  portable: {}\n  workflow: { handlers: { event: \"poke\" } }\n", 1)
		}, "the entity field workflow is now behaviour"},
		{"introduction with an unknown flag", manifestFile, func(s string) string {
			return strings.Replace(s, "  portable: {}\n", "  portable: {}\n  introduction: { name: { value: \"Lucky coin\" } when: \"nope\" }\n", 1)
		}, "an introduction needs a name and a known flag"},
		{"an empty alias", manifestFile, func(s string) string {
			return strings.Replace(s, "  portable: {}\n", "  portable: {}\n  aliases: { words: \" \" }\n", 1)
		}, "an alias can't be empty"},
		{"old ride field inline", manifestFile, func(s string) string {
			return strings.Replace(s, "  intro: {\n", "  intro: { ride_ms: 1000 ride { value: \"Bump.\" }\n", 1)
		}, "the intro field ride"},
		{"old ride field after a comment", manifestFile, func(s string) string {
			return strings.Replace(s, "  intro: {\n", "  intro: {\n    ride # old\n    { value: \"Bump.\" }\n", 1)
		}, "the intro field ride"},
		{"old ride field after a brace", manifestFile, func(s string) string {
			return strings.Replace(s, "  intro: {\n", "  intro: { waiting { value: \"Bump.\" }ride { value: \"Bump.\" }\n", 1)
		}, "the intro field ride"},
		{"no world entity", manifestFile, func(s string) string {
			return strings.Replace(s, "  world: {}\n", "", 1)
		}, "has intro, which needs world too"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, obs, tc.file, tc.edit)
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestEntityWithNoComponentsLoads(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, "entities: {", "entities: {\n  id: \"nothing\"\n  name: { value: \"Nothing yet\" }\n}\nentities: {", 1)
	})
	w, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if w.thing("nothing") || w.Names["nothing"] != "Nothing yet" {
		t.Fatal("an entity with no components is a thing")
	}
}

func TestIncludeInCommentsAndTextIsFine(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		s = strings.Replace(s, "entities: {", "# include: \"other.textproto\"\nentities: {", 1)
		return strings.Replace(s, `value: "`, `value: "include: this. `, 1)
	})
	if _, err := Load(root); err != nil {
		t.Fatal(err)
	}
}

func TestComponentRulesCoverTheSchema(t *testing.T) {
	fields := (&worldpb.Entity{}).ProtoReflect().Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if f.Name() == "id" || f.Name() == "name" {
			continue
		}
		if _, ok := rules[string(f.Name())]; !ok {
			t.Errorf("component %s has no rule", f.Name())
		}
	}
	for a, r := range rules {
		for _, b := range r.With {
			if !slices.Contains(rules[b].With, a) {
				t.Errorf("%s combines with %s, but not the other way round", a, b)
			}
		}
		for _, b := range r.Requires {
			if !slices.Contains(r.With, b) {
				t.Errorf("%s requires %s but can't be combined with it", a, b)
			}
		}
	}
}

func TestOneExitEntityServesBothRooms(t *testing.T) {
	w, err := Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	there, back := w.Rooms["hallway"].Exits["east"], w.Rooms["hidden-room"].Exits["west"]
	if there.To != "hidden-room" || back.To != "hallway" || there.Requires != back.Requires || !back.Sound {
		t.Fatalf("hallway east %+v, hidden-room west %+v", there, back)
	}
	if w.Rooms["foyer"].Zone != "hotel" || w.Rooms["car"].Zone != "car-zone" {
		t.Fatalf("zones: foyer %q, car %q", w.Rooms["foyer"].Zone, w.Rooms["car"].Zone)
	}
}

func TestThingsMustBeInRooms(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, "  location: {\n    in: \"atrium\"\n  }\n", "  location: {\n    in: \"observatory\"\n  }\n", 1)
	})
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), `location must name a room, not "observatory"`) {
		t.Fatalf("got %v", err)
	}
}

func TestOffstageThingsLoad(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, "  location: {\n    in: \"atrium\"\n  }\n", "", 1)
	})
	w, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, placed := w.Spawn["coin"]; placed {
		t.Fatalf("coin should start offstage, got %q", w.Spawn["coin"])
	}
}

func TestMultipleClockOwners(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, `id: "coin"`, `id: "coin" clock: {near:{value:"tick"} far:{value:"tock"} interval_ms:250}`, 1)
	})
	w, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Clocks) != 2 || w.Clocks["coin"].IntervalMS != 250 || !w.Portable["coin"] {
		t.Fatal(w.Clocks)
	}

}

// floored puts every observatory room on a ground floor, adds an empty upper
// floor and plots the atrium and the gallery.
func floored(s string) string {
	s = strings.ReplaceAll(s, `in: "observatory"`, `in: "ground"`)
	s = strings.Replace(s, `id: "atrium"`, `id: "atrium"`+"\n  plot: { x: 0 y: 0 icons: \"bed\" fill: \"#a9d6f2\" }", 1)
	s = strings.Replace(s, `id: "gallery"`, `id: "gallery"`+"\n  plot: { x: 0 y: -1 }", 1)
	return s + `entities: {
  id: "ground"
  name: { value: "Ground floor" }
  floor: { label: "G" }
  location: { in: "observatory" }
}
entities: {
  id: "upper"
  name: { value: "Upper floor" }
  floor: { label: "1" order: -1 }
  location: { in: "observatory" }
}
`
}

func TestFloorsAndPlots(t *testing.T) {
	const obs = "../../tests/worlds/observatory"
	w, err := Load(copyWorld(t, obs, manifestFile, floored))
	if err != nil {
		t.Fatal(err)
	}
	atrium := w.Rooms["atrium"]
	if atrium.Zone != "observatory" || atrium.Floor != "ground" {
		t.Fatalf("atrium zone %q floor %q", atrium.Zone, atrium.Floor)
	}
	if p := w.Plots["atrium"]; p == nil || p.X != 0 || p.Y != 0 || !slices.Equal(p.Icons, []string{"bed"}) || p.Fill != "#a9d6f2" {
		t.Fatalf("atrium plot %+v", w.Plots["atrium"])
	}
	if p := w.Plots["tower"]; p != nil {
		t.Fatalf("tower should be unplaced, got %+v", p)
	}
	if f := w.Floors["upper"]; f != (Floor{Zone: "observatory", Name: "Upper floor", Label: "1", Order: -1}) {
		t.Fatalf("upper floor %+v", f)
	}

	for _, tc := range []struct {
		name string
		edit func(string) string
		want string
	}{
		{"same cell", func(s string) string {
			return strings.Replace(floored(s), "x: 0 y: -1", "x: 0 y: 0", 1)
		}, "entity gallery is plotted on the same cell as room atrium (0, 0)"},
		{"room left off the floors", func(s string) string {
			return strings.Replace(floored(s), `in: "ground"`, `in: "observatory"`, 1)
		}, "zone observatory has floors, so the room's location must name one of them"},
		{"floor outside a zone", func(s string) string {
			return strings.Replace(floored(s), "floor: { label: \"1\" order: -1 }\n  location: { in: \"observatory\" }", "floor: { label: \"1\" }\n  location: { in: \"atrium\" }", 1)
		}, `entity upper: a floor's location must name a zone, not "atrium"`},
		{"floor without a label", func(s string) string {
			return strings.Replace(floored(s), `label: "1" `, "", 1)
		}, "entity upper needs a name and a label"},
		{"two floors with one label", func(s string) string {
			return strings.Replace(floored(s), `label: "1"`, `label: "G"`, 1)
		}, `entity upper has the label "G", like floor ground`},
		{"bad fill", func(s string) string {
			return strings.Replace(floored(s), `"#a9d6f2"`, `"blue"`, 1)
		}, `plot color "blue" must be #rrggbb`},
		{"empty icon", func(s string) string {
			return strings.Replace(floored(s), `icons: "bed"`, `icons: " "`, 1)
		}, "must be a name or symbol"},
		{"plot on a thing", func(s string) string {
			return strings.Replace(s, `id: "coin"`, `id: "coin"`+"\n  plot: {}", 1)
		}, "entity coin has portable and plot, which can't be combined yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(copyWorld(t, obs, manifestFile, tc.edit)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestInvalidBehaviorReferences(t *testing.T) {
	for _, tc := range []struct{ name, from, to, want string }{
		{"seat", "world: {}", `world: {seats:"guest"}`, "the world field seats is gone"},
		{"shout range", "world: {}", "world: {shout_hops:-1}", "shout_hops must be nonnegative"},
		{"say range", "world: {}", "world: {say_hops:-1}", "say_hops must be nonnegative"},
		{"clock range", "clock: {", "clock: { sound_hops:-1", "invalid clock"},
		{"clock", "clock: {", "clock: { interval_ms:-1", "invalid clock"},
		{"command", "verb: VERB_USE", `command: "look"`, "reserved action command"},
		{"duplicate verb", "verb: VERB_USE", `command: "unlock" verb: VERB_USE`, "reserved action command"},
		{"state", "verb: VERB_USE", `verb: VERB_USE state:"on"`, "choose either flag or state"},
		{"requires", "verb: VERB_USE", `verb: VERB_USE requires_item:"switch"`, "must be portable"},
		{"unwritten state", `requires: "annex-open"`, `conditions:{entity:"coin" state:"open"}`, "unknown state coin.open"},
		{"destination", "verb: VERB_USE", `verb: VERB_USE changes:{entity:"coin" move_to:"lost"}`, "unknown destination"},
		{"target", "verb: VERB_USE", `verb: VERB_USE changes:{entity:"lost" set:"on"}`, "invalid state target"},
		{"ambiguous", "verb: VERB_USE", `verb: VERB_USE changes:{entity:"coin" set:"on" remove:true}`, "exactly one operation"},
		{"move room", "verb: VERB_USE", `verb: VERB_USE changes:{entity:"atrium" remove:true}`, "cannot move"},
		{"cycle", "portable: {}", `portable:{} container:{}`, "location cycle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
				if tc.name == "cycle" {
					s = strings.Replace(s, `in: "atrium"`, `in: "coin"`, 1)
				}
				return strings.Replace(s, tc.from, tc.to, 1)
			})
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestNoClockNoEntryAndAPlayerLimitLoad(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		i := strings.Index(s, "  clock: {")
		j := strings.Index(s[i:], "\n  }\n") + i + len("\n  }\n")
		s = s[:i] + s[j:]
		return strings.Replace(s, `    entry: "atrium"`, `    max_players: 6`, 1)
	})
	w, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Clocks) != 0 || w.Entry != "" || w.MaxPlayers != 6 {
		t.Fatalf("clocks %v, entry %q, max %d", w.Clocks, w.Entry, w.MaxPlayers)
	}
}

func TestSummaryDetailsAndPlayerTemplateLoad(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		s = strings.Replace(s, `value: "TEST ATRIUM: a switch and a keeper."
    }`, `value: "TEST ATRIUM: a switch and a keeper."
    }
    summary: { value: "TEST ATRIUM again." }
    details: { names: "Brass  Rail" names: "rail" text: { value: "TEST RAIL." } }`, 1)
		return strings.Replace(s, "entities: {", "entities: {\n  id: \"traveller\"\n  player: {}\n  description: { text: { value: \"{name} looks road-worn.\" } }\n}\nentities: {", 1)
	})
	w, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	a := w.Descriptions["atrium"]
	if a.Summary != "TEST ATRIUM again." || len(a.Details) != 1 || a.Details[0].Names[0] != "brass rail" || a.Details[0].Text != "TEST RAIL." {
		t.Fatalf("%+v", a)
	}
	if w.PlayerDescription != "{name} looks road-worn." {
		t.Fatal(w.PlayerDescription)
	}
	if w.thing("traveller") {
		t.Fatal("the player template is not a thing")
	}
}

func TestRideInTextIsFine(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", manifestFile, func(s string) string {
		return strings.Replace(s, "TEST ROAD: the dome comes into view.", "TEST ROAD: a long ride: { bumpy } # ride: no", 1)
	})
	if _, err := Load(root); err != nil {
		t.Fatal(err)
	}
}

func TestDocksAndMovingRooms(t *testing.T) {
	const hotel = "../../worlds/hotel"
	w, err := Load(hotel)
	if err != nil {
		t.Fatal(err)
	}
	if d := w.Docks["shaft-1"]; d.Floor != "first-floor" || d.Exits["east"].To != "landing" {
		t.Fatalf("shaft-1 = %+v", d)
	}
	if r := w.Rooms["elevator"]; r.Dock != "shaft-b" || r.Floor != "cellar-floor" || len(r.Exits) != 0 {
		t.Fatalf("elevator = %+v", r)
	}
	for _, tc := range []struct{ name, old, new, want string }{
		{"exit straight to a moving room", "to: \"shaft-g\"", "to: \"elevator\"", "docks, so its ways out come from its dock"},
		{"two rooms in one dock", "entities: {\n  id: \"lounge\"", "entities: {\n  id: \"cage\"\n  name: { value: \"Cage\" }\n  room: {}\n  location: { in: \"shaft-b\" }\n  description: { text: { value: \"A cage.\" } }\n}\nentities: {\n  id: \"lounge\"", "both start in dock shaft-b"},
		{"unknown flag on a one-way dock exit", "from: \"hallway\"\n    direction: \"west\"\n    to: \"shaft-g\"\n    back: \"east\"", "from: \"shaft-g\"\n    direction: \"east\"\n    to: \"hallway\"\n    requires: \"nope\"", "unknown flag nope"},
		{"a moving room with a plot", "  location: {\n    in: \"shaft-b\"\n  }\n  description", "  location: {\n    in: \"shaft-b\"\n  }\n  plot: {}\n  description", "drawn at its dock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string { return strings.Replace(s, tc.old, tc.new, 1) })
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

// An effect is text shown in a room, so its target must be a room: a named
// thing or zone is rejected, for immediate and delayed effects alike.
func TestEffectsTargetRooms(t *testing.T) {
	const hotel = "../../worlds/hotel"
	const effect = "effect: {\n        room: \"hallway\""
	later := func(room string) string {
		return "later: {\n        after_ms: 10\n        effect: {\n          room: \"" + room + "\"\n          text: {\n            value: \"Something stirs.\"\n          }\n        }\n      }\n      " + effect
	}
	root := copyWorld(t, hotel, manifestFile, func(s string) string { return strings.Replace(s, effect, later("foyer"), 1) })
	if _, err := Load(root); err != nil {
		t.Fatalf("a delayed effect in a room: %v", err)
	}
	for _, tc := range []struct{ name, new, want string }{
		{"an effect in a thing", "effect: {\n        room: \"bell\"", "invalid effect"},
		{"an effect in a zone", "effect: {\n        room: \"hotel\"", "invalid effect"},
		{"a delayed effect in a thing", later("bell"), "invalid later effect"},
		{"a delayed effect in a zone", later("hotel"), "invalid later effect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string { return strings.Replace(s, effect, tc.new, 1) })
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
