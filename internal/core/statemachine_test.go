package core

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// machine is the current state of e's StateMachine with that name.
func machine(g *Game, e Entity, name string) string {
	for _, m := range g.comps[e]["StateMachine"] {
		if g.rawMsg(m, "name") == name {
			return text(g.rawMsg(m, "current"))
		}
	}
	return "no machine " + name
}

func vault(t *testing.T) (*Game, Entity) {
	t.Helper()
	g, _, err := Load(std, "testdata/vault", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ann := g.Join("Ann")
	said(g, ann)
	return g, ann
}

// The vault door's two machines, its guards and its timed swing, played
// through the verbs.
func TestStateMachineVault(t *testing.T) {
	g, ann := vault(t)
	door := func() string { return machine(g, "iron-door", "") }
	lock := func() string { return machine(g, "iron-door", "lock") }

	expect(t, do(g, ann, "open door"), "The iron door is locked.")
	expect(t, do(g, ann, "unlock door"), "You have nothing that fits the lock.")
	if door() != "closed" || lock() != "locked" {
		t.Fatalf("guards let a transition through: door %s, lock %s", door(), lock())
	}
	expect(t, do(g, ann, "north"), "The iron door is shut.")

	do(g, ann, "take key")
	expect(t, do(g, ann, "unlock door"), "The brass key turns, and the lock clanks open.")
	expect(t, do(g, ann, "unlock door"), "The iron door isn't locked.")
	expect(t, do(g, ann, "open door"), "You haul the iron door open.")
	if door() != "open" || lock() != "unlocked" {
		t.Fatalf("door %s, lock %s; want open, unlocked", door(), lock())
	}
	// Each machine's state carries a Description; the door reads both.
	expect(t, do(g, ann, "look door"), "The iron door stands open. Its lock hangs open.")
	expect(t, do(g, ann, "lock door"), "Shut the iron door first.")

	// The door swings shut by itself, five seconds after it opened.
	g.Advance(g.Now() + 4999)
	if door() != "open" {
		t.Fatal("the door swung shut early")
	}
	g.Advance(g.Now() + 1)
	expect(t, said(g, ann), "The iron door swings shut under its own weight.")
	if door() != "closed" {
		t.Fatalf("door %s after its swing; want closed", door())
	}

	// Shut by hand first, the old swing does nothing.
	do(g, ann, "open door")
	expect(t, do(g, ann, "close door"), "You push the iron door shut.")
	do(g, ann, "lock door")
	g.Advance(g.Now() + 10000)
	if got := said(g, ann); got != "" {
		t.Errorf("a stale swing said %q", got)
	}
	expect(t, do(g, ann, "look door"), "The iron door is shut. Its lock is turned.")
}

// A player in the vault when the door swings shut pushes it open from
// inside, and nobody can lock it while they are in there.
func TestStateMachineVaultFromInside(t *testing.T) {
	g, ann := vault(t)
	bo := g.Join("Bo")
	said(g, bo)
	do(g, ann, "take key")
	do(g, ann, "unlock door")
	do(g, ann, "open door")
	do(g, ann, "north")
	if g.Holder(ann) != "vault" {
		t.Fatalf("Ann is in %s, want the vault", g.Holder(ann))
	}
	g.Advance(g.Now() + 5000)
	expect(t, said(g, ann), "The iron door swings shut under its own weight.")

	g.Command(bo, "lock door")
	expect(t, said(g, bo), "You have nothing that fits the lock.")
	do(g, ann, "drop key")
	g.Command(ann, "south")
	expect(t, said(g, ann), "You haul the iron door open.")
	do(g, ann, "south")
	if g.Holder(ann) != "hall" {
		t.Fatalf("Ann is in %s, want the hall", g.Holder(ann))
	}

	// With the key, Bo still can't lock Cy in.
	g2, ann2 := vault(t)
	do(g2, ann2, "take key")
	do(g2, ann2, "unlock door")
	do(g2, ann2, "open door")
	cy := g2.Join("Cy")
	if err := g2.move(cy, "vault", "", nil); err != nil {
		t.Fatal(err)
	}
	g2.drain()
	do(g2, ann2, "close door")
	expect(t, do(g2, ann2, "lock door"), "Someone is still in the vault.")
}

// A path reads an entity's first component of a type.
func TestPathReadsTheFirstCopy(t *testing.T) {
	g, _ := vault(t)
	if got := g.Path("iron-door", "$self.state_machine.current"); got != "closed" {
		t.Errorf("$self.state_machine.current = %v, want closed", got)
	}
}

// stateWorld is a one-room world with a lamp whose StateMachine a probe
// script drives, for the rules a script can break.
func stateWorld(lamp, script string) fstest.MapFS {
	return fstest.MapFS{
		"world.textproto": {Data: []byte(`# proto-message: bellweather.core.v1.World
entity {
  id: "world"
  component { [std.names.Names] { name: "Lamp" } }
  component { [std.world.World] { entry: "hall" max_players: 4 } }
}
entity {
  id: "hall"
  component { [std.names.Names] { name: "the hall" } }
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.room.Room] {} }
}
entity {
  id: "lamp"
  component { [std.names.Names] { name: "the lamp" aliases: ["lamp"] } }
  component { [std.placed.Placed] { in: "hall" } }
  component { [probe.Probe] {} }
` + lamp + `
}
`)},
		"components/probe/schema.proto": {Data: []byte(`syntax = "proto3";
package probe;
import "bellweather/core/v1/options.proto";
message Probe { option (bellweather.core.v1.component) = {}; }
message Poke { option (bellweather.core.v1.signal) = {}; }
`)},
		"components/probe/systems.textproto": {Data: []byte(`verbs { verb: "poke" signal: "poke" }`)},
		"components/probe/systems.ts": {Data: []byte(`import { raise, system, tell } from "bellweather"
import { Poke, Probe, StateChanged, StateMachine, Timer, Transition } from "bellweather/components"
` + script)},
	}
}

const lampMachine = `
  component {
    [std.state.StateMachine] {
      states { name: "off" }
      states { name: "on" }
      transitions { trigger: "switch" to: "on" from: ["off"] }
      transitions { trigger: "switch" to: "off" from: ["on"] }
    }
  }`

func stateGame(t *testing.T, lamp, script string) (*Game, *logs, Entity) {
	t.Helper()
	w, _, err := Compile(os.DirFS(std), stateWorld(lamp, script))
	if err != nil {
		t.Fatal(err)
	}
	l := &logs{}
	g, err := w.New(l.logger())
	if err != nil {
		t.Fatal(err)
	}
	ann := g.Join("Ann")
	if err := g.move(ann, "hall", "", nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
	said(g, ann)
	return g, l, ann
}

// An empty current is the first state; a trigger with transitions from
// both states flips it; StateChanged carries the machine, both states,
// the trigger and who caused it.
func TestStateMachineTransitions(t *testing.T) {
	g, _, ann := stateGame(t, lampMachine, `
system("poke", { on: Poke, at: Probe }, self => raise(Transition, self, { trigger: "switch" }))
system("say", { on: StateChanged, at: StateMachine }, (_self, e) =>
  tell(e.by, "[" + e.machine + "] " + e.was + " -> " + e.to + " by " + e.trigger))
`)
	expect(t, do(g, ann, "poke lamp"), "[] off -> on by switch")
	expect(t, do(g, ann, "poke lamp"), "[] on -> off by switch")
}

// Only std/state sets current: a raw set from another package fails, and
// so does a trigger the machine doesn't have.
func TestStateMachineOneWritePath(t *testing.T) {
	g, l, ann := stateGame(t, lampMachine, `
system("poke", { on: Poke, at: Probe }, self => {
  tell(self, "never")
  self.stateMachine!.current = "on"
})
system("bad trigger", { on: Poke, at: Probe }, self => raise(Transition, self, { trigger: "explode" }))
`)
	do(g, ann, "poke lamp")
	if got := g.Get("lamp", "StateMachine", "current"); got != "" {
		t.Errorf("current = %v after a raw set, want it unchanged", got)
	}
	for _, want := range []string{
		"StateMachine.current belongs to the state package's systems",
		"has no transition with that trigger",
	} {
		if !strings.Contains(l.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, l.String())
		}
	}
}

// A refused transition: one with no way from the current state changes
// nothing and raises nothing.
func TestStateMachineNoWayFromHere(t *testing.T) {
	g, l, ann := stateGame(t, `
  component {
    [std.state.StateMachine] {
      current: "on"
      states { name: "off" }
      states { name: "on" }
      transitions { trigger: "light" from: ["off"] to: "on" }
    }
  }`, `
system("poke", { on: Poke, at: Probe }, self => raise(Transition, self, { trigger: "light" }))
system("say", { on: StateChanged, at: StateMachine }, (_self, e) => tell(e.by, "changed"))
`)
	if got := do(g, ann, "poke lamp"); got != "" {
		t.Errorf("got %q, want nothing", got)
	}
	if strings.Contains(l.String(), "level=ERROR") {
		t.Errorf("logged an error:\n%s", l.String())
	}
}

// A world doesn't load with a state or transition that isn't among its
// machine's states, in a component of its own or one held as data, or
// with two of a component the kernel reads one of.
func TestStateMachineLoadErrors(t *testing.T) {
	for _, c := range []struct{ lamp, want string }{
		{`component { [std.state.StateMachine] { current: "ajar" states { name: "off" } } }`,
			`StateMachine.current is "ajar", which isn't one of states.name (off)`},
		{`component { [std.state.StateMachine] { states { name: "off" } transitions { trigger: "x" to: "gone" } } }`,
			`Transition.to is "gone"`},
		{`component { [std.state.StateMachine] {} } component { [std.state.StateMachine] { name: "b" current: "ajar" states { name: "off" } } }`,
			`StateMachine.current is "ajar"`},
		{`component { [std.names.Names] { name: "x" } }`,
			"it has two Names components, and Names isn't marked many"},
		{`component { [std.state.StateMachine] { states { name: "off" data { [std.state.Transition] {} } } } }`,
			"std.state.Transition isn't a component"},
		{`component { [std.state.StateMachine] { states { name: "off" data { [std.state.StateMachine] { current: "missing" states { name: "x" } } } } } }`,
			`StateMachine.current is "missing", which isn't one of states.name (x)`},
	} {
		_, _, err := Compile(os.DirFS(std), stateWorld(c.lamp, ""))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.lamp, err, c.want)
		}
	}
}

