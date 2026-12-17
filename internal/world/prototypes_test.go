package world

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// patterns adds prototypes and entities based on them to the observatory.
const patterns = `
entities: {
  id: "lamp"
  name: { value: "brass lamp" }
  prototype: {}
  description: { text: { value: "A brass lamp." } }
  portable: {}
  usable: { actions: { verb: VERB_USE result: { value: "It glows." } observation: { value: "lights a lamp." } } }
}
entities: {
  id: "old-lamp"
  based_on: "lamp"
  prototype: {}
  description: { text: { value: "A dented brass lamp." } }
}
entities: {
  id: "lamp-1"
  based_on: "lamp"
  location: { in: "atrium" }
}
entities: {
  id: "lamp-2"
  name: { value: "dented lamp" }
  based_on: "old-lamp"
  location: { in: "atrium" }
}
entities: {
  id: "lamp-3"
  based_on: "lamp"
  without: "usable"
}
entities: {
  id: "guide"
  name: { value: "a guide" }
  prototype: {}
  description: { text: { value: "A guide in a grey coat." } }
  speech: { dialogue: "dialogue/keeper.textproto" }
}
entities: {
  id: "guide-1"
  based_on: "guide"
  location: { in: "gallery" }
}
entities: {
  id: "study"
  prototype: {}
  room: {}
  description: { text: { value: "A quiet study." } }
}
entities: {
  id: "chiming-clock"
  name: { value: "a clock" }
  prototype: {}
  clock: { near: { value: "tick" } far: { value: "tock" } }
}
entities: {
  id: "study-1"
  name: { value: "First study" }
  based_on: "study"
  location: { in: "observatory" }
}
entities: {
  id: "study-door"
  prototype: {}
  exit: { from: "atrium" direction: "down" to: "study-1" back: "up" }
}
entities: {
  id: "study-door-1"
  based_on: "study-door"
}
`

func withPatterns(extra string) func(string) string {
	return func(s string) string { return s + patterns + extra }
}

func TestPrototypes(t *testing.T) {
	w, err := Load(copyWorld(t, "../../tests/worlds/observatory", manifestFile, withPatterns("")))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"lamp", "old-lamp", "guide", "study", "chiming-clock"} {
		_, room := w.Rooms[id]
		_, clock := w.Clocks[id]
		_, speech := w.Speech[id]
		if w.Things[id] || room || clock || speech || w.Names[id] != "" {
			t.Errorf("prototype %s was spawned", id)
		}
	}
	desc := func(id string) string { return w.Descriptions[id].Text }
	if w.Names["lamp-1"] != "brass lamp" || w.Spawn["lamp-1"] != "atrium" || desc("lamp-1") != "A brass lamp." || !w.Portable["lamp-1"] || w.Actions["lamp-1"]["use"].Result != "It glows." {
		t.Errorf("lamp-1: %q in %q, %q", w.Names["lamp-1"], w.Spawn["lamp-1"], desc("lamp-1"))
	}
	// Two levels: old-lamp replaces the description, lamp-2 the name.
	if w.Names["lamp-2"] != "dented lamp" || desc("lamp-2") != "A dented brass lamp." || w.Actions["lamp-2"]["use"].Result != "It glows." {
		t.Errorf("lamp-2: %q, %q", w.Names["lamp-2"], desc("lamp-2"))
	}
	// Location is never inherited, so lamp-3 starts offstage.
	if !w.Things["lamp-3"] || w.Spawn["lamp-3"] != "" || w.Actions["lamp-3"] != nil || !w.Portable["lamp-3"] {
		t.Errorf("lamp-3 in %q, actions %v", w.Spawn["lamp-3"], w.Actions["lamp-3"])
	}
	if w.Names["guide-1"] != "a guide" || w.Spawn["guide-1"] != "gallery" || desc("guide-1") != "A guide in a grey coat." || w.Speech["guide-1"].Dialogue != "dialogue/keeper.textproto" {
		t.Errorf("guide-1: %q in %q, %q, %+v", w.Names["guide-1"], w.Spawn["guide-1"], desc("guide-1"), w.Speech["guide-1"])
	}
	if r, ok := w.Rooms["study-1"]; !ok || w.Names["study-1"] != "First study" || r.Zone != "observatory" || desc("study-1") != "A quiet study." {
		t.Errorf("study-1 %+v %q %q", r, w.Names["study-1"], desc("study-1"))
	}
	// study-door-1 inherits its whole Exit; the prototype itself links nothing.
	if down := w.Rooms["atrium"].Exits["down"]; down.ID != "study-door-1" || down.To != "study-1" || w.Rooms["study-1"].Exits["up"].To != "atrium" {
		t.Errorf("atrium down = %+v, study-1 up = %+v", down, w.Rooms["study-1"].Exits["up"])
	}
}

