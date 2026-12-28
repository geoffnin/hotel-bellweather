package core

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// streams is what each player read since the last call, as "stream: text"
// lines, so a test can tell a command's reply from news in the world
// stream.
func streams(g *Game) map[Entity][]string {
	out := map[Entity][]string{}
	for _, l := range g.Out() {
		out[l.Player] = append(out[l.Player], l.Stream+": "+l.Text)
	}
	return out
}

func lights(t *testing.T) *Game {
	t.Helper()
	g, _, err := Load(std, "testdata/lights", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// Six rooms with a light switch each; the office, the library and the
// pantry share the east-wing circuit, and its breaker is in the lobby.
// Players hear a light change only in their own room, and only when it
// really changes: a room whose switch is already off hears nothing when
// the power goes.
func TestLightsOnACircuit(t *testing.T) {
	g := lights(t)
	place := func(name string, room Entity) Entity {
		p := g.Join(name)
		if err := g.move(p, room, "", nil); err != nil {
			t.Fatal(err)
		}
		g.drain()
		return p
	}
	ann := place("Ann", "office")
	bo := place("Bo", "library")
	cy := place("Cy", "lobby")
	dee := place("Dee", "kitchen")
	streams(g)
	check := func(step string, got map[Entity][]string, want map[Entity]string) {
		t.Helper()
		for _, p := range []Entity{ann, bo, cy, dee} {
			if have, w := strings.Join(got[p], "\n"), want[p]; have != w {
				t.Errorf("%s: %s read\n%s\nwant\n%s", step, g.nameOf(p), have, w)
			}
		}
	}
	lit := func(room Entity) bool { return g.Has(room+"-switch", "Lit") }

	// Bo switches the library light off before the power cut.
	g.Command(bo, "flip switch")
	check("Bo switches off", streams(g), map[Entity]string{
		bo: "command: You flip the light switch off.\ncommand: The lights go out.",
	})

	// Cy cuts the east wing. Ann's office goes dark and she sees it; Bo's
	// library was dark already, so he hears nothing; the kitchen isn't on
	// the circuit.
	g.Command(cy, "throw breaker")
	check("Cy cuts the power", streams(g), map[Entity]string{
		cy:  "command: You throw the east wing breaker down. Somewhere down the corridor, a relay clunks.",
		ann: "world: The lights go out.",
	})
	if lit("office") || lit("library") || lit("pantry") || !lit("kitchen") || !lit("lobby") {
		t.Error("the breaker should darken the office, library and pantry and nothing else")
	}

	// With no power, Ann's switch changes but her light doesn't.
	g.Command(ann, "flip switch")
	g.Command(ann, "flip switch")
	check("Ann tries her switch", streams(g), map[Entity]string{
		ann: "command: You flip the light switch off.\ncommand: You flip the light switch on.\ncommand: Nothing happens.",
	})

	// Power back: the office light, switched on, comes back on; the
	// library's, switched off, stays off, and Bo hears nothing.
	g.Command(cy, "throw breaker")
	check("Cy restores the power", streams(g), map[Entity]string{
		cy:  "command: You throw the east wing breaker up. Somewhere down the corridor, a relay clunks.",
		ann: "world: The lights come on.",
	})
	if !lit("office") || lit("library") || !lit("pantry") {
		t.Error("power back should relight the office and pantry, and leave the library switched off")
	}

	// Others in the room see who works a switch.
	if err := g.move(dee, "library", "", nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
	streams(g)
	g.Command(bo, "flip switch")
	check("Bo switches on with Dee there", streams(g), map[Entity]string{
		bo:  "command: You flip the light switch on.\ncommand: The lights come on.",
		dee: "world: Bo flips the light switch on.\nworld: The lights come on.",
	})
}

// A field that names a group must name one that some entity is in,
// written out in full, wherever the field is: in a component or in a
// component a StateMachine state holds.
func TestGroupNameMustHaveMembers(t *testing.T) {
	inState := `states { name: "off" data { [lights.Breaker] { circuit: "cellar" } } }`
	for _, c := range []struct{ name, from, to, want string }{
		{"typo", `circuit: "east-wing"`, `circuit: "east-wnig"`,
			`breaker: Breaker.circuit: no entity is in the group "east-wnig"`},
		{"path", `circuit: "east-wing"`, `circuit: "$self.names.name"`,
			`breaker: Breaker.circuit: "$self.names.name": a group is named in full, not by a reference path`},
		{"in a state", `states { name: "off" }
      states { name: "on" }
      transitions { trigger: "throw"`, inState + `
      states { name: "on" }
      transitions { trigger: "throw"`,
			`breaker: Breaker.circuit: no entity is in the group "cellar"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS("testdata/lights")); err != nil {
				t.Fatal(err)
			}
			world := filepath.Join(dir, "world.textproto")
			b, err := os.ReadFile(world)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), c.from) {
				t.Fatalf("the world has no %q", c.from)
			}
			if err := os.WriteFile(world, []byte(strings.Replace(string(b), c.from, c.to, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			_, _, err = Load(std, dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("load: %v\nwant an error containing %q", err, c.want)
			}
		})
	}
}
