package game

import (
	"hotel-bellweather/internal/world"
	"testing"
)

func TestPartyReport(t *testing.T) {
	w, err := world.Load("../../tests/worlds/kings-road-v2")
	if err != nil {
		t.Fatal(err)
	}
	d := Compile(w)
	for choice, won := range map[string]bool{"pardon": true, "warrant": false} {
		t.Run(choice, func(t *testing.T) {
			s := newGame(t, d, "a")
			if err := s.Add("b", "Bob"); err != nil {
				t.Fatal(err)
			}
			s.started = true
			if err := s.move(s.host, entity("throne-room")); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Apply("a", "use "+choice, 0, nil); err != nil || s.ending != "" {
				t.Fatalf("expected blocked choice, got %v", err)
			}
			if err := s.move(entity("ring"), s.host); err != nil {
				t.Fatal(err)
			}
			if !won {
				// The outcome comes from the action that ends the game, not
				// from a flag something else might have set.
				s.Flags[world.WonFlag] = true
			}
			if _, err := s.Apply("a", "use "+choice, 0, nil); err != nil {
				t.Fatal(err)
			}
			reports := func() map[string]bool {
				got := map[string]bool{}
				for _, delivery := range s.Refresh() {
					if delivery.Message.Type == "report" {
						got[delivery.Recipients[0]] = delivery.Message.Pane.(map[string]any)["won"].(bool)
					}
				}
				return got
			}
			if got := reports(); len(got) != 2 || got["a"] != won || got["b"] != won {
				t.Fatalf("reports: %v", got)
			}
			s.Advance(1000)
			if s.ElapsedMS != 0 || len(reports()) != 0 || s.View("a").Phase != "finished" {
				t.Fatal("expected stable final state")
			}
			s.Forget("b")
			if got := reports(); len(got) != 1 || got["b"] != won {
				t.Fatalf("reconnect: %v", got)
			}
			if _, err := s.Apply("a", "drop ring", 1000, nil); err == nil {
				t.Fatal("accepted command after ending")
			}
			for _, input := range []string{"look", "inventory", "map", "say well played", "help"} {
				if _, err := s.Apply("a", input, 1000, nil); err != nil {
					t.Fatalf("%s after ending: %v", input, err)
				}
			}
		})
	}
}
