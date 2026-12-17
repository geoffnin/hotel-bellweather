package game

import (
	"hotel-bellweather/internal/world"
	"strings"
	"testing"
)

// find returns the text of the first delivery of kind on stream to id.
func find(out []Delivery, id, stream, kind string) (string, bool) {
	for _, d := range out {
		m := d.Message
		if m.Stream == stream && m.Kind == kind && strings.Contains(strings.Join(d.Recipients, " "), id) {
			return m.Text, true
		}
	}
	return "", false
}

func TestRoomTextFirstVisitThenBrief(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	out := apply(t, s, "a", "north", 0)
	full, ok := find(out, "a", "command", "moved")
	if !ok || !strings.Contains(full, "TEST GALLERY") || !strings.Contains(full, "Exits:") {
		t.Fatalf("a first visit should show the whole room in the command stream: %q", full)
	}
	if note, _ := find(out, "a", "world", "room"); strings.Contains(note, "TEST GALLERY") || !strings.HasPrefix(note, "Test gallery") {
		t.Fatalf("the world stream should get a short note: %q", note)
	}
	apply(t, s, "a", "south", 0)
	apply(t, s, "b", "use test switch", 0)
	out = apply(t, s, "a", "north", 0)
	brief, _ := find(out, "a", "command", "moved")
	if strings.Contains(brief, "TEST GALLERY") {
		t.Fatalf("a return visit should be brief: %q", brief)
	}
	if !strings.Contains(brief, "TEST REVEALED") || !strings.Contains(brief, "New way: east.") {
		t.Fatalf("a return visit should say what changed: %q", brief)
	}
	out = apply(t, s, "a", "look", 0)
	if text, _ := find(out, "a", "command", "examine"); !strings.Contains(text, "TEST GALLERY") {
		t.Fatalf("look shows the whole room: %q", text)
	}
}

func TestLookAtPeopleAndThings(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	for input, want := range map[string]string{
		"look test switch":        "TEST SWITCH",
		"examine the test switch": "TEST SWITCH",
		"describe test switch":    "TEST SWITCH",
		"x test switch":           "TEST SWITCH",
		"look keeper":             "Test keeper is here.",
		"look at the test keeper": "Test keeper is here.",
		"look b":                  "b is here with you.",
		"examine":                 "TEST ATRIUM",
	} {
		out := apply(t, s, "a", input, 0)
		if text, _ := find(out, "a", "command", "examine"); !strings.Contains(text, want) {
			t.Errorf("%s: got %q, want %q", input, text, want)
		}
	}
	if _, err := s.Apply("a", "look unicorn", 0, nil); err == nil {
		t.Fatal("looking at nothing should fail")
	}
}

func TestWaitingAndPacedOpening(t *testing.T) {
	s := party(t)
	s.manifest.Waiting = []string{"RIDE ONE", "RIDE TWO"}
	s.manifest.WaitingMS = 1000
	s.manifest.OpeningPaceMS = 500
	s.waitingAt = 1000
	if out, _ := s.Advance(999); len(out) != 0 {
		t.Fatal("no ride line before it is due")
	}
	first, _ := find(must(s.Advance(1000)), "d", "world", "travel")
	if first != "RIDE ONE" && first != "RIDE TWO" {
		t.Fatalf("ride line: %q", first)
	}
	if out := must(s.Advance(1500)); len(out) != 0 {
		t.Fatal("the next line waits at least ride_ms")
	}
	out := must(s.Advance(5000))
	if second, _ := find(out, "a", "world", "travel"); second == first || second == "" || len(out) != 1 {
		t.Fatalf("a stall plays one line, never the same one twice running: %v", out)
	}
	if gap := s.waitingAt - 5000; gap < 1000 || gap > 2000 {
		t.Fatalf("the next line comes after ride_ms to twice that, not %d", gap)
	}
	out = apply(t, s, "a", "start", 5000)
	if text, _ := find(out, "a", "world", "travel"); text != s.manifest.Opening[0] {
		t.Fatalf("start plays the first arrival line: %v", out)
	}
	if s.parent(playerID("a")) != entity(s.manifest.StartingRoom) {
		t.Fatal("the party waits for the arrival to play out")
	}
	if out, _ := s.Advance(6000); len(out) == 0 {
		t.Fatal("no ride lines once started, only the arrival")
	} else if _, ride := find(out, "a", "world", "travel"); !ride {
		t.Fatalf("arrival line: %v", out)
	}
	s.Advance(60_000)
	if s.parent(playerID("a")) != entity(s.manifest.Entry) || s.parent(playerID("d")) != entity(s.manifest.Entry) {
		t.Fatal("the party arrives after the last line")
	}
}

func must(out []Delivery, _ bool) []Delivery { return out }

func TestASwitchTurnsOnAndOff(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	s.actions[entity("switch")]["use"] = world.Action{Result: "ON", Observation: "turns it on.", Flag: "on", Repeat: "ALREADY ON",
		Undo: "OFF", UndoObservation: "turns it off."}
	for _, want := range []string{"ON", "OFF", "ON"} {
		out := apply(t, s, "a", "use test switch", 0)
		if text, _ := find(out, "a", "command", "interaction"); text != want {
			t.Fatalf("got %q, want %q", text, want)
		}
		if s.Flags["on"] != (want == "ON") {
			t.Fatal("the flag follows the switch")
		}
	}
}

func TestSceneryCanBeLookedAtButIsNotListed(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	pane := s.RoomPane("a")
	for _, thing := range pane.Things {
		if thing.Name == "windshield wipers" || thing.Name == "first aid kit" {
			t.Fatalf("scenery is in the room pane: %+v", pane.Things)
		}
	}
	for _, input := range []string{"look wipers", "examine windshield wipers", "look kit", "describe the radio"} {
		if text, _ := find(apply(t, s, "a", input, 0), "a", "command", "examine"); text == "" {
			t.Errorf("%s: nothing to see", input)
		}
	}
	if text, _ := find(apply(t, s, "a", "look", 0), "a", "command", "examine"); strings.Contains(text, "wipers,") {
		t.Fatalf("scenery is in the room's list of things: %q", text)
	}
}

func TestCapitalizeKeepsWholeRunes(t *testing.T) {
	for in, want := range map[string]string{"": "", "the clerk": "The clerk", "éloïse": "Éloïse"} {
		if got := capitalize(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestLookAtAPlayerWithAnArticle(t *testing.T) {
	s := party(t)
	p := s.players[playerID("b")]
	p.name = "The Doctor"
	s.players[playerID("b")] = p
	for _, input := range []string{"look the doctor", "look doctor"} {
		if text, _ := find(apply(t, s, "a", input, 0), "a", "command", "examine"); text != "The Doctor is here with you." {
			t.Errorf("%s: %q", input, text)
		}
	}
}

func TestAReturnAfterSomethingStoppedShowsTheRoomAgain(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	s.Flags["annex-open"] = true
	apply(t, s, "a", "north", 0)
	apply(t, s, "a", "south", 0)
	delete(s.Flags, "annex-open")
	brief, _ := find(apply(t, s, "a", "north", 0), "a", "command", "moved")
	if !strings.Contains(brief, "TEST GALLERY") || strings.Contains(brief, "TEST REVEALED") {
		t.Fatalf("got %q", brief)
	}
}
