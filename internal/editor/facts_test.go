package editor

import (
	"reflect"
	"slices"
	"testing"
)

func TestFactsIndexTheHotel(t *testing.T) {
	w, err := Open("../../worlds/hotel", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	fx := w.Facts()
	// The index comes out the same every time, moments in the same order.
	for range 5 {
		if again := w.Facts(); !reflect.DeepEqual(again.Moments, fx.Moments) {
			t.Fatal("two indexes of the same world list moments differently")
		}
	}
	facts := map[string]Fact{}
	for _, f := range fx.Facts {
		facts[f.ID] = f
	}
	moments := map[string]Moment{}
	for _, m := range fx.Moments {
		moments[m.ID] = m
	}
	for _, f := range fx.Facts {
		for _, list := range [][]string{f.Sets, f.Clears, f.Reads, f.ReadsNot} {
			for _, id := range list {
				if _, ok := moments[id]; !ok {
					t.Errorf("fact %s names unknown moment %s", f.ID, id)
				}
			}
		}
	}
	started := facts["flag:started"]
	if !slices.Contains(started.Sets, "engine:start") || started.Engine == "" {
		t.Errorf("started = %+v, want set by the engine", started)
	}
	door := facts["flag:door-revealed"]
	if !slices.Contains(door.Sets, "bell/usable.actions[0]") || !slices.Contains(door.Reads, "hallway-east") || !slices.Contains(door.Reads, "dialogue/clerk.textproto#lines[7]") {
		t.Errorf("door-revealed = %+v, want set by the bell, read by the east passage and a clerk line", door)
	}
	if m := moments["hallway-east"]; m.Kind != "exit" || m.Room != "hallway" {
		t.Errorf("hallway-east moment = %+v", m)
	}
	key := facts["item:key"]
	if !slices.Contains(key.Sets, "take:key") || !slices.Contains(key.Reads, "panel/usable.actions[0]") {
		t.Errorf("item:key = %+v, want taken and needed by the panel", key)
	}
	if moon := facts["state:moon.lit"]; !slices.Contains(moon.Sets, "moon/usable.actions[0]") || !slices.Contains(moon.Clears, "moon/usable.actions[0]") {
		t.Errorf("a switch should both set and clear its state: %+v", moon)
	}
	if testing.Verbose() {
		for _, f := range fx.Facts {
			t.Logf("%s sets=%v clears=%v reads=%v not=%v", f.ID, f.Sets, f.Clears, f.Reads, f.ReadsNot)
		}
	}
}
