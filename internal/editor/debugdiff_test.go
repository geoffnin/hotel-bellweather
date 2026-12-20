package editor

import (
	"slices"
	"testing"

	"hotel-bellweather/internal/game"
)

func TestDiffListsWhatChanged(t *testing.T) {
	a := game.Snapshot{
		Locations: map[string]string{"key": "vault", "lamp": "hall", "player:1": "foyer"},
		Flags:     []string{"old"},
		States:    []string{"door.open"},
		Runs:      []game.SnapRun{{Owner: "car", Fibers: []game.SnapFiber{{Steps: []string{"sequence 1/3"}}}}},
		Players:   []game.SnapPlayer{{ID: "player:1", Name: "Ada", Connected: true}},
		Rapport:   map[string]int{},
	}
	b := game.Snapshot{
		Started:   true,
		Locations: map[string]string{"key": "player:1", "ghost": "hall", "player:1": "hall"},
		Flags:     []string{"new"},
		States:    []string{"door.locked"},
		Runs:      []game.SnapRun{{Owner: "car", Fibers: []game.SnapFiber{{Steps: []string{"sequence 2/3"}}}}, {Owner: "grille", Fibers: []game.SnapFiber{{Steps: []string{"wait 500 ms"}}}}},
		Players:   []game.SnapPlayer{{ID: "player:1", Name: "Ada"}, {ID: "player:2", Name: "Bo", Connected: true}},
		Rapport:   map[string]int{"clerk": 1},
	}
	var got []string
	for _, c := range diff(a, b) {
		got = append(got, c.Subject+": "+c.Text)
	}
	want := []string{
		": the game starts",
		"ghost: ghost appears in hall",
		"key: key moves from vault to Ada",
		"lamp: lamp leaves play (was in hall)",
		"player:1: Ada moves from foyer to hall",
		"flag:new: flag new is set",
		"flag:old: flag old is cleared",
		"door: door.locked becomes true",
		"door: door.open is no longer true",
		"car: car's behaviour moves on to sequence 2/3",
		"grille: grille's behaviour starts (at wait 500 ms)",
		"clerk: rapport with clerk goes from 0 to 1",
		"player:1: Ada disconnects",
		"player:2: Bo joins",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("diff:\n%q\nwant:\n%q", got, want)
	}
	if len(diff(b, b)) != 0 {
		t.Fatal("a snapshot differs from itself")
	}
}
