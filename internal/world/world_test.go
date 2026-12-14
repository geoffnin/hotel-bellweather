package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if a := w.Items["bell"].Actions["use"]; a.Flag != "door-revealed" || a.Effect == nil || a.Effect.Room != "hallway" {
		t.Fatalf("bell action: %+v", a)
	}
	clerk := w.NPCs["clerk"]
	for question, want := range map[string]string{
		"where did you leave the brass key?": "I left the brass key in the lounge, beside the cold tea.",
		"what is the bell for":               "It calls me to the desk. That's what it's supposed to do.",
		"about the key and the bell":         "Which did you want to ask about, the key or the bell?",
		"sing me a song":                     "What would you like to know? You could ask, “Where did you leave the key?” or “What does the bell do?”",
	} {
		if got, _, _ := clerk.Answer(question, nil); got != want {
			t.Errorf("%q: got %q, want %q", question, got, want)
		}
	}
	if got, _, _ := clerk.Answer("what did the bell do", map[string]bool{"door-revealed": true}); got != "It rang here. Something answered from the hallway." {
		t.Errorf("flag variant: %q", got)
	}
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
		{"missing exit", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `to: "gallery"`, `to: "missing"`, 1)
		}, "unknown exit target"},
		{"unknown flag", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `requires: "annex-open"`, `requires: "missing"`, 1)
		}, "unknown flag"},
		{"unknown field", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `id: "atrium"`, `id: "atrium"`+"\n  colour: \"red\"", 1)
		}, `observatory.textproto: proto:`},
		{"wrong header", "car.textproto", func(s string) string {
			return strings.Replace(s, "bellweather.world.v2.Collection", "bellweather.world.v1.Area", 1)
		}, `first line must be "# proto-message: bellweather.world.v2.Collection"`},
		{"escape", "observatory.textproto", nil, "escapes"},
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
		{"escape", nil, "escapes directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := filepath.Join("dialogue", "clerk.textproto")
			root := copyWorld(t, "../../worlds/hotel", rel, tc.edit)
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "npc clerk") ||
				!strings.Contains(err.Error(), rel) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected contextual error containing %q for %s, got %v", tc.want, rel, err)
			}
		})
	}
}

func TestWorldFingerprintIncludesDialogueFiles(t *testing.T) {
	before, err := Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	root := copyWorld(t, "../../worlds/hotel", filepath.Join("dialogue", "clerk.textproto"), func(s string) string {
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
		s = strings.Replace(s, `include: "car.textproto"`, "", 1)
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
		{"id shared across files", "car.textproto", func(s string) string {
			return strings.Replace(s, `id: "shuttle"`, `id: "atrium"`, 1)
		}, "duplicate entity atrium"},
		{"unsupported component", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `id: "coin"`, `id: "coin"`+"\n  intro: {}", 1)
		}, "entity coin: the intro component is not supported on item entities yet"},
		{"two kinds", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `id: "annex"`, `id: "annex"`+"\n  zone: {}", 1)
		}, "has more than one of world, zone, room and exit"},
		{"room outside a zone", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `in: "observatory"`, `in: "gallery"`, 1)
		}, "location must name a zone"},
		{"empty entity", "observatory.textproto", func(s string) string {
			return strings.Replace(s, "entities: {", "entities: {\n  id: \"nothing\"\n}\nentities: {", 1)
		}, "entity nothing has no components"},
		{"clashing directions", "observatory.textproto", func(s string) string {
			return strings.Replace(s, `direction: "north"`, `direction: "east"`, 1)
		}, "room atrium has two east exits"},
		{"nested include", "car.textproto", func(s string) string {
			return strings.Replace(s, "entities: {", "include: \"observatory.textproto\"\nentities: {", 1)
		}, "only world.textproto may include"},
		{"no world entity", manifestFile, func(s string) string {
			return strings.Replace(s, "  world: {}\n", "", 1)
		}, "the intro component is not supported on item entities yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, obs, tc.file, tc.edit)
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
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
	root := copyWorld(t, "../../tests/worlds/observatory", "observatory.textproto", func(s string) string {
		return strings.Replace(s, "  location: {\n    in: \"atrium\"\n  }\n", "  location: {\n    in: \"observatory\"\n  }\n", 1)
	})
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), `location must name a room, not "observatory"`) {
		t.Fatalf("got %v", err)
	}
}

func TestOffstageThingsLoad(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", "observatory.textproto", func(s string) string {
		return strings.Replace(s, "  location: {\n    in: \"atrium\"\n  }\n", "", 1)
	})
	w, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if w.Items["coin"].Room != "" {
		t.Fatalf("coin should start offstage, got %q", w.Items["coin"].Room)
	}
}

func TestClocksStayPut(t *testing.T) {
	root := copyWorld(t, "../../tests/worlds/observatory", "observatory.textproto", func(s string) string {
		return strings.Replace(s, `id: "coin"`, `id: "coin"`+"\n  clock: {\n    near: { value: \"tick\" }\n    far: { value: \"tock\" }\n  }", 1)
	})
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "can't be portable or offstage") {
		t.Fatalf("got %v", err)
	}
}
