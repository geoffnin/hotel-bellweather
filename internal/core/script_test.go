package core

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// probeWorld is a one-room world with a "probe" package whose systems.ts
// is script: a Probe on a table that answers poke, spin and roll.
func probeWorld(script string) fstest.MapFS {
	return fstest.MapFS{
		"world.textproto": {Data: []byte(`# proto-message: bellweather.core.v1.World
entity {
  id: "world"
  component { [std.names.Names] { name: "Probe" } }
  component { [std.world.World] { entry: "hall" max_players: 4 } }
}
entity {
  id: "hall"
  component { [std.names.Names] { name: "the hall" } }
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.room.Room] {} }
}
entity {
  id: "probe"
  component { [std.names.Names] { name: "the probe" aliases: ["probe"] } }
  component { [probe.Probe] { note: "humming" gain: 0.5 levels { key: "bass" value: 0.25 } reading { counts { key: "a" value: 3 } samples: [1.5] } } }
  component { [std.placed.Placed] { in: "hall" } }
}
`)},
		"components/probe/schema.proto": {Data: []byte(`syntax = "proto3";
package probe;
import "bellweather/core/v1/options.proto";
message Probe {
  option (bellweather.core.v1.component) = {};
  int32 count = 1;
  string note = 2;
  string last_poker = 3 [(bellweather.core.v1.entity) = {}];
  repeated string tags = 4;
  double gain = 5;
  map<string, double> levels = 6;
  Reading reading = 7;
}
message Reading {
  map<string, int32> counts = 1;
  repeated double samples = 2;
  Reading previous = 3;
}
message Poke { option (bellweather.core.v1.signal) = {}; }
message Spin { option (bellweather.core.v1.signal) = {}; }
message Echoed {
  option (bellweather.core.v1.signal) = {};
  string word = 1;
  string who = 2 [(bellweather.core.v1.entity) = {}];
}
`)},
		"components/probe/systems.textproto": {Data: []byte(`
verbs { verb: "poke" signal: "poke" }
verbs { verb: "spin" signal: "spin" }
`)},
		"components/probe/systems.ts": {Data: []byte(script)},
	}
}

// logs collects a game's log lines.
type logs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logs) logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.buf.Write(p)
	}), nil))
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func probeGame(t *testing.T, script string) (*Game, *logs) {
	t.Helper()
	w, _, err := Compile(os.DirFS(std), probeWorld(script))
	if err != nil {
		t.Fatal(err)
	}
	l := &logs{}
	g, err := w.New(l.logger())
	if err != nil {
		t.Fatal(err)
	}
	return g, l
}

const header = `import { query, raise, stop, system, tell } from "bellweather"
import { Echoed, Names, Poke, Probe, Spin } from "bellweather/components"
`

func TestScriptReadsAndWritesComponents(t *testing.T) {
	g, l := probeGame(t, header+`
system("poke", { on: Poke, at: Probe }, (self, { by }) => {
  self.probe.count += 2
  self.probe.lastPoker = by
  self.probe.tags = [...self.probe.tags, "poked"]
  tell(by, `+"`you poke ${self} (${self.probe.note}), count ${self.probe.count}, by ${self.probe.lastPoker}`"+`)
  raise(Echoed, self, { word: "boing", who: by })
})
system("echo", { on: Echoed, at: Probe }, (self, { word, who }) => {
  tell.here(self, `+"`${word} says the probe to ${who}`"+`)
})
`)
	ann := g.Join("Ann")
	said(g, ann)
	got := do(g, ann, "poke probe")
	expect(t, got, "You poke the probe (humming), count 2, by Ann")
	expect(t, got, "Boing says the probe to Ann")
	if n := g.Get("probe", "Probe", "count"); n != int64(2) {
		t.Errorf("count = %v", n)
	}
	if p := g.Get("probe", "Probe", "last_poker"); p != ann {
		t.Errorf("last_poker = %v", p)
	}
	if tags := g.Get("probe", "Probe", "tags"); len(strs(tags)) != 1 {
		t.Errorf("tags = %v", tags)
	}
	if s := l.String(); s != "" {
		t.Errorf("logged: %s", s)
	}
}