// Any component can repeat, not just StateMachine: two Timers tick on
// their own, and detaching one leaves the other.
func TestTwoTimers(t *testing.T) {
	g, _, ann := stateGame(t, `
  component { [std.timer.Timer] { every_ms: 1000 signal: "poke" } }
  component { [std.timer.Timer] { every_ms: 3000 signal: "poke" } }`, `
import { entity } from "bellweather"
system("poke", { on: Poke, at: Probe }, () => {})
system("count", { on: Poke, at: Timer }, self => tell(entity("player-1"), "tick " + self.getComponents(Timer).length))
`)
	g.Advance(3000)
	if got := strings.Count(said(g, ann), "Tick 2"); got != 4 {
		t.Errorf("%d ticks in 3 s, want 4 (3 fast, 1 slow)", got)
	}
	g.begin()
	if err := g.detachOne("lamp", g.comps["lamp"]["Timer"][1], nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
	g.Advance(6000)
	if got := said(g, ann); strings.Count(got, "Tick 1") != 3 {
		t.Errorf("after detaching the slow one: %q, want 3 ticks from the fast timer alone", got)
	}
}

// The script API: self.x reads the only copy and throws with several;
// getComponent, getComponents, add (only for a type marked many) and
// detach of one copy; and a rollback puts the copies back,
// the same objects, so a script's reference still works.
func TestSeveralComponentsInScripts(t *testing.T) {
	g, l, ann := stateGame(t, lampMachine, `
import { entity } from "bellweather"
system("poke", { on: Poke, at: Probe }, self => {
  const spare = self.add(StateMachine)
  spare.name = "spare"
  tell(entity("player-1"), self.getComponents(StateMachine).map(m => m.name || "first").join("|"))
  self.detach(spare)
  tell(entity("player-1"), "left " + self.getComponents(StateMachine).length + " " + self.stateMachine!.states.length)
  tell(entity("player-1"), "one " + self.getComponent(StateMachine)!.states.length)
  try { self.add(Probe) } catch (err) { tell(entity("player-1"), "no: " + err) }
  self.add(StateMachine)
  self.getComponent(StateMachine)
})
`)
	got := do(g, ann, "poke lamp")
	for _, want := range []string{"First|spare", "Left 1 2", "One 2", "isn't marked many"} {
		expect(t, got, want)
	}
	if !strings.Contains(l.String(), "lamp has 2 StateMachine components: use getComponents(StateMachine)") {
		t.Errorf("reading self.stateMachine with two didn't throw:\n%s", l.String())
	}

	first := g.comps["lamp"]["StateMachine"][0]
	g.Begin()
	g.begin()
	if err := g.setIn("lamp", first, "name", "renamed", nil); err != nil {
		t.Fatal(err)
	}
	if err := g.detach("lamp", "StateMachine", nil); err != nil {
		t.Fatal(err)
	}
	g.Rollback()
	l2 := g.comps["lamp"]["StateMachine"]
	if len(l2) != 2 || l2[0] != first || g.rawMsg(first, "name") != "" || !g.Has("lamp", "StateMachine") {
		t.Errorf("rollback left lamp with %d machines, first kept %v, name %v", len(l2), l2[0] == first, g.rawMsg(first, "name"))
	}
}
