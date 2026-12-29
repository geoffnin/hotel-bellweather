package core

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"hotel-bellweather/internal/protocol"
)

// shapes lists a cell's glyphs as "glyph<owner" for comparing.
func shapes(g *Game, player, room Entity) []string {
	var out []string
	for _, gl := range g.MapPane(player).Nodes[room].Glyphs {
		out = append(out, gl.Glyph+"<"+gl.Owner)
	}
	return out
}

// TestPlaygroundGlyphs follows the playground's looks as the world
// changes: the key shows where it lies until someone carries it, the
// corridor's mark follows its paint, and the door of Room 101 is barred
// while it is locked.
func TestPlaygroundGlyphs(t *testing.T) {
	g := playground(t)
	ann := g.Join("Ann")
	if !g.MapPane(ann).Glyphs {
		t.Fatal("the playground has a glyph library, but its map isn't drawn from it")
	}
	want := []string{"glyph-room<lobby", "glyph-fill<lobby", "glyph-bell<bell", "glyph-door-e<grille-g", "glyph-door-n<lobby-n", "glyph-door-w<lobby-w"}
	if got := shapes(g, ann, "lobby"); !slices.Equal(got, want) {
		t.Fatalf("lobby: got %v, want %v", got, want)
	}
	// A room you haven't been in shows its outline and the doorway you
	// know leads into it.
	if got := shapes(g, ann, "lost-property"); !slices.Equal(got, []string{"glyph-room<lost-property", "glyph-door-w<lobby-w"}) {
		t.Fatalf("lost property, unvisited: %v", got)
	}
	g.Command(ann, "west")
	if got := shapes(g, ann, "lost-property"); !slices.Contains(got, "glyph-key<key-101") {
		t.Fatalf("the key in the cabinet isn't drawn in its room: %v", got)
	}
	g.Command(ann, "take key")
	g.Command(ann, "east")
	g.Command(ann, "north")
	for _, r := range []Entity{"lost-property", "lobby", "corridor"} {
		if got := shapes(g, ann, r); slices.Contains(got, "glyph-key<key-101") {
			t.Fatalf("the key Ann carries is drawn in %s: %v", r, got)
		}
	}
	if got := shapes(g, ann, "corridor"); !slices.Contains(got, "glyph-wet<corridor") || !slices.Contains(got, "glyph-up-e<corridor-up") {
		t.Fatalf("corridor: %v", got)
	}
	if err := g.detach("corridor", "WetPaint", nil); err != nil {
		t.Fatal(err)
	}
	if got := shapes(g, ann, "corridor"); slices.Contains(got, "glyph-wet<corridor") {
		t.Fatalf("the paint is dry but the corridor is still marked: %v", got)
	}
	g.Command(ann, "up")
	g.Command(ann, "south")
	if got := shapes(g, ann, "landing"); !slices.Contains(got, "glyph-locked-w<landing-w") || !slices.Contains(got, "glyph-locked-e<grille-1") {
		t.Fatalf("landing, door locked: %v", got)
	}
	// Room 101 isn't visited, but the landing's locked door into it shows
	// on its facing side.
	if got := g.MapPane(ann).Nodes["room-101"].Glyphs; len(got) != 2 || got[1].Shape != "locked" || got[1].Side != "e" || got[1].Owner != "landing-w" {
		t.Fatalf("room 101, unvisited: %+v", got)
	}
	g.Command(ann, "unlock door")
	if got := shapes(g, ann, "landing"); !slices.Contains(got, "glyph-door-w<landing-w") {
		t.Fatalf("landing, door unlocked: %v", got)
	}
	// The secret stair is Hidden, so it isn't drawn until it's found.
	for _, gl := range g.Stack("library", true) {
		if gl.Owner == "library-down" {
			t.Fatalf("the hidden stair is drawn: %+v", gl)
		}
		if gl.Owner == "library-down-doorway" {
			t.Fatalf("the hidden stair's doorway is drawn: %+v", gl)
		}
	}
}

// TestSecretsOnTheMap: the secret stair's doorway is kept off the map
// until the candlestick is tilted. The stair then reveals the cellar on
// the finder's map, unvisited; another player gets it on theirs only
// when they next enter a room next to it.
func TestSecretsOnTheMap(t *testing.T) {
	g := playground(t)
	ann, bo := g.Join("Ann"), g.Join("Bo")
	g.Command(ann, "north")
	g.Command(ann, "north")
	drawn := func(owner Entity) bool {
		return slices.ContainsFunc(g.Stack("library", true), func(gl protocol.MapGlyph) bool { return gl.Owner == owner })
	}
	if g.RoomOf(ann) != "library" || drawn("library-down-doorway") || g.Revealed(ann, "cellar") {
		t.Fatalf("before: Ann in %s, doorway %v, cellar %v", g.RoomOf(ann), drawn("library-down-doorway"), g.Revealed(ann, "cellar"))
	}
	if got := g.AdjacentTo("cellar"); !slices.Equal(got, []Entity{"laundry"}) {
		t.Fatalf("adjacent to the cellar, the stair up still Hidden: %v", got)
	}
	g.Command(ann, "tilt candlestick")
	if got := g.AdjacentTo("cellar"); !slices.Contains(got, "library") {
		t.Fatalf("adjacent to the cellar, the stair found: %v", got)
	}
	if !drawn("library-down-doorway") {
		t.Fatalf("the doorway isn't drawn once found: %+v", g.Stack("library", true))
	}
	if !g.Revealed(ann, "cellar") || g.Visited(ann, "cellar") || g.Revealed(bo, "cellar") {
		t.Fatalf("after: cellar on Ann's map %v (visited %v), Bo's %v", g.Revealed(ann, "cellar"), g.Visited(ann, "cellar"), g.Revealed(bo, "cellar"))
	}
	g.Command(bo, "north")
	g.Command(bo, "north")
	if !g.Revealed(bo, "cellar") {
		t.Fatal("Bo entered the library and the cellar isn't on his map")
	}
}

