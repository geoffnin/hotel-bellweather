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
`

func withPatterns(extra string) func(string) string {
	return func(s string) string { return s + patterns + extra }
}

func TestPrototypes(t *testing.T) {
	w, err := Load(copyWorld(t, "../../tests/worlds/observatory", manifestFile, withPatterns("")))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"lamp", "old-lamp", "guide", "study"} {
		_, item := w.Items[id]
		_, npc := w.NPCs[id]
		_, room := w.Rooms[id]
		if item || npc || room {
			t.Errorf("prototype %s was spawned", id)
		}
	}
	plain := w.Items["lamp-1"]
	if plain.Name != "brass lamp" || plain.Parent != "atrium" || plain.Description != "A brass lamp." || !plain.Takeable || w.Actions["lamp-1"]["use"].Result != "It glows." {
		t.Errorf("lamp-1 %+v", plain)
	}
	// Two levels: old-lamp replaces the description, lamp-2 the name.
	dented := w.Items["lamp-2"]
	if dented.Name != "dented lamp" || dented.Description != "A dented brass lamp." || w.Actions["lamp-2"]["use"].Result != "It glows." {
		t.Errorf("lamp-2 %+v", dented)
	}
	// Location is never inherited, so lamp-3 starts offstage.
	if bare := w.Items["lamp-3"]; bare.Parent != "" || w.Actions["lamp-3"] != nil || !bare.Takeable {
		t.Errorf("lamp-3 %+v", bare)
	}
	if g := w.NPCs["guide-1"]; g.Name != "a guide" || g.Parent != "gallery" || g.Description != "A guide in a grey coat." || g.Dialogue != "dialogue/keeper.textproto" {
		t.Errorf("guide-1 %+v", g)
	}
	if r := w.Rooms["study-1"]; r.Name != "First study" || r.Zone != "observatory" || r.Description != "A quiet study." {
		t.Errorf("study-1 %+v", r)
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
