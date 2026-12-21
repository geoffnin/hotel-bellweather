package game

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"hotel-bellweather/internal/protocol"
)

func TestCoreWorldPlaysThroughTheSession(t *testing.T) {
	if !IsCoreWorld("../../worlds/playground") || IsCoreWorld("../../worlds/hotel") {
		t.Fatal("IsCoreWorld can't tell the playground from the hotel")
	}
	d, _, err := CompileCore("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	if w := d.World(); w.ID != "playground" || w.Name != "The Bellweather Annex" {
		t.Fatalf("world %+v", w)
	}
	s, err := d.New("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := s.Arrival("ann", false)
	if len(out) == 0 || out[0].Message.Stream != "command" {
		t.Fatalf("arrival %+v", out)
	}
	panes := map[string]any{}
	for _, d := range s.Refresh() {
		panes[d.Message.Type] = d.Message.Pane
	}
	room, _ := panes["room"].(*protocol.RoomPane)
	if room == nil || room.Name != "The Lobby" || len(room.Exits) != 3 {
		t.Fatalf("room pane %+v", panes["room"])
	}
	m, _ := panes["map"].(*protocol.MapPane)
	if m == nil || m.Map != "floor-g" || m.Zone == nil || len(m.Zone.Floors) != 3 || m.Nodes["lobby"].State != "visited" || m.Nodes["corridor"].State != "remembered" {
		raw, _ := json.Marshal(panes["map"])
		t.Fatalf("map pane %s", raw)
	}
	if v, _ := panes["vocab"].(*protocol.VocabPane); v == nil || v.Verbs["ring"] == "" || v.Targets["bell"] != "item.usable" {
		t.Fatalf("vocab pane %+v", panes["vocab"])
	}
	if s.Refresh() != nil {
		t.Error("unchanged panes were sent again")
	}

	out, err = s.Apply("ann", "north", 2000, nil)
	if err != nil || len(out) == 0 {
		t.Fatalf("north: %v %+v", err, out)
	}
	raw, _ := json.Marshal(s.Refresh())
	t.Logf("after north: %s", raw)
	if v := s.View("ann"); v.Room.ID != "corridor" || v.Phase != "playing" || v.Self.Name != "Ann" {
		t.Fatalf("view %+v", v)
	}
	if err := s.Add("bo", "Bo"); err != nil {
		t.Fatal(err)
	}
	if out := s.Arrival("bo", true); len(out) == 0 {
		t.Fatal("Bo arrived without a word")
	}
	out, _ = s.Apply("ann", "help", 3000, nil)
	if len(out) != 1 || out[0].Message.Kind != "help" {
		t.Fatalf("help %+v", out)
	}
}

// A failed operation's candidate state is thrown away; what the world's
// timers told meanwhile must still reach the players.
func TestFailedOperationKeepsTimerOutput(t *testing.T) {
	d, _, err := CompileCore("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	// The clock strikes 90 s into play; Ann is in the lobby, out of earshot,
	// so she goes up to the gallery first.
	for _, step := range []string{"north", "up"} {
		if _, err := s.Apply("ann", step, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	s.Refresh()
	failed := s.Clone()
	failed.Advance(90000)
	if err := failed.Add("ann", "Ann"); err == nil {
		t.Fatal("Ann joined twice")
	}
	s.Advance(90001)
	var told []string
	for _, d := range s.Refresh() {
		told = append(told, d.Message.Text)
	}
	if !slices.ContainsFunc(told, func(t string) bool { return strings.Contains(t, "strikes 12") }) {
		t.Fatalf("the strike was lost with the failed operation: %q", told)
	}
}