// TestHiddenRoomsStayOffTheMap: a room whose Mappable isn't visible
// isn't revealed by the room next door, and once revealed it isn't drawn
// until it is made visible.
func TestHiddenRoomsStayOffTheMap(t *testing.T) {
	g := playground(t)
	set := func(e Entity, component, field string, v any) {
		t.Helper()
		if err := g.set(e, component, field, v, nil); err != nil {
			t.Fatal(err)
		}
	}
	set("lost-property", "Mappable", "visible", false)
	ann := g.Join("Ann")
	g.Command(ann, "north")
	g.Command(ann, "south")
	if g.Revealed(ann, "lost-property") {
		t.Fatal("entering the lobby revealed a room that isn't visible")
	}
	set(ann, "MapView", "revealed", append(g.Get(ann, "MapView", "revealed").([]any), "lost-property"))
	if _, ok := g.MapPane(ann).Nodes["lost-property"]; ok {
		t.Fatal("a revealed room that isn't visible is drawn")
	}
	set("lost-property", "Mappable", "visible", true)
	if n, ok := g.MapPane(ann).Nodes["lost-property"]; !ok || n.State != "remembered" {
		t.Fatalf("made visible: %+v", n)
	}
}

// TestLooksAreChecked: a look that names a missing component or glyph, a
// glyph that isn't one, or a position without both x and y stops the
// world loading.
func TestLooksAreChecked(t *testing.T) {
	for _, c := range []struct{ look, want, extra string }{
		{`looks { has: ["Lockd"] glyphs: ["g-box"] }`, `no component "Lockd"`, ""},
		{`looks { glyphs: ["g-nothing"] }`, `no entity "g-nothing"`, ""},
		{`looks { glyphs: ["hall"] }`, "hall needs Glyph", ""},
		{`looks { on: "$self.exit.nope" glyphs: ["g-box"] }`, `has no field "nope"`, ""},
		{`position { x: 2 }`, "Mappable.position needs y", ""},
		// A thing in a room is drawn in the room's cell, also in a room that
		// takes rooms.
		{`position { x: 0 y: 0 }`, "vase: Mappable.position: it is inside hall, which doesn't hold rooms", `entity { id: "vase" component { [std.placed.Placed] { in: "hall" } }
  component { [std.mappable.Mappable] { position { x: 3 y: 3 } } } }
`},
	} {
		world := `# proto-message: bellweather.core.v1.World
entity { id: "zone" component { [std.location.Location] { accepts: [ROOMS] } } }
entity { id: "g-box" component { [std.mappable.Glyph] { shape: BOX } } }
entity {
  id: "hall"
  component { [std.location.Location] { accepts: [PEOPLE, THINGS, ROOMS] } }
  component { [std.room.Room] {} }
  component { [std.placed.Placed] { in: "zone" } }
  component { [std.mappable.Mappable] { ` + c.look + ` } }
}
` + c.extra
		w, _, err := Compile(os.DirFS(std), fstest.MapFS{WorldFile: {Data: []byte(world)}})
		if err == nil {
			_, err = w.New((&logs{}).logger())
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("look %s: got %v, want %q", c.look, err, c.want)
		}
	}
}

