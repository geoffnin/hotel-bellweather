package game

import (
	"hotel-bellweather/internal/protocol"
	"strings"
	"testing"
)

func joined(runs []protocol.Run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func TestVocabPaneNamesWhatIsInReach(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	if err := s.Add("b", "Bo"); err != nil {
		t.Fatal(err)
	}
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	v := s.VocabPane("a")
	for word, style := range map[string]string{"look": "verb", "ask": "verb.social", "north": "exit", "out": "exit",
		"reception bell": "item.usable", "grandfather clock": "item", "clerk": "name.npc", "Bo": "name.player"} {
		if got := map[bool]map[string]string{true: v.Verbs, false: v.Targets}[style == "verb" || style == "verb.social"][word]; got != style {
			t.Errorf("%q: got %q, want %q", word, got, style)
		}
	}
	if _, self := v.Targets["Alice"]; self {
		t.Error("you aren't a target")
	}
	if len(v.Speech) != 2 {
		t.Errorf("speech verbs %v", v.Speech)
	}
}

func TestEventsCarryTheirStyleAndRoomTitle(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", 0)
	out := apply(t, s, "a", "look", 0)
	var room *protocol.Message
	for i := range out {
		if out[i].Message.Kind == "room" || out[i].Message.Kind == "examine" {
			room = &out[i].Message
		}
	}
	if room == nil || len(room.Runs) == 0 || room.Runs[0].Style != "room.title" || joined(room.Runs) != room.Text {
		t.Fatalf("look: %+v", out)
	}
	help := apply(t, s, "a", "help", 0)[0].Message
	if help.Runs[0].Style != "panel.heading" || joined(help.Runs) != help.Text || !strings.Contains(help.Text, "  look ") {
		t.Fatalf("help runs %+v", help.Runs)
	}
	verbs := 0
	for _, r := range help.Runs {
		if r.Style == "verb" {
			verbs++
		}
	}
	if verbs < 10 {
		t.Fatalf("help marks each usage as a verb, got %d", verbs)
	}
}

func TestChimesSayHowNearTheyAre(t *testing.T) {
	s := party(t)
	apply(t, s, "a", "start", ChimeMS)
	out, _ := s.Advance(2 * ChimeMS)
	styles := map[string]bool{}
	for _, d := range out {
		styles[d.Message.Style] = true
		near := d.Message.Data.(map[string]any)["near"].(bool)
		if near != (d.Message.Style == "chime.near") {
			t.Fatalf("near %v with style %q", near, d.Message.Style)
		}
	}
	if !styles["chime.near"] && !styles["chime.distant"] {
		t.Fatalf("chimes without proximity: %+v", out)
	}
}

func TestNoticeSaysWhoStarts(t *testing.T) {
	s := party(t)
	if n := s.Notice("a", true, false); !strings.Contains(n, s.Code) || !strings.Contains(n, "Type start") {
		t.Fatalf("host: %s", n)
	}
	if n := s.Notice("b", false, false); !strings.Contains(n, "The host types start") {
		t.Fatalf("guest: %s", n)
	}
	if n := s.Notice("a", true, true); strings.Contains(n, s.Code) || !strings.Contains(n, "share") {
		t.Fatalf("sharing host: %s", n)
	}
	s.manifest.AnyoneCanStart = true
	if n := s.Notice("b", false, false); !strings.Contains(n, "Anyone types start") {
		t.Fatalf("anyone can start: %s", n)
	}
}

func TestOfflinePlayersGetNoPanesUntilTheyReturn(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	if err := s.Add("b", "Bo"); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	s.SetConnected("b", false, 0)
	for _, d := range s.Refresh() {
		if d.Recipients[0] == "b" {
			t.Fatalf("a pane for an offline player: %+v", d)
		}
	}
	s.SetConnected("b", true, 0)
	s.Forget("b") // as a resume does
	got := 0
	for _, d := range s.Refresh() {
		if d.Recipients[0] == "b" {
			got++
		}
	}
	if got != 3 {
		t.Fatalf("a returning player gets every pane again, got %d", got)
	}
}