func TestScriptStopAndWhere(t *testing.T) {
	g, _ := probeGame(t, header+`
system("first", { on: Poke, at: Probe, where: self => self.probe.count == 0 }, (self, { by }) => {
  self.probe.count = 1
  tell(by, "first")
  return stop
})
system("second", { on: Poke, at: Probe }, (self, { by }) => { tell(by, "second") })
system("count", { on: Spin, for: Names }, (self, { by }) => {
  const named = [...query(Names).filter(e => e.name.startsWith("the"))].map(e => e.name)
  if (self.id == "world") tell(by, named.join(", "))
})
`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "First" {
		t.Errorf("first poke: %q", got)
	}
	if got := do(g, ann, "poke probe"); got != "Second" {
		t.Errorf("second poke: %q", got)
	}
	expect(t, do(g, ann, "spin probe"), "The hall, the probe")
}

// A script's error is logged with its place in the .ts file, and the run
// ends there.
func TestScriptErrorsNameTheLine(t *testing.T) {
	g, l := probeGame(t, header+`
system("poke", { on: Poke, at: Probe }, (self, { by }) => {
  tell(by, "before")
  const nothing: any = undefined
  tell(by, nothing.field)
  tell(by, "after")
})
`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "Before" {
		t.Errorf("got %q", got)
	}
	expect(t, l.String(), "components/probe/systems.ts:7:")
	expect(t, l.String(), "Cannot read property 'field' of undefined")
}

func TestScriptWritesAreChecked(t *testing.T) {
	g, l := probeGame(t, header+`
system("poke", { on: Poke, at: Probe }, (self, { by }) => {
  self.probe.count = 1.5
})
system("spin", { on: Spin, at: Probe }, (self, { by }) => {
  self.moveTo(self)
})
system("too-big", { on: Poke, at: Probe }, self => {
  self.probe.count = 1e20
})
`)
	ann := g.Join("Ann")
	do(g, ann, "poke probe")
	expect(t, l.String(), "Probe.count takes whole numbers, not 1.5")
	expect(t, l.String(), "Probe.count takes whole numbers, not 1e+20")
	do(g, ann, "spin probe")
	expect(t, l.String(), "move probe to probe: it has no Location or Inventory")
}

func TestScriptsCantHangOrRoll(t *testing.T) {
	g, l := probeGame(t, header+`
system("poke", { on: Poke, at: Probe }, () => { for (;;) {} })
system("spin", { on: Spin, at: Probe }, (self, { by }) => { tell(by, String(Math.random())) })
`)
	ann := g.Join("Ann")
	do(g, ann, "poke probe")
	expect(t, l.String(), "took longer than")
	do(g, ann, "spin probe")
	expect(t, l.String(), "no Math.random")
}

func TestScriptLoadErrors(t *testing.T) {
	cases := map[string]struct{ script, want string }{
		"syntax error":         {header + "system(\"x\", {", "components/probe/systems.ts:3:"},
		"no signal":            {header + `system("x", { at: Probe }, () => {})`, "say which signal"},
		"neither at nor for":   {header + `system("x", { on: Poke }, () => {})`, "give at"},
		"unknown module":       {`import { x } from "fs"; x()`, "no module \"fs\""},
		"world read at load":   {header + `query(Probe)`, "only inside a system"},
		"two with one name":    {header + `system("x", { on: Poke, at: Probe }, () => {}); system("x", { on: Poke, at: Probe }, () => {})`, "are called \"x\""},
		"after as a string":    {header + `system("x", { on: Poke, at: Probe, after: "arrive" as any }, () => {})`, "after: give a list"},
		"after a missing name": {header + `system("x", { on: Poke, at: Probe, after: ["nope"] }, () => {})`, "no system \"nope\""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := Compile(os.DirFS(std), probeWorld(c.script))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// A script that waits no time over and over can't hold up the game: one
// Advance handles so many timers and leaves the rest for the next.
func TestScriptsCantSpinOnWaits(t *testing.T) {
	g, l := probeGame(t, `import { system, wait } from "bellweather"
import { Poke, Probe } from "bellweather/components"
system("poke", { on: Poke, at: Probe }, async (self) => {
  for (;;) {
    self.probe.count++
    await wait(0)
  }
})
`)
	ann := g.Join("Ann")
	do(g, ann, "poke probe")
	g.Advance(10)
	expect(t, l.String(), "too many timers fell due at once")
	if n := g.Get("probe", "Probe", "count"); n != int64(maxTimers+1) {
		t.Fatalf("count = %v", n)
	}
	if g.Now() != 0 {
		t.Fatalf("the clock moved on to %d past the timers left waiting", g.Now())
	}
	g.Advance(10)
	if n := g.Get("probe", "Probe", "count"); n != int64(2*maxTimers+1) {
		t.Fatalf("count = %v after the second Advance", n)
	}
}

// An async system waits on the game's clock, and the command that
// started it finishes meanwhile.
func TestScriptsWait(t *testing.T) {
	g, l := probeGame(t, `import { system, tell, wait } from "bellweather"
import { Poke, Probe, Spin } from "bellweather/components"
system("poke", { on: Poke, at: Probe }, async (self, { by }) => {
  tell(by, "Tick.")
  self.probe.count++
  await wait(1000)
  tell(by, "Tock.")
  self.probe.count++
  await wait(500)
  throw new Error("late failure")
})
`)
	ann := g.Join("Ann")
	g.Out()
	expect(t, do(g, ann, "poke probe"), "Tick.")
	if n := g.Get("probe", "Probe", "count"); n != int64(1) {
		t.Fatalf("count = %v before the wait", n)
	}
	g.Advance(999)
	if s := said(g, ann); s != "" {
		t.Fatalf("told %q before the wait was up", s)
	}
	g.Advance(1000)
	expect(t, said(g, ann), "Tock.")
	if n := g.Get("probe", "Probe", "count"); n != int64(2) {
		t.Fatalf("count = %v after the wait", n)
	}
	g.Advance(1500)
	expect(t, l.String(), "late failure")
	expect(t, l.String(), "systems.ts:10")

	// A wait from a rolled-back command never resumes.
	g.Begin()
	do(g, ann, "poke probe")
	g.Rollback()
	g.Advance(5000)
	if n := g.Get("probe", "Probe", "count"); n != int64(2) || said(g, ann) != "" {
		t.Fatalf("the rolled-back wait resumed: count %v", n)
	}

	// Nor does one whose entity lost the system's component.
	do(g, ann, "poke probe")
	if err := g.detach("probe", "Probe", nil); err != nil {
		t.Fatal(err)
	}
	g.Advance(7000)
	if s := said(g, ann); strings.Contains(s, "Tock.") {
		t.Fatalf("resumed without its Probe: %q", s)
	}
}

// TestScriptsTypeCheck runs tsc over every world's scripts, with the
// declarations generated for that world. It needs tsc (TypeScript 7) on
// the PATH, as the dev container has; without it, it is skipped.
func TestScriptsTypeCheck(t *testing.T) {
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		t.Skip("no tsc on the PATH")
	}
	worlds, _ := filepath.Glob("../../worlds/*")
	tests, _ := filepath.Glob("../../tests/worlds/*")
	games, _ := filepath.Glob("../game/testdata/*")
	worlds = append(append(worlds, tests...), games...)
	for _, dir := range append(worlds, "testdata/lift", "testdata/weather") {
		if !IsWorld(dir) {
			continue
		}
		t.Run(filepath.Base(dir), func(t *testing.T) {
			out, err := CheckScripts(context.Background(), tsc, os.DirFS(std), dir)
			if err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
	t.Run("a type error", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.CopyFS(dir, probeWorld(header+`
system("poke", { on: Poke, at: Probe }, (self, { by }) => {
  self.probe.count = "many"
  tell(by, self.probe.nope)
})
`)); err != nil {
			t.Fatal(err)
		}
		out, err := CheckScripts(context.Background(), tsc, os.DirFS(std), dir)
		if err == nil {
			t.Fatal("tsc found nothing wrong")
		}
		expect(t, out, "components/probe/systems.ts(5,3)")
		expect(t, out, "Type 'string' is not assignable to type 'number'")
		expect(t, out, "Property 'nope' does not exist")
	})
}

// Each systems.ts has its own top-level scope.
func TestScriptsHaveTheirOwnScope(t *testing.T) {
	world := probeWorld(header + `
const word = "first"
system("poke", { on: Poke, at: Probe }, (self, { by }) => { tell(by, word) })
`)
	world["components/other/schema.proto"] = &fstest.MapFile{Data: []byte(`syntax = "proto3";
package other;
import "bellweather/core/v1/options.proto";
message Other { option (bellweather.core.v1.component) = {}; }
`)}
	world["components/other/systems.ts"] = &fstest.MapFile{Data: []byte(header + `
const word = "second"
system("poke-too", { on: Poke, at: Probe }, (self, { by }) => { tell(by, word) })
`)}
	w, _, err := Compile(os.DirFS(std), world)
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "Second\nFirst" {
		t.Errorf("got %q", got)
	}
}

// A component key can't clash with an entity member, since every world
// has scripts: the standard packages have some.
func TestComponentKeysCantClash(t *testing.T) {
	world := probeWorld("")
	delete(world, "components/probe/systems.ts")
	world["components/other/schema.proto"] = &fstest.MapFile{Data: []byte(`syntax = "proto3";
package other;
import "bellweather/core/v1/options.proto";
message Here { option (bellweather.core.v1.component) = {}; }
`)}
	if _, _, err := Compile(os.DirFS(std), world); err == nil || !strings.Contains(err.Error(), "scripts call it here") {
		t.Errorf("got %v", err)
	}
}

// Floats, maps and message fields read as plain values, an unset message
// (here one that holds its own type) reads as null, and floats can be set.
func TestScriptReadsFloatsAndMaps(t *testing.T) {
	g, l := probeGame(t, header+`
system("poke", { on: Poke, at: Probe }, (self, { by }) => {
  const r = self.probe.reading as any
  tell(by, `+"`${self.probe.gain} ${(self.probe.levels as any).bass} ${r.counts.a} ${r.samples[0]} ${r.previous}`"+`)
  self.probe.gain = 0.75
})
`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "0.5 0.25 3 1.5 null" {
		t.Errorf("got %q", got)
	}
	if v := g.Get("probe", "Probe", "gain"); v != 0.75 {
		t.Errorf("gain = %v", v)
	}
	if s := l.String(); s != "" {
		t.Errorf("logged: %s", s)
	}
}

// adjacentTo is there for scripts too: the probe's hall has no exits.
func TestScriptAdjacentTo(t *testing.T) {
	g, _ := probeGame(t, `import { adjacentTo, system, tell } from "bellweather"
import { Poke, Probe } from "bellweather/components"
system("poke", { on: Poke, at: Probe }, (self, { by }) => {
  tell(by, "rooms next door to " + self.here!.id + ": " + adjacentTo(self.here!).length)
})
`)
	ann := g.Join("Ann")
	said(g, ann)
	expect(t, do(g, ann, "poke probe"), "Rooms next door to hall: 0")
}
