package game

import (
	"context"
	"slices"
	"strings"
	"testing"

	"hotel-bellweather/internal/world"
)

// Exercise the authoring format and the runtime together. No game code knows
// about the guide, the lock, the ticket or the names of these commands.
const station = `# proto-message: bellweather.world.v2.Collection
entities: {id:"world" name:{value:"Station"}
 world:{anyone_can_start:true
        start_text:{value:"All aboard!"} join_text:{value:"arrives."}
        allow_late_join:true shout_hops:2 full_descriptions:true}
 intro:{lines:{value:"Welcome."}} spawn:{start:"platform" entry:"platform" max_players:3}}
entities: {id:"zone" zone:{} name:{value:"Station"}}
entities: {id:"platform" name:{value:"Platform"} room:{} location:{in:"zone"}
 description:{text:{value:"A crowd."} additions:{conditions:{entity:"gate" state:"open"} text:{value:"Green light."}}}
 usable:{actions:{command:"summon" result:{value:"Here."} observation:{value:"calls."}
   changes:{entity:"guide" move_to:"platform"}}}}
entities: {id:"hall" name:{value:"Hall"} room:{} location:{in:"zone"} description:{text:{value:"A queue."}}}
entities: {id:"office" name:{value:"Office"} room:{} location:{in:"zone"} description:{text:{value:"A desk."}}
 clock:{near:{value:"Chirp."} far:{value:"Bird."} interval_ms:200 sound_hops:1}}
entities: {id:"gate" name:{value:"iron gate"} description:{text:{value:"A reader."}}
 exit:{from:"platform" to:"hall" direction:"north" back:"south" sound:true before_start:true
       traverse_if:{entity:"gate" state:"open"}}
 usable:{actions:{command:"unlock" requires_item:"ticket" blocked:{value:"Ticket please."}
   state:"open" repeat:{value:"Already."} result:{value:"Click."} observation:{value:"unlocks it."}
   changes:{entity:"ticket" remove:true} changes:{entity:"office" set:"visible"}}}}
entities: {id:"corridor" exit:{from:"hall" to:"office" direction:"east" back:"west" sound:true
   conditions:{entity:"office" state:"visible"}}}
entities: {id:"guide" name:{value:"Guide"} portable:{} container:{}
 speech:{dialogue:"guide.textproto" public_replies:true clarification:{value:"Choose {choices}."}}
 usable:{actions:{command:"request" conditions:{entity:"ticket" in:"guide"}
   result:{value:"Ticket."} observation:{value:"asks."} changes:{entity:"ticket" give_to_actor:true}}}}
entities: {id:"ticket" name:{value:"ticket"} portable:{} location:{in:"guide"} description:{text:{value:"One ride."}}}
entities: {id:"watch" name:{value:"watch"} portable:{} location:{in:"platform"} description:{text:{value:"A watch."}}
 clock:{near:{value:"Tick."} sound_hops:0 interval_ms:100 conditions:{entity:"watch" state:"on"}}
 usable:{actions:{verb:VERB_USE state:"on" result:{value:"On."} observation:{value:"winds it."}
   undo:{value:"Off."} undo_observation:{value:"stops it."} undo_changes:{entity:"office" clear:"visible"}}}}
`

func stationGame(t *testing.T) *State {
	t.Helper()
	return stationWith(t, station)
}

