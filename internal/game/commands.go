package game

import (
	"fmt"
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
	aliases := map[string]string{"n": "north", "s": "south", "e": "east", "w": "west", "x": "look", "l": "look", "examine": "look", "describe": "look", "i": "inventory"}
	if alias, ok := aliases[verb]; ok {
		verb = alias
	}
	if slices.Contains([]string{"north", "south", "east", "west", "up", "down"}, verb) {
		return "go", verb
	}
	// "turn on the radio", "switch off radio", "turn the radio off".
	if verb == "turn" || verb == "switch" {
		rest := parts[1:]
		if len(rest) > 1 && (strings.EqualFold(rest[0], "on") || strings.EqualFold(rest[0], "off")) {
			return "turn " + strings.ToLower(rest[0]), strings.Join(rest[1:], " ")
		}
		if n := len(rest); n > 1 && (strings.EqualFold(rest[n-1], "on") || strings.EqualFold(rest[n-1], "off")) {
			return "turn " + strings.ToLower(rest[n-1]), strings.Join(rest[:n-1], " ")
		}
	}
	return
}

// DialogueHook receives each line a player said to an NPC and how it was handled.
type DialogueHook func(npc, said string, turn world.Turn)

type command struct {
	*State
	actor entity
	out   []Delivery
}

func (c *command) direct(kind, text string, data any) {
	c.out = append(c.out, c.Event([]string{c.actor.id}, "command", kind, text, data))
}

func (c *command) observe(room entity, kind, text string) {
	c.out = append(c.out, c.Event(c.audience(room, c.actor), "world", kind, text, nil))
}

// Apply dispatches systems on the candidate state. The session publishes
// deliveries only after the entire operation succeeds.
func (s *State) Apply(id, input string, now int64, hook DialogueHook) ([]Delivery, error) {
	actor := playerID(id)
	if _, ok := s.players[actor]; !ok {
		return nil, protocol.Fail("NOT_IN_GAME", "Join a game first.")
	}
	c := command{State: s, actor: actor}
	verb, arg := Parse(input)
	target := strings.ToLower(arg)
	var err error
	switch verb {
	case "help":
		c.direct("help", "start; look [thing or person] (also examine, describe); go <exit> (north/south/east/west); open/use/tune/turn on/turn off <item>; take/drop <item>; inventory; map; talk <npc>; ask <npc> <question>; say <text>; shout <text>. Say stays in this room. Shout reaches this room and one sound-carrying connection, never two. Your own words come back once here, not in the world stream.", nil)
	case "start":
		err = c.start(now)
	case "look":
		err = c.look(target)
	case "go":
		err = c.walk(target)
	case "say", "shout":
		err = c.speak(verb, arg)
	case "map":
		c.showMap()
	case "inventory":
		names := []string{}
		for e := range s.at(actor, s.itemOrder) {
			names = append(names, s.items[e].name)
		}
		text := strings.Join(names, ", ")
		if text == "" {
			text = "You carry nothing."
		}
		c.direct("inventory", text, nil)
	case "talk", "ask":
		err = c.converse(verb, target, input, hook)
	case "open", "use", "turn on", "turn off", "tune", "take", "drop":
		err = c.interact(verb, target)
	default:
		err = protocol.Fail("UNKNOWN_COMMAND", "Unknown command. Type help.")
	}
	if err != nil {
		return nil, err
	}
	return c.out, nil
}

func (c *command) start(now int64) error {
	if c.actor != c.host {
		return protocol.Fail("HOST_ONLY", "Only the original host may start.")
	}
	if c.started {
		return protocol.Fail("ALREADY_STARTED", "You have already arrived.")
	}
	c.started = true
	c.ElapsedMS = 0
	c.Chimes = 0
	c.LastTime = now
	c.direct("started", "You take the last exit.", nil)
	// The arrival plays out over time when the world paces it, and the
	// party reaches the entry room after its last line.
	c.arrivalNext, c.arrivalAt = 0, now
	for c.arrivalNext >= 0 {
		c.out = append(c.out, c.arrive()...)
		if c.manifest.ArrivalPaceMS > 0 {
			c.arrivalAt = now + c.manifest.ArrivalPaceMS
			break
		}
	}
	return nil
}

func (c *command) walk(direction string) error {
	from := c.parent(c.actor)
	exit, ok := c.exits(from)[direction]
	if !ok {
		return protocol.Fail("NO_EXIT", "There is no visible exit that way.")
	}
	name := c.players[c.actor].name
	dest := roomID(exit.To)
	c.observe(from, "movement", name+" leaves "+direction+".")
	c.out = append(c.out, c.enter(c.actor, dest, "moved")...)
	if c.parent(c.actor) != dest {
		return fmt.Errorf("could not move %v to %v", c.actor, dest)
	}
	c.observe(dest, "movement", name+" enters.")
	return nil
}

func (c *command) showMap() {
	lines := []string{}
	for _, room := range c.visited[c.actor] {
		exits := c.exits(room)
		paths := []string{}
		for _, dir := range world.Keys(exits) {
			paths = append(paths, dir+" → "+c.rooms[roomID(exits[dir].To)].Name)
		}
		lines = append(lines, c.rooms[room].Name+": "+strings.Join(paths, ", "))
	}
	c.direct("map", strings.Join(lines, "\n"), nil)
}

func (c *command) speak(verb, arg string) error {
	if arg == "" {
		return protocol.Fail("MISSING_ARGUMENT", "Provide a message.")
	}
	data := map[string]string{"speaker": c.actor.id, "mode": verb}
	c.direct("speech", "You "+verb+": "+arg, data)
	listeners := slices.DeleteFunc(c.speechRecipients(c.actor, verb == "shout"), func(other string) bool { return other == c.actor.id })
	if len(listeners) > 0 {
		text := c.players[c.actor].name + " " + verb + "s: " + arg
		c.out = append(c.out, c.Event(listeners, "world", "speech", text, data))
	}
	return nil
}

func (c *command) converse(verb, target, input string, hook DialogueHook) error {
	parts := strings.Fields(target)
	if len(parts) == 0 {
		return protocol.Fail("MISSING_ARGUMENT", "Name an NPC.")
	}
	e := npcID(parts[0])
	n, ok := c.npcs[e]
	if !ok || c.parent(e) != c.parent(c.actor) {
		return protocol.Fail("NO_NPC", "That person is not here.")
	}
	var text string
	var topics []string
	if verb == "talk" {
		text, topics = n.Hello()
	} else {
		said := afterFields(input, 2)
		turn := n.Respond(said, c.Flags)
		text = turn.Reply
		if hook != nil {
			hook(e.id, said, turn)
		}
	}
	data := map[string]any{"npc": e.id}
	if len(topics) > 0 {
		data["topics"] = topics
	}
	c.direct("dialogue", n.name+": "+text, data)
	return nil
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
