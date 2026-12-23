package core

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const std = "../../components/std"

func load(t *testing.T) *Game {
	t.Helper()
	g, warnings, err := Load(std, "testdata/lift", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warnings {
		t.Log("warning:", w)
	}
	return g
}

// do runs a command and returns what the player read.
func do(g *Game, p Entity, line string) string {
	g.Command(p, line)
	return said(g, p)
}

func said(g *Game, p Entity) string {
	var out []string
	for _, l := range g.Out() {
		if l.Player == p {
			out = append(out, l.Text)
		}
	}
	return strings.Join(out, "\n")
}

func expect(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
}

func TestJoinPlacesThePlayerAtTheEntry(t *testing.T) {
	g := load(t)
	maya := g.Join("Maya")
	if g.Holder(maya) != "lobby" {
		t.Fatalf("Maya is in %q, want lobby", g.Holder(maya))
	}
	h := said(g, maya)
	expect(t, h, "You arrive at the hotel.")
	// The lobby's Room has no entry lines, so joining shows its Description.
	expect(t, h, "A long lobby with a lift at one end.")
	if !slices.Contains(g.Contents("lobby"), maya) {
		t.Fatal("the lobby's contents don't list Maya")
	}
}

// Only an entity with a Room is a room: a Location that takes people is
// not one without it, and a Room needs a Location.
func TestRoomMakesARoom(t *testing.T) {
	g := load(t)
	if g.kind("lobby") != "ROOMS" || g.kind("chest") != "THINGS" || g.kind("ground") != "THINGS" {
		t.Fatalf("kinds: lobby %s, chest %s, ground %s", g.kind("lobby"), g.kind("chest"), g.kind("ground"))
	}
	if err := g.attach("coin", "Room", nil); err == nil || !strings.Contains(err.Error(), "needs a Location") {
		t.Fatalf("attach Room to the coin: %v", err)
	}
	if err := g.detach("lobby", "Location", nil); err == nil || !strings.Contains(err.Error(), "detach its Room first") {
		t.Fatalf("detach the lobby's Location: %v", err)
	}
	maya := g.Join("Maya")
	if err := g.detach("lobby", "Room", nil); err != nil {
		t.Fatal(err)
	}
	if g.RoomOf(maya) != "" {
		t.Fatalf("Maya is in room %q after the lobby stops being one", g.RoomOf(maya))
	}
}

// A Room's first_entry shows on a player's first visit, by their MapView;
// with no entry, later visits show the Description.
func TestFirstEntryThenDescription(t *testing.T) {
	g := load(t)
	if err := g.set("car", "Room", "first_entry", "The cage rocks as you step in.", nil); err != nil {
		t.Fatal(err)
	}
	maya := g.Join("Maya")
	g.Out()
	expect(t, do(g, maya, "go grille"), "The cage rocks as you step in.")
	do(g, maya, "out")
	h := do(g, maya, "go grille")
	expect(t, h, "A brass cage with two buttons.")
	if strings.Contains(h, "The cage rocks") {
		t.Errorf("second visit: %q", h)
	}
}

func TestTakeAndDropKeepBothSidesInStep(t *testing.T) {
	g := load(t)
	maya := g.Join("Maya")
	g.Out()
	expect(t, do(g, maya, "take coin"), "You take a brass coin.")
	if g.Holder("coin") != maya || slices.Contains(g.Contents("chest"), "coin") || !slices.Contains(g.Contents(maya), "coin") {
		t.Fatalf("coin in %q, chest %v, Maya %v", g.Holder("coin"), g.Contents("chest"), g.Contents(maya))
	}
	expect(t, do(g, maya, "take the coin"), "You already have a brass coin.")
	expect(t, do(g, maya, "i"), "You are carrying a brass coin.")
	if err := g.attach("coin", "Hidden", nil); err != nil {
		t.Fatal(err)
	}
	expect(t, do(g, maya, "i"), "You are carrying nothing.")
	expect(t, do(g, maya, "take chest"), "You take the chest.")
	expect(t, do(g, maya, "i"), "You are carrying the chest.")
	if err := g.detach("coin", "Hidden", nil); err != nil {
		t.Fatal(err)
	}
	expect(t, do(g, maya, "i"), "You are carrying a brass coin and the chest.")
	expect(t, do(g, maya, "drop coin"), "You drop a brass coin.")
	if g.Holder("coin") != "lobby" {
		t.Fatalf("coin dropped into %q", g.Holder("coin"))
	}
	expect(t, do(g, maya, "inventory"), "You are carrying the chest.")
}

func TestReachLimitsWhatCommandsName(t *testing.T) {
	g := load(t)
	maya := g.Join("Maya")
	g.Out()
	expect(t, do(g, maya, "take key"), "You don't see that here.")
	expect(t, do(g, maya, "take lobby"), "You can't take that.")
	expect(t, do(g, maya, "dance"), "You can't dance here.")
	expect(t, do(g, maya, "look"), "A long lobby")
}

func TestOthersSeeWhatYouDo(t *testing.T) {
	g := load(t)
	maya, bo := g.Join("Maya"), g.Join("Bo")
	g.Out()
	g.Command(maya, "take coin")
	want := []Line{
		{Player: maya, Stream: "command", Text: "You take a brass coin."},
		{Player: bo, Stream: "world", Text: "Maya takes a brass coin."},
	}
	if got := g.Out(); !slices.Equal(got, want) {
		t.Errorf("take told %+v, want %+v", got, want)
	}
	g.Command(maya, `say hello there`)
	out := g.Out()
	if len(out) != 2 || out[0].Text != `You say, "hello there"` || out[1].Text != `Maya says, "hello there"` {
		t.Errorf("say: %+v", out)
	}
}

func TestTheLift(t *testing.T) {
	g := load(t)
	maya, bo := g.Join("Maya"), g.Join("Bo")
	g.Out()

	expect(t, do(g, maya, "press button"), "Nothing happens.")
	// The grille's alias is a reference to the name of where it leads.
	expect(t, do(g, maya, "go lift car"), "A brass cage")
	if g.Holder(maya) != "car" {
		t.Fatalf("Maya is in %q, want car", g.Holder(maya))
	}
	g.Out()

	g.Command(maya, "press 1")
	if g.Holder("car") != "" {
		t.Fatalf("the car is in %q while moving, want offstage", g.Holder("car"))
	}
	if g.Holder("shaft-g") != "ground" || !g.Has("grille-g", "Locked") || g.Get("grille-g", "Exit", "to") != "shaft-g" {
		t.Fatal("the ground floor's shaft and grille weren't put back when the car left")
	}
	g.Out()
	expect(t, do(g, bo, "go grille"), "The grille is locked.")
	expect(t, do(g, bo, "go shaft"), "The grille is locked.")
	expect(t, do(g, maya, "press g"), "The car is already moving.")

	g.Advance(g.Now() + 3999)
	if g.Holder("car") != "" {
		t.Fatal("the car arrived early")
	}
	g.Advance(g.Now() + 1)
	if g.Holder("car") != "first" || g.Holder("shaft-1") != "" {
		t.Fatalf("car in %q, shaft-1 in %q", g.Holder("car"), g.Holder("shaft-1"))
	}
	if g.Has("grille-1", "Locked") || g.Get("grille-1", "Exit", "to") != "car" || g.Get("car-out", "Exit", "to") != "landing" {
		t.Fatal("the first floor's grille didn't open onto the car")
	}
	expect(t, said(g, maya), "A bell chimes")
	expect(t, do(g, maya, "go landing"), "A narrow landing.")
	expect(t, do(g, maya, "take key"), "You take a small key.")

	// Called back down from the lobby: two floors' worth is one here.
	g.Command(bo, "press button")
	g.Advance(g.Now() + 4000)
	if g.Holder("car") != "ground" || g.Has("grille-g", "Locked") || !g.Has("grille-1", "Locked") {
		t.Fatal("the car didn't come back down")
	}
}

func TestQueuedPressesRunInTurn(t *testing.T) {
	g := load(t)
	g.reg.systems["pressed"][0].GetOneAtATime().Busy = 1 // BUSY_QUEUE
	maya := g.Join("Maya")
	g.Command(maya, "go lift car")
	g.Command(maya, "press 1")
	g.Command(maya, "press g")
	g.Advance(g.Now() + 4000)
	if g.Holder("car") != "" {
		t.Fatalf("the queued press didn't start when the first ended: car in %q", g.Holder("car"))
	}
	g.Advance(g.Now() + 4000)
	if g.Holder("car") != "ground" {
		t.Fatalf("car in %q, want ground", g.Holder("car"))
	}
}

func TestTimerRepeatsUntilDetached(t *testing.T) {
	g := load(t)
	maya := g.Join("Maya")
	g.Out()
	g.Advance(60000)
	expect(t, said(g, maya), "The clock strikes 12.")
	g.Advance(120000)
	expect(t, said(g, maya), "The clock strikes 1.")
	if err := g.detach("clock", "Timer", nil); err != nil {
		t.Fatal(err)
	}
	g.Advance(600000)
	if s := said(g, maya); s != "" {
		t.Errorf("the clock struck after its Timer was detached: %q", s)
	}
}

func TestTimerStartsWhenItsIntervalIsSet(t *testing.T) {
	g := load(t)
	maya := g.Join("Maya")
	g.Out()
	for _, err := range []error{
		g.detach("clock", "Timer", nil),
		g.attach("clock", "Timer", nil),
		g.set("clock", "Timer", "signal", "struck", nil),
		g.set("clock", "Timer", "every_ms", "1000", nil),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	g.drain()
	g.Advance(1000)
	expect(t, said(g, maya), "The clock strikes 12.")
}

func TestSignalsFromOperations(t *testing.T) {
	g := load(t)
	var seen []string
	g.queue = nil
	if err := g.move("key", "lobby", "", nil); err != nil {
		t.Fatal(err)
	}
	for _, s := range g.queue {
		seen = append(seen, s.Name+"@"+s.From)
	}
	want := []string{"moved@key", "left@landing", "entered@lobby"}
	if !slices.Equal(seen, want) {
		t.Errorf("move raised %v, want %v", seen, want)
	}
	g.queue = nil
	if err := g.set("clock", "Clock", "hour", "11", nil); err != nil || len(g.queue) != 0 {
		t.Errorf("setting the same value raised %d signals (err %v)", len(g.queue), err)
	}
	if err := g.set("coin", "Names", "name", "", nil); err == nil {
		t.Error("set an empty name")
	}
	if err := g.set("clock", "Clock", "hour", "3", nil); err != nil || len(g.queue) != 1 || g.queue[0].Name != "changed" {
		t.Errorf("set raised %v (err %v)", g.queue, err)
	}
}

func maya(g *Game) Entity { return g.Join("Maya") }

func TestMoveRefusesWhatAHolderDoesntAccept(t *testing.T) {
	g := load(t)
	for _, c := range []struct{ e, to string }{
		{"lobby", "chest"},   // a room into a chest
		{"chest", "coin"},    // into something with no Location
		{"hotel", "lobby"},   // a room into a room that holds only people and things
		{"ground", "ground"}, // inside itself
		{"chest", "chest"},
	} {
		if err := g.move(c.e, c.to, "", nil); err == nil {
			t.Errorf("move %s to %s worked", c.e, c.to)
		}
	}
	if err := g.move("hotel", "ground", "", nil); err == nil {
		t.Error("a loop was allowed")
	}
	if err := g.attach(maya(g), "Location", nil); err == nil {
		t.Error("a player became both an Inventory and a Location")
	}
	if err := g.set("coin", "Placed", "in", "lobby", nil); err == nil {
		t.Error("set wrote Placed")
	}
}

func TestLoaderCatchesMistakes(t *testing.T) {
	cases := map[string]struct{ file, text, want string }{
		"unknown component in a path": {"components/clock/systems.textproto",
			`system { name: "x" on: "struck" for { from: true } do: [ { tell { to { one: "$self.clok.hour" } } } ] }`, `no component "clok"`},
		"unknown variable": {"components/clock/systems.textproto",
			`system { name: "x" on: "struck" for { from: true } do: [ { tell { to { one: "$who" } } } ] }`, "no variable $who"},
		"unknown signal": {"components/clock/systems.textproto",
			`system { name: "x" on: "rung" for { from: true } }`, `no signal "rung"`},
		"query with nothing to start from": {"components/clock/systems.textproto",
			`system { name: "x" on: "struck" }`, "needs `from: true`"},
		"path through a field that isn't an entity": {"components/clock/systems.textproto",
			`system { name: "x" on: "struck" for { from: true } do: [ { tell { text: "{self.clock.hour.names.name}" } } ] }`, "doesn't name an entity"},
		"entity field naming the wrong kind of entity": {"world.textproto",
			`entity { id: "b" component { [lift.elevator.Button] { car: "lobby" } } }`, "lobby needs Elevator"},
		"contents written by hand": {"world.textproto",
			`entity { id: "b" component { [std.location.Location] { contents: ["coin"] } } }`, "worked out from Placed"},
		"room without a location": {"world.textproto",
			`entity { id: "a" component { [std.room.Room] {} } }`, "a Room needs a Location"},
		"placed in a loop": {"world.textproto",
			`entity { id: "a" component { [std.location.Location] { accepts: [THINGS] } } component { [std.placed.Placed] { in: "b" } } }
			 entity { id: "b" component { [std.location.Location] { accepts: [THINGS] } } component { [std.placed.Placed] { in: "a" } } }
			 entity { id: "c" component { [std.location.Location] { accepts: [THINGS] } } component { [std.placed.Placed] { in: "a" } } }`, "inside itself"},
		"names without a name": {"world.textproto",
			`entity { id: "b" component { [std.names.Names] { aliases: ["thing"] } } }`, "Names needs a name"},
		"portable without names": {"world.textproto",
			`entity { id: "b" component { [std.portable.Portable] {} } }`, "Portable things need Names"},
		"two holders": {"world.textproto",
			`entity { id: "b" component { [std.location.Location] {} } component { [std.inventory.Inventory] {} } }`, "not both"},
		"two systems with one name": {"components/clock/systems.textproto",
			`system { name: "strike" on: "struck" for { from: true } }`, "are called \"strike\""},
		"reserved argument name": {"components/clock/systems.textproto",
			`system { name: "x" on: "struck" for { from: true } do: [ { raise { signal: "struck" at: "$self" args { name: "by" value: "x" } } } ] }`, "can't be called by"},
		"placed where it isn't accepted": {"world.textproto",
			`entity { id: "b" component { [std.placed.Placed] { in: "ground" } } }`, "doesn't accept THINGS"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS("testdata/lift")); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, c.file)
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(b, "\n"+c.text+"\n"...), 0o644); err != nil {
				t.Fatal(err)
			}
			_, _, err = Load(std, dir, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}
