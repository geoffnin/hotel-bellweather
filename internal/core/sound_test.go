package core

import (
	"fmt"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"
)

// cues takes each player's sound cues, written "name", "name loop",
// "name stop", with " -6dB" when quieter.
func cues(g *Game, players ...Entity) map[Entity][]string {
	out := map[Entity][]string{}
	for _, p := range players {
		for _, c := range g.Sounds(p) {
			s := c.Sound
			switch {
			case c.Stop:
				s += " stop"
			case c.Loop:
				s += " loop"
			}
			if c.VolumeDB != 0 {
				s += fmt.Sprintf(" %gdB", c.VolumeDB)
			}
			out[p] = append(out[p], s)
		}
	}
	return out
}

func wantCues(t *testing.T, who string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s heard %q, want %q", who, got, want)
	}
}

// TestHotelSounds: rain on the car's roof and the wipers from the moment
// a player sits in the car; the wipers stop when the car parks, the radio
// plays for whoever is in the car while it is on, and the rain and radio
// stop for a player who gets out onto the front steps, where rain drums
// on the awning. Footsteps reach everyone in a room when someone walks
// in, but not for a key dropped on the floor; rain on the lounge
// windows, a little quieter, until they leave.
func TestHotelSounds(t *testing.T) {
	g := world(t, "hotel")
	ann := g.Join("Ann")
	bo := g.Join("Bo")
	c := cues(g, ann, bo)
	wantCues(t, "Ann on joining", c[ann], "rain-car loop", "wipers loop -2dB")
	wantCues(t, "Bo on joining", c[bo], "rain-car loop", "wipers loop -2dB")

	g.Command(bo, "use radio")
	c = cues(g, ann, bo)
	wantCues(t, "Ann, as Bo turns the radio on", c[ann], "radio loop -4dB")
	wantCues(t, "Bo, turning the radio on", c[bo], "radio loop -4dB")

	g.Start(ann)
	heard(g)
	c = cues(g, ann, bo)
	wantCues(t, "Ann, as the car parks", c[ann], "wipers stop -2dB")
	wantCues(t, "Bo, as the car parks", c[bo], "wipers stop -2dB")
	g.Command(ann, "go out")
	c = cues(g, ann, bo)
	wantCues(t, "Ann, getting out", c[ann], "rain-car stop", "radio stop -4dB", "steps-stone", "rain-roof loop")
	wantCues(t, "Bo, still in the car", c[bo])

	g.Command(bo, "use radio")
	wantCues(t, "Bo, turning the radio off", cues(g, bo)[bo], "radio stop -4dB")
	g.Command(bo, "go out")
	c = cues(g, ann, bo)
	wantCues(t, "Ann, as Bo comes in", c[ann], "steps-stone")
	wantCues(t, "Bo, getting out", c[bo], "rain-car stop", "steps-stone", "rain-roof loop")

	// Something dropped isn't someone walking in.
	move(t, g, "key", "awning")
	wantCues(t, "Ann, as the key lands", cues(g, ann)[ann])

	move(t, g, ann, "lounge")
	c = cues(g, ann, bo)
	wantCues(t, "Ann in the lounge", c[ann], "rain-roof stop", "steps-carpet", "rain-glass loop -3dB")
	wantCues(t, "Bo on the steps", c[bo])
	move(t, g, ann, "foyer")
	wantCues(t, "Ann in the foyer", cues(g, ann)[ann], "rain-glass stop -3dB", "steps-stone")

	// A sound that carries a room: the bell in the foyer, heard from the
	// lobby, quieter, but not from the lounge beyond it.
	cara := g.Join("Cara")
	move(t, g, bo, "lobby-west")
	move(t, g, cara, "lounge")
	cues(g, ann, bo, cara)
	m, err := g.newComponent("Sound")
	if err != nil {
		t.Fatal(err)
	}
	if err := prototext.Unmarshal([]byte(`on: "look" play: "bell" about: "by" within: 1 volume_db: -2`), m); err != nil {
		t.Fatal(err)
	}
	g.put("foyer", m)
	g.Command(ann, "look")
	c = cues(g, ann, bo, cara)
	wantCues(t, "Ann, in the foyer", c[ann], "bell -2dB")
	wantCues(t, "Bo, a room away", c[bo], "bell -8dB")
	wantCues(t, "Cara, two rooms away", c[cara])
}

// move moves an entity as a system would, and handles the signals.
func move(t *testing.T, g *Game, e, to Entity) {
	t.Helper()
	g.begin()
	if err := g.move(e, to, "", nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
}