func stationWith(t *testing.T, source string) *State {
	t.Helper()
	w, err := world.LoadFrom(func(path string) ([]byte, error) {
		if path == world.ManifestFile {
			return []byte(source), nil
		}
		return []byte(`# proto-message: bellweather.world.v2.Dialogue
greeting:{value:"Hello."} fallback:{value:"Sorry."}
questions:{id:"train" phrasings:{value:"train"} reply:{value:"Later."}}
questions:{id:"fare" phrasings:{value:"fare"} reply:{value:"Free."}}
clarifications:{phrasings:{value:"trip"} questions:"train" questions:"fare"}
`), nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := newGame(t, Compile(w), "a")
	if err := s.Add("b", "Bob"); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAuthoredInteractions(t *testing.T) {
	s := stationGame(t)
	if got := s.RoomPane("a").Exits; len(got) != 1 || got[0].Dir != "north" {
		t.Fatal(got)
	}
	_, err := s.Apply("a", "north", 0, nil)
	hasCode(t, err, "BLOCKED")
	if text, _ := find(apply(t, s, "a", "look north", 0), "a", "command", "examine"); text != "A reader." {
		t.Fatal(text)
	}
	if text, _ := find(apply(t, s, "a", "unlock iron gate", 0), "a", "command", "interaction"); text != "Ticket please." {
		t.Fatal(text)
	}
	if len(s.states) != 0 {
		t.Fatal("blocked action changed state")
	}
	if _, err := s.Apply("a", "request guide", 0, nil); err == nil {
		t.Fatal("offstage guide in reach")
	}
	_, err = s.Apply("a", "summon missing", 0, nil)
	hasCode(t, err, "NO_ITEM")
	_, err = s.Apply("a", "request", 0, nil)
	hasCode(t, err, "MISSING_ARGUMENT")
	apply(t, s, "a", "summon", 0)
	apply(t, s, "a", "take guide", 0)
	if _, err := s.Apply("b", "talk guide", 0, nil); err == nil {
		t.Fatal("carried guide visible to others")
	}
	out := apply(t, s, "a", "ask guide trip", 0)
	if text, _ := find(out, "b", "world", "dialogue"); text != "Guide: Choose train or fare." {
		t.Fatal(text)
	}
	apply(t, s, "a", "request guide", 0)
	_, err = s.Apply("a", "request guide", 0, nil)
	hasCode(t, err, "BLOCKED")
	if len(s.View("a").Inventory) != 2 {
		t.Fatal("missing ticket or guide")
	}
	before := s.Clone()
	apply(t, s, "a", "unlock gate", 0)
	if len(before.states) > 0 || len(before.View("a").Inventory) != 2 {
		t.Fatal("clone shared mutable components")
	}
	if len(s.View("a").Inventory) != 1 || !strings.Contains(s.View("b").Room.Description, "Green light.") {
		t.Fatal("missing changes")
	}
	apply(t, s, "b", "north", 0)
	apply(t, s, "b", "south", 0)
	if len(newGame(t, s.Definitions, "d").states) > 0 {
		t.Fatal("state crossed parties")
	}
}

func TestAuthoredPartyAndSound(t *testing.T) {
	s := stationGame(t)
	if text, _ := find(s.Arrival("b", true), "a", "world", "joined"); text != "Bob arrives." {
		t.Fatal(text)
	}
	if text, _ := find(apply(t, s, "b", "start", 0), "b", "command", "started"); text != "All aboard!" {
		t.Fatal(text)
	}
	if err := s.Add("c", "Cal"); err != nil || s.parent(playerID("c")) != entity("platform") {
		t.Fatal(err)
	}
	hasCode(t, s.Add("d", "Dee"), "FULL")
	apply(t, s, "a", "summon platform", 0)
	apply(t, s, "a", "request guide", 0)
	apply(t, s, "a", "unlock gate", 0)
	apply(t, s, "b", "north", 0)
	apply(t, s, "c", "north", 0)
	apply(t, s, "c", "east", 0)
	if got := s.speechRecipients(playerID("a"), true); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatal(got)
	}
	apply(t, s, "a", "take watch", 0)
	apply(t, s, "a", "use watch", 0)
	apply(t, s, "a", "north", 0)
	if out, _ := s.Advance(100); len(out) != 2 || out[0].Message.Text != "Tick." {
		t.Fatal(out)
	}
	if out, _ := s.Advance(200); len(out) != 5 {
		t.Fatal(out)
	}
	if out, _ := s.Advance(200); len(out) != 0 {
		t.Fatal("duplicate chime")
	}
	apply(t, s, "a", "use watch", 200)
	if out, _ := s.Advance(1000); len(out) != 1 || out[0].Message.Text != "Chirp." {
		t.Fatal(out)
	}
	if text, _ := find(apply(t, s, "b", "south", 1000), "b", "command", "moved"); !strings.Contains(text, "A crowd.") {
		t.Fatal(text)
	}
}

func TestLocalSpeechRanges(t *testing.T) {
	s := stationWith(t, strings.Replace(station, "shout_hops:2", "shout_hops:0 say_hops:0", 1))
	apply(t, s, "a", "start", 0)
	apply(t, s, "a", "summon", 0)
	apply(t, s, "a", "request guide", 0)
	apply(t, s, "a", "unlock gate", 0)
	apply(t, s, "b", "north", 0)
	for _, shout := range []bool{false, true} {
		if got := s.speechRecipients(playerID("a"), shout); !slices.Equal(got, []string{"a"}) {
			t.Errorf("shout=%v recipients = %v", shout, got)
		}
	}
}

func TestKeepPositionsLateJoin(t *testing.T) {
	s := stationWith(t, strings.Replace(station, `entry:"platform"`, `entry:"hall" keep_positions:true`, 1))
	apply(t, s, "b", "start", 0)
	if err := s.Add("c", "Cal"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "platform", "b": "platform", "c": "hall"} {
		if got := s.parent(playerID(id)); got != entity(want) {
			t.Errorf("%s is in %v, want %s", id, got, want)
		}
	}
}

func TestSwitchRequiresItemOnUndo(t *testing.T) {
	s := stationWith(t, strings.Replace(station, `verb:VERB_USE`, `verb:VERB_USE requires_item:"ticket"`, 1))
	apply(t, s, "a", "summon", 0)
	apply(t, s, "a", "request guide", 0)
	apply(t, s, "a", "use watch", 0)
	_, err := s.Apply("b", "use watch", 0, nil)
	hasCode(t, err, "BLOCKED")
	if text, _ := find(apply(t, s, "a", "use watch", 0), "a", "command", "interaction"); text != "Off." {
		t.Fatal(text)
	}
}

func TestHotelLocalState(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	for _, target := range []string{"visor", "glove-compartment"} {
		if text, _ := find(apply(t, s, "a", "open "+target, 0), "a", "command", "interaction"); !strings.HasPrefix(text, "You ") {
			t.Fatal(text)
		}
	}
	if len(s.states) != 2 || len(s.Flags) != 0 {
		t.Fatal("shared open state")
	}
	apply(t, s, "a", "use radio", 0)
	apply(t, s, "a", "use radio", 0)
	if len(s.states) != 2 {
		t.Fatal("switch did not clear its own state")
	}

}

func TestRollbackOnContainerCycle(t *testing.T) {
	s := stationGame(t)
	// A dynamic cycle can only be detected at the point of the move.
	s.containers[entity("ticket")] = true
	s.actions[entity("platform")]["test"] = world.Action{State: "used", Changes: []world.Change{
		{Entity: "guide", MoveTo: "platform"}, {Entity: "guide", MoveTo: "ticket"},
	}}
	s.verbs["test"] = true
	published := 0
	session := NewSession(s, fixedClock{}, func(out []Delivery) { published += len(out) })
	defer session.Stop()
	_, err := session.Do(context.Background(), func(candidate *State, now int64) (any, []Delivery, error) {
		out, err := candidate.Apply("a", "test platform", now, nil)
		return nil, out, err
	})
	if err == nil || published != 0 {
		t.Fatal("cycle committed")
	}
	value, err := session.Do(context.Background(), func(candidate *State, _ int64) (any, []Delivery, error) {
		return len(candidate.states) == 0 && candidate.parent(entity("guide")) == (entity("")), nil, nil
	})
	if err != nil || value != true {
		t.Fatal("failed operation leaked", err)
	}
}

func TestStartingInPlaceAndForgettingVisits(t *testing.T) {
	w := testWorld(t)
	w.StartingRoom = "atrium"
	w.KeepPositions = true
	w.SayHops = 1
	r := w.Rooms["atrium"]
	r.ForgetOnExit = true
	r.Plot = &world.Plot{}
	gallery := w.Rooms["gallery"]
	gallery.Plot = &world.Plot{Y: -1}
	w.Rooms["gallery"] = gallery
	x := r.Exits["north"]
	x.BeforeStart = true
	r.Exits["north"] = x
	w.Rooms["atrium"] = r
	s := newGame(t, Compile(w), "a")
	if err := s.Add("b", "Bob"); err != nil {
		t.Fatal(err)
	}
	s.Arrival("a", false)
	apply(t, s, "a", "north", 0)
	apply(t, s, "a", "start", 0)
	if s.parent(playerID("a")) != entity("gallery") || s.parent(playerID("b")) != entity("atrium") {
		t.Fatal("start moved players")
	}
	if _, ok := find(apply(t, s, "a", "say hello", 0), "b", "world", "speech"); !ok {
		t.Fatal("one-hop speech failed")
	}
	if slices.Contains(s.visited[playerID("a")], entity("atrium")) {
		t.Fatal("remembered atrium")
	}
	if node := s.MapPane("a").Nodes["atrium"]; node.State != "remembered" || node.Name != "" {
		t.Fatalf("forgotten room on map = %+v", node)
	}
	for _, exit := range s.RoomPane("a").Exits {
		if exit.Dir == "south" && exit.To != "" {
			t.Fatalf("forgotten destination = %q", exit.To)
		}
	}
	if text, _ := find(apply(t, s, "a", "south", 0), "a", "command", "moved"); !strings.Contains(text, w.Rooms["atrium"].Description) {
		t.Fatal(text)
	}
}

func TestHelpListsCommandsInColumns(t *testing.T) {
	s := stationGame(t)
	s.verbs["ring"] = true
	out := apply(t, s, "a", "help", 0)
	if len(out) != 1 || out[0].Message.Kind != "help" {
		t.Fatal("help not delivered", out)
	}
	text := out[0].Message.Text
	lines := strings.Split(text, "\n")
	if lines[0] != "Look around" {
		t.Fatalf("first line %q is not a section title", lines[0])
	}
	// Every description starts in the same column.
	column := -1
	for _, line := range lines {
		if !strings.HasPrefix(line, "  ") {
			continue
		}
		at := strings.Index(line[2:], "  ") + 2
		for at < len(line) && line[at] == ' ' {
			at++
		}
		if column < 0 {
			column = at
		}
		if at != column {
			t.Fatalf("description out of line in %q", line)
		}
		if len(line) > 48 {
			t.Fatalf("%q is too wide for the command pane", line)
		}
	}
	if !strings.Contains(text, "  ask <npc> <words>  Ask them something") {
		t.Fatal("longest usage not aligned", text)
	}
	_, verbs, _ := strings.Cut(text, "This world also understands: ")
	verbs, _, _ = strings.Cut(verbs, "\n")
	if !strings.Contains(verbs, "ring") || strings.Contains(verbs, "open") || strings.Contains(verbs, "use") {
		t.Fatal("world verbs not listed once", text)
	}
}
