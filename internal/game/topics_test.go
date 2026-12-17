package game

import (
	"hotel-bellweather/internal/protocol"
	"strings"
	"testing"
)

// The hotel's clerk speaks in topics: a greeting that names topics, tones
// that change which line wins and the party's rapport, lines remembered as
// heard, and what others in the room overhear.
func TestClerkTopics(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	if err := s.Add("b", "Bo"); err != nil {
		t.Fatal(err)
	}
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	say := func(input string) (string, []Delivery) {
		t.Helper()
		out := apply(t, s, "a", input, 0)
		text, ok := find(out, "a", "command", "dialogue")
		if !ok {
			t.Fatalf("%s: no dialogue", input)
		}
		return text, out
	}
	text, out := say("talk clerk")
	if !strings.Contains(text, "brass key") || !s.topics["key"] || !s.topics["lounge"] {
		t.Fatalf("greeting: %q, topics %v", text, s.topics)
	}
	if note, _ := find(out, "a", "command", "topics"); !strings.Contains(note, "New topic: brass key, lounge") {
		t.Fatalf("topic note: %q", note)
	}
	for _, m := range out {
		if m.Message.Kind == "dialogue" && (len(m.Message.Runs) < 3 || m.Message.Runs[0].Text != `"Evening. Looking for the ` || m.Message.Runs[1] != (protocol.Run{Text: "brass key", Style: "topic"})) {
			t.Fatalf("topic words are runs in the topic style: %+v", m.Message.Runs)
		}
	}
	if text, _ = say("ask clerk where did you leave the key?"); !strings.Contains(text, "beside the cold tea") || s.rapport["clerk"] != 0 {
		t.Fatalf("ask: %q rapport %d", text, s.rapport["clerk"])
	}
	if text, _ = say("ask clerk about the key"); !strings.Contains(text, "as I said") {
		t.Fatalf("heard before: %q", text)
	}
	text, out = say("charm clerk about key")
	if !strings.Contains(text, "Between us") || s.rapport["clerk"] != 1 || !s.topics["manager"] {
		t.Fatalf("charm: %q rapport %d", text, s.rapport["clerk"])
	}
	if heard, _ := find(out, "b", "world", "dialogue"); !strings.Contains(heard, "murmurs something to") {
		t.Fatalf("overheard: %q", heard)
	}
	say("charm clerk about key")
	if s.rapport["clerk"] != 1 {
		t.Fatal("a line moves rapport only the first time")
	}
	if text, _ = say("press clerk about key"); !strings.Contains(text, "Keys are for guests") || s.rapport["clerk"] != 0 {
		t.Fatalf("press: %q rapport %d", text, s.rapport["clerk"])
	}
	if text, _ = say("ask clerk do you sell pizza"); !strings.Contains(text, "Couldn't say") {
		t.Fatalf("anything: %q", text)
	}
	if text, _ = say("ask clerk who are you"); !strings.Contains(text, "Alder") || !s.Flags["clerk-introduced"] {
		t.Fatalf("who: %q", text)
	}
	s.rapport["clerk"] = 2
	if text, _ = say("ask alder about the manager"); !strings.Contains(text, "after dark") {
		t.Fatalf("warm: %q", text)
	}
	if text, _ = say("press alder"); !strings.Contains(text, "back") {
		t.Fatalf("press with no topic greets: %q", text)
	}
	// The bell is still a button: press on a thing presses it.
	if _, err := s.Apply("a", "press bell", 0, nil); err != nil {
		t.Fatal(err)
	}
	_, err := s.Apply("a", "show key to clerk", 0, nil)
	hasCode(t, err, "NOT_CARRIED")
}