func TestPrototypeMistakes(t *testing.T) {
	for _, tc := range []struct{ name, extra, want string }{
		{"unknown base", `entities: { id: "x" based_on: "nope" }`, `entity x is based on "nope", which isn't a prototype`},
		{"base is not a prototype", `entities: { id: "x" based_on: "coin" }`, `entity x is based on "coin", which isn't a prototype`},
		{"itself", `entities: { id: "x" prototype: {} based_on: "x" }`, "entity x is based on itself"},
		{"circle", `entities: { id: "x" prototype: {} based_on: "y" } entities: { id: "y" prototype: {} based_on: "x" }`, "based_on goes round in a circle: x -> y -> x"},
		{"placed prototype", `entities: { id: "x" prototype: {} location: { in: "atrium" } }`, "entity x is a prototype, so it isn't placed anywhere"},
		{"plotted prototype", `entities: { id: "x" prototype: {} room: {} plot: {} }`, "entity x is a prototype, so it isn't on a map"},
		{"without and no base", `entities: { id: "x" without: "usable" }`, "entity x lists components in without but isn't based on a prototype"},
		{"without a field that isn't a component", `entities: { id: "x" based_on: "lamp" without: "name" }`, `entity x lists "name" in without, which isn't a component`},
		{"without a component it doesn't inherit", `entities: { id: "x" based_on: "lamp" without: "speech" }`, "entity x lists speech in without, but lamp doesn't have it"},
		{"without what it sets", `entities: { id: "x" based_on: "lamp" without: "portable" portable: {} }`, "entity x both sets portable and lists it in without"},
		{"without location", `entities: { id: "x" based_on: "lamp" without: "location" }`, "entity x lists location in without, which is never inherited"},
		{"merged combination is checked", `entities: { id: "x" based_on: "lamp" room: {} location: { in: "observatory" } }`, "entity x has room and portable, which can't be combined yet"},
		{"merged requirements are checked", `entities: { id: "x" based_on: "study" }`, "entity x has room, which needs location too"},
		{"prototype pairs are checked", `entities: { id: "x" prototype: {} room: {} portable: {} }`, "entity x has room and portable, which can't be combined yet"},
		{"a prototype is not a place", `entities: { id: "x" based_on: "lamp" location: { in: "study" } }`, `location must name a room, not "study"`},
		{"a prototype container holds nothing", `entities: { id: "chest" prototype: {} description: { text: { value: "A chest." } } container: {} } entities: { id: "x" based_on: "lamp" location: { in: "chest" } }`, `location must name a room, not "chest"`},
		{"exits can't lead to a prototype", `entities: { id: "x" exit: { from: "atrium" direction: "down" to: "study" } }`, "unknown exit target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(copyWorld(t, "../../tests/worlds/observatory", manifestFile, withPatterns(tc.extra)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestResolveLeavesItsInputAlone(t *testing.T) {
	c := &worldpb.Collection{}
	if err := prototext.Unmarshal([]byte(patterns), c); err != nil {
		t.Fatal(err)
	}
	before := proto.Clone(c)
	out, err := Resolve(c.GetEntities())
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(before, c) {
		t.Fatal("Resolve changed its input")
	}
	if len(out) != len(c.GetEntities()) || out[2].GetId() != "lamp-1" || out[2].GetBasedOn() != "" || out[2].GetUsable() == nil || out[0] != c.GetEntities()[0] {
		t.Fatalf("resolved table %v", out)
	}
}

func TestPrototypeGoesWithEveryComponent(t *testing.T) {
	r := Rules()
	for name, rule := range r {
		if name == prototype {
			continue
		}
		if !strings.Contains(strings.Join(r[prototype].With, " "), name) || !strings.Contains(strings.Join(rule.With, " "), prototype) {
			t.Errorf("prototype and %s should combine both ways", name)
		}
	}
	if err := Check([]string{"room", "description", "prototype"}); err != nil {
		t.Errorf("a room prototype needs no location: %v", err)
	}
}
