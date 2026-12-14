package game

import (
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"slices"
	"strings"
	"unicode"
)

func Parse(input string) (verb, argument string) {
	parts := strings.Fields(input)
	if len(parts) == 0 {
		return "", ""
	}
	verb = strings.ToLower(parts[0])
	argument = strings.Join(parts[1:], " ")
	aliases := map[string]string{"n": "north", "s": "south", "e": "east", "w": "west", "x": "examine", "l": "look", "i": "inventory"}
	if alias, ok := aliases[verb]; ok {
		verb = alias
	}
	if slices.Contains([]string{"north", "south", "east", "west", "up", "down"}, verb) {
		return "go", verb
	}
	return
}

// Apply mutates only the supplied candidate. The session publishes it after persistence succeeds.
func Apply(w *world.World, s *State, id, input string, now int64) ([]Delivery, bool, error) {
	return ApplyWith(w, s, id, input, now, nil)
}

// DialogueHook receives each line a player said to an NPC and how it was handled.
type DialogueHook func(npc, said string, turn world.Turn)

// ApplyWith is Apply that also reports dialogue turns to hook (which may be nil).
func ApplyWith(w *world.World, s *State, id, input string, now int64, hook DialogueHook) ([]Delivery, bool, error) {
	p := s.Player(id)
	if p == nil {
		return nil, false, protocol.Fail("NOT_IN_GAME", "Join a game first.")
	}
	verb, arg := Parse(input)
	target := strings.ToLower(arg)
	var out []Delivery
	changed := false
	direct := func(kind, text string, data any) {
		out = append(out, s.Event([]string{id}, "command", kind, text, data))
	}
	bad := func(code, text string) ([]Delivery, bool, error) { return nil, false, protocol.Fail(code, text) }
	switch verb {
	case "help":
		direct("help", "start; look; go <exit> (north/south/east/west); examine <item>; open/use <item>; take/drop <item>; inventory; map; talk <npc>; ask <npc> <question>; say <text>; shout <text>. Say stays in this room. Shout reaches this room and one sound-carrying connection, never two. Your own words come back once here, not in the world stream.", nil)
	case "start":
		if id != s.Host {
			return bad("HOST_ONLY", "Only the original host may start.")
		}
		if s.Phase != "car" {
			return bad("ALREADY_STARTED", "You have already arrived.")
		}
		s.Phase = "hotel"
		s.ElapsedMS = 0
		s.Chimes = 0
		s.LastTime = now
		changed = true
		direct("started", "You take the last exit.", nil)
		for _, line := range w.Arrival {
			out = append(out, s.Event(s.Audience("", ""), "world", "travel", line, nil))
		}
		for i := range s.Players {
			other := &s.Players[i]
			other.Room = w.Entry
			other.Visited = append(other.Visited, w.Entry)
			out = append(out, s.Event([]string{other.ID}, "world", "room", Describe(w, s, other.Room), nil))
		}
	case "look":
		direct("examine", Describe(w, s, p.Room), nil)
	case "go":
		e, ok := Exits(w, s, p.Room)[target]
		if !ok {
			return bad("NO_EXIT", "There is no visible exit that way.")
		}
		out = append(out, s.Event(s.Audience(p.Room, id), "world", "movement", p.Name+" leaves "+target+".", nil))
		p.Room = e.To
		if !slices.Contains(p.Visited, p.Room) {
			p.Visited = append(p.Visited, p.Room)
		}
		changed = true
		direct("moved", "You go "+target+".", nil)
		out = append(out, s.Event([]string{id}, "world", "room", Describe(w, s, p.Room), nil), s.Event(s.Audience(p.Room, id), "world", "movement", p.Name+" enters.", nil))
	case "say", "shout":
		if arg == "" {
			return bad("MISSING_ARGUMENT", "Provide a message.")
		}
		word := "says"
		if verb == "shout" {
			word = "shouts"
		}
		// The speaker reads their own line once, as a command reply; the world
		// stream carries it only to the others who can hear it.
		direct("speech", "You "+verb+": "+arg, map[string]string{"speaker": id, "mode": verb})
		listeners := slices.DeleteFunc(SpeechRecipients(w, s, p, verb == "shout"), func(other string) bool { return other == id })
		if len(listeners) > 0 {
			out = append(out, s.Event(listeners, "world", "speech", p.Name+" "+word+": "+arg, map[string]string{"speaker": id, "mode": verb}))
		}
	case "map":
		lines := []string{}
		for _, room := range p.Visited {
			exits := Exits(w, s, room)
			paths := []string{}
			for _, dir := range world.Keys(exits) {
				paths = append(paths, dir+" → "+w.Rooms[exits[dir].To].Name)
			}
			lines = append(lines, w.Rooms[room].Name+": "+strings.Join(paths, ", "))
		}
		direct("map", strings.Join(lines, "\n"), nil)
	case "inventory":
		names := []string{}
		for _, item := range world.Keys(w.Items) {
			if s.Locations[item] == "player:"+id {
				names = append(names, w.Items[item].Name)
			}
		}
		text := strings.Join(names, ", ")
		if text == "" {
			text = "You carry nothing."
		}
		direct("inventory", text, nil)
	case "talk", "ask":
		parts := strings.Fields(target)
		if len(parts) == 0 {
			return bad("MISSING_ARGUMENT", "Name an NPC.")
		}
		npc, ok := w.NPCs[parts[0]]
		if !ok || npc.Room != p.Room {
			return bad("NO_NPC", "That person is not here.")
		}
		var text string
		var topics []string
		if verb == "talk" {
			text, topics = npc.Hello()
		} else {
			// Log what the player typed, untouched: Parse folds case and spaces.
			said := afterFields(input, 2)
			turn := npc.Respond(said, s.Flags)
			text = turn.Reply
			if hook != nil {
				hook(parts[0], said, turn)
			}
		}
		data := map[string]any{"npc": parts[0]}
		if len(topics) > 0 {
			data["topics"] = topics
		}
		direct("dialogue", npc.Name+": "+text, data)
	case "examine", "open", "use", "take", "drop":
		if arg == "" {
			return bad("MISSING_ARGUMENT", "Name an item.")
		}
		visible := func(candidate string) bool {
			return s.Locations[candidate] == p.Room || s.Locations[candidate] == "player:"+id
		}
		// An exact item ID wins over display names, so every item stays addressable.
		itemID := ""
		if _, ok := w.Items[target]; ok && visible(target) {
			itemID = target
		} else {
			for _, candidate := range world.Keys(w.Items) {
				if strings.ToLower(w.Items[candidate].Name) == target && visible(candidate) {
					itemID = candidate
					break
				}
			}
		}
		item := w.Items[itemID]
		if itemID == "" {
			return bad("NO_ITEM", "You cannot see that item here.")
		}
		if verb == "examine" {
			direct("examine", item.Description, nil)
			break
		}
		if verb == "take" || verb == "drop" {
			if !item.Takeable {
				return bad("FIXED_ITEM", "That item cannot be carried.")
			}
			if verb == "take" && s.Locations[itemID] != p.Room {
				return bad("ALREADY_HELD", "You already carry that.")
			}
			if verb == "drop" && s.Locations[itemID] != "player:"+id {
				return bad("NOT_HELD", "You are not carrying that.")
			}
			location := p.Room
			action := "drops"
			if verb == "take" {
				location = "player:" + id
				action = "takes"
			}
			s.Locations[itemID] = location
			changed = true
			direct("item", "You "+verb+" "+item.Name+".", nil)
			out = append(out, s.Event(s.Audience(p.Room, id), "world", "interaction", p.Name+" "+action+" "+item.Name+".", nil))
			break
		}
		a, ok := item.Actions[verb]
		if !ok {
			return bad("NO_ACTION", "You cannot "+verb+" that.")
		}
		if a.Flag != "" && s.Flags[a.Flag] {
			direct("interaction", a.Repeat, nil)
			break
		}
		direct("interaction", a.Result, nil)
		out = append(out, s.Event(s.Audience(p.Room, id), "world", "interaction", p.Name+" "+a.Observation, nil))
		if a.Flag != "" {
			s.Flags[a.Flag] = true
			changed = true
		}
		if a.Effect != nil {
			out = append(out, s.Event(s.Audience(a.Effect.Room, ""), "world", "effect", a.Effect.Text, nil))
		}
	default:
		return bad("UNKNOWN_COMMAND", "Unknown command. Type help.")
	}
	return out, changed, nil
}

// afterFields returns s after its first n whitespace-separated fields, with
// the rest's case and inner spacing kept.
func afterFields(s string, n int) string {
	for i := 0; i < n; i++ {
		s = strings.TrimLeftFunc(s, unicode.IsSpace)
		end := strings.IndexFunc(s, unicode.IsSpace)
		if end < 0 {
			return ""
		}
		s = s[end:]
	}
	return strings.TrimSpace(s)
}