// TestStackWalksContents: a room with no look is a plain box, things are
// found however deep they are packed, and a room inside a room, mapped or
// not, keeps its contents to itself.
func TestStackWalksContents(t *testing.T) {
	world := `# proto-message: bellweather.core.v1.World
entity { id: "zone" component { [std.location.Location] { accepts: [ROOMS] } } }
entity { id: "g-box" component { [std.mappable.Glyph] { shape: BOX } } }
entity { id: "g-gem" component { [std.mappable.Glyph] { shape: ICON symbol: "star" } } }
entity {
  id: "hall"
  component { [std.location.Location] { accepts: [PEOPLE, THINGS, ROOMS] } }
  component { [std.room.Room] {} }
  component { [std.placed.Placed] { in: "zone" } }
  component { [std.mappable.Mappable] { position { x: 0 y: 0 } } }
}
entity {
  id: "booth"
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.room.Room] {} }
  component { [std.placed.Placed] { in: "hall" } }
}
entity {
  id: "coin"
  component { [std.names.Names] { name: "a trinket" } } component { [std.portable.Portable] {} }
  component { [std.placed.Placed] { in: "booth" } }
  component { [std.mappable.Mappable] { looks { glyphs: ["g-gem"] } } }
}
`
	box := `entity { id: "box%d" component { [std.location.Location] { accepts: [THINGS] } } component { [std.placed.Placed] { in: "%s" } } }
`
	in := "hall"
	for i := range 12 {
		world += fmt.Sprintf(box, i, in)
		in = fmt.Sprintf("box%d", i)
	}
	world += `entity { id: "gem" component { [std.names.Names] { name: "a trinket" } } component { [std.portable.Portable] {} } component { [std.placed.Placed] { in: "` + in + `" } }
  component { [std.mappable.Mappable] { looks { glyphs: ["g-gem"] } } } }
`
	w, _, err := Compile(os.DirFS(std), fstest.MapFS{WorldFile: {Data: []byte(world)}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.New((&logs{}).logger())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, gl := range g.Stack("hall", true) {
		got = append(got, gl.Shape+"<"+gl.Owner)
	}
	if want := []string{"box<hall", "icon<gem"}; !slices.Equal(got, want) {
		t.Fatalf("hall: got %v, want %v", got, want)
	}
}

// TestMovedIntoARoomUsesItsCell: a positioned thing that a move puts in a
// room is drawn in the room's cell, with its own looks.
func TestMovedIntoARoomUsesItsCell(t *testing.T) {
	world := `# proto-message: bellweather.core.v1.World
entity { id: "zone" component { [std.location.Location] { accepts: [ROOMS] } } }
entity { id: "g-box" component { [std.mappable.Glyph] { shape: BOX } } }
entity { id: "g-crate" component { [std.mappable.Glyph] { shape: ICON symbol: "star" } } }
entity {
  id: "hall"
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.room.Room] {} }
  component { [std.placed.Placed] { in: "zone" } }
  component { [std.mappable.Mappable] { position { x: 0 y: 0 } } }
}
entity {
  id: "crate"
  component { [std.names.Names] { name: "a crate" } }
  component { [std.portable.Portable] {} }
  component { [std.mappable.Mappable] { position { x: 5 y: 5 } looks { glyphs: ["g-crate"] } } }
}
`
	w, _, err := Compile(os.DirFS(std), fstest.MapFS{WorldFile: {Data: []byte(world)}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.New((&logs{}).logger())
	if err != nil {
		t.Fatal(err)
	}
	if err := g.move("crate", "hall", "", nil); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, gl := range g.Stack("hall", true) {
		got = append(got, gl.Shape+"<"+gl.Owner)
	}
	if want := []string{"box<hall", "icon<crate"}; !slices.Equal(got, want) {
		t.Fatalf("hall: got %v, want %v", got, want)
	}
}

// TestDoorwayTakesItsSideFromTheName: a doorway glyph with no side goes on
// the side its exit is named for, follows a rename, and isn't drawn for an
// exit with no compass name.
func TestDoorwayTakesItsSideFromTheName(t *testing.T) {
	world := `# proto-message: bellweather.core.v1.World
entity { id: "zone" component { [std.location.Location] { accepts: [ROOMS] } } }
entity { id: "g-door" component { [std.mappable.Glyph] { shape: DOORWAY } } }
entity {
  id: "hall"
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.room.Room] {} }
  component { [std.placed.Placed] { in: "zone" } }
  component { [std.mappable.Mappable] { position { x: 0 y: 0 } } }
}
entity {
  id: "yard"
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.room.Room] {} }
  component { [std.placed.Placed] { in: "zone" } }
  component { [std.mappable.Mappable] { position { x: 1 y: 0 } } }
}
entity {
  id: "hall-out"
  component { [std.names.Names] { name: "East" } }
  component { [std.exit.Exit] { to: "yard" } }
  component { [std.placed.Placed] { in: "hall" } }
  component { [std.mappable.Mappable] { looks { glyphs: ["g-door"] } } }
}
`
	w, _, err := Compile(os.DirFS(std), fstest.MapFS{WorldFile: {Data: []byte(world)}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.New((&logs{}).logger())
	if err != nil {
		t.Fatal(err)
	}
	door := func() []string {
		var got []string
		for _, gl := range g.Stack("hall", true) {
			if gl.Owner == "hall-out" {
				got = append(got, gl.Shape+" "+gl.Side)
			}
		}
		return got
	}
	if got := door(); !slices.Equal(got, []string{"doorway e"}) {
		t.Fatalf("named East: got %v", got)
	}
	for name, want := range map[string][]string{"west": {"doorway w"}, "out": nil} {
		if err := g.set("hall-out", "Names", "name", name, nil); err != nil {
			t.Fatal(err)
		}
		if got := door(); !slices.Equal(got, want) {
			t.Fatalf("named %s: got %v, want %v", name, got, want)
		}
	}
}
