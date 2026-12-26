package core

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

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
	door := func() string { return text(g.Get("iron-door", "StateMachine", "current")) }
	lock := func() string { return text(g.Get("iron-door", "StateMachine:lock", "current")) }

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

// The world's path syntax and the script API reach a named component.
func TestNamedComponentPaths(t *testing.T) {
	g, _ := vault(t)
	if got := g.Path("iron-door", "$self.state_machine:lock.current"); got != "locked" {
		t.Errorf("$self.state_machine:lock.current = %v, want locked", got)
	}
	if got := g.Path("iron-door", "$self.state_machine.current"); got != "closed" {
		t.Errorf("$self.state_machine.current = %v, want closed", got)
	}
	if err := g.reg.checkPath("$self.state_machine:lock.current", map[string]bool{"self": true}); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"$self.state_machine:bad-name.current", "$self.location:extra.accepts"} {
		if err := g.reg.checkPath(bad, map[string]bool{"self": true}); err == nil {
			t.Errorf("%s passed the path check", bad)
		}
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
// machine's states, two unnamed components of a type, a named component
// of a type the kernel reads one of, or a name that isn't a word.
func TestStateMachineLoadErrors(t *testing.T) {
	for _, c := range []struct{ lamp, want string }{
		{`component { [std.state.StateMachine] { current: "ajar" states { name: "off" } } }`,
			`StateMachine.current is "ajar", which isn't one of states.name (off)`},
		{`component { [std.state.StateMachine] { states { name: "off" } transitions { trigger: "x" to: "gone" } } }`,
			`Transition.to is "gone"`},
		{`named { name: "lock" component { [std.state.StateMachine] { current: "ajar" states { name: "off" } } } }`,
			`lamp: StateMachine:lock: StateMachine.current is "ajar"`},
		{`component { [std.state.StateMachine] {} } component { [std.state.StateMachine] {} }`,
			"it has two StateMachine components: give the second a name, in named"},
		{`named { name: "a" component { [std.state.StateMachine] {} } } named { name: "a" component { [std.state.StateMachine] {} } }`,
			`it has two StateMachine components named "a"`},
		{`named { name: "also" component { [std.names.Names] { name: "x" } } }`,
			"Names is one per entity: it can't be named"},
		{`named { name: "Big Lock" component { [std.state.StateMachine] {} } }`,
			`"Big Lock" isn't a component name`},
		{`component { [std.state.StateMachine] { states { name: "off" data { [std.state.Transition] {} } } } }`,
			"[std.state.Transition]: not found"},
		{`named { name: "lock" component { [std.state.StateMachine] {} } }`,
			`it has a StateMachine named "lock" but none without a name`},
		{`component { [std.state.StateMachine] { states { name: "off" data { [std.state.StateMachine] { current: "missing" states { name: "x" } } } } } }`,
			`StateMachine.current is "missing", which isn't one of states.name (x)`},
	} {
		_, _, err := Compile(os.DirFS(std), stateWorld(c.lamp, ""))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.lamp, err, c.want)
		}
	}
}

// Any component can be named, not just StateMachine: two Timers tick on
// their own, and detaching one leaves the other.
func TestNamedTimers(t *testing.T) {
	g, _, ann := stateGame(t, `
  component { [std.timer.Timer] { every_ms: 1000 signal: "poke" } }
  named { name: "slow" component { [std.timer.Timer] { every_ms: 3000 signal: "poke" } } }`, `
system("poke", { on: Poke, at: Probe }, () => {})
system("count", { on: Poke, at: Timer }, self => {
  tell(entity("player-1"), "tick " + self.namesOf(Timer).join(","))
})
import { entity } from "bellweather"
`)
	g.Advance(3000)
	if got := strings.Count(said(g, ann), "Tick"); got != 4 {
		t.Errorf("%d ticks in 3 s, want 4 (3 fast, 1 slow)", got)
	}
	g.begin()
	if err := g.detach("lamp", "Timer:slow", nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
	g.Advance(6000)
	if got := said(g, ann); strings.Count(got, "Tick") != 3 || strings.Contains(got, "slow") {
		t.Errorf("after detaching slow: %q, want 3 ticks from the fast timer alone", got)
	}
}

// The script API: get, has and namesOf by name, attach and detach a named
// component, with its name on the signals; and a rollback puts it back.
func TestNamedComponentScripts(t *testing.T) {
	g, _, ann := stateGame(t, lampMachine, `
import { Attached, Changed, Detached } from "bellweather/components"
system("poke", { on: Poke, at: Probe }, self => {
  self.attach(StateMachine, "spare")
  tell(entity("player-1"), [self.namesOf(StateMachine).join("|"), self.has(StateMachine, "spare"),
    self.has(StateMachine, "other"), self.get(StateMachine, "spare") != undefined,
    self.get(StateMachine, "other") === undefined, self.stateMachine!.states.length].join(" "))
  self.detach(StateMachine, "spare")
})
system("attached", { on: Attached, at: Probe }, (_s, e) => tell(entity("player-1"), "attached " + e.component + ":" + e.name))
system("detached", { on: Detached, at: Probe }, (_s, e) => tell(entity("player-1"), "detached " + e.component + ":" + e.name))
import { entity } from "bellweather"
`)
	got := do(g, ann, "poke lamp")
	for _, want := range []string{"|spare true false true true 2", "Attached StateMachine:spare", "Detached StateMachine:spare"} {
		expect(t, got, want)
	}

	// The first of a type has no name: a named one needs it, and it stays
	// while named ones remain, so self.stateMachine is there for any
	// system at StateMachine.
	g.begin()
	if err := g.attach("lamp", "Probe:extra", nil); err != nil {
		t.Errorf("attach a second Probe: %v", err)
	}
	if err := g.attach("hall", "StateMachine:x", nil); err == nil || !strings.Contains(err.Error(), "no StateMachine without a name") {
		t.Errorf("attach named without unnamed: %v", err)
	}

	g.Begin()
	if err := g.attach("lamp", "StateMachine:spare", nil); err != nil {
		t.Fatal(err)
	}
	if err := g.detach("lamp", "StateMachine", nil); err == nil || !strings.Contains(err.Error(), "detach its named ones first") {
		t.Errorf("detached the unnamed one under a named one: %v", err)
	}
	g.Rollback()
	if !g.hasSlot("lamp", "StateMachine") || g.hasSlot("lamp", "StateMachine:spare") || !g.Has("lamp", "StateMachine") {
		t.Errorf("rollback left lamp with %v", g.slotsOf("lamp", "StateMachine"))
	}
	if n := g.byComp["StateMachine"]["lamp"]; n != 1 {
		t.Errorf("index counts %d StateMachines on lamp after rollback, want 1", n)
	}
}
