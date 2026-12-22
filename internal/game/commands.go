package game

import (
	"fmt"
	matcher "hotel-bellweather/internal/dialogue"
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
	c.out = append(c.out, c.Event([]string{c.actor.clientID()}, "command", kind, text, data))
}

func (c *command) observe(room entity, kind, text string) {
	c.out = append(c.out, c.Event(c.audience(room, c.actor), "world", kind, text, nil))
}

// Apply dispatches systems on the candidate state. The session publishes
// deliveries only after the entire operation succeeds.
func (s *State) Apply(id, input string, now int64, hook DialogueHook) ([]Delivery, error) {
	if s.play != nil {
		return s.coreApply(id, input)
	}
	actor := playerID(id)
	if _, ok := s.players[actor]; !ok {
		return nil, protocol.Fail("NOT_IN_GAME", "Join a game first.")
	}
	c := command{State: s, actor: actor}
	verb, arg := Parse(input)
	target := strings.ToLower(arg)
	var err error
	if s.ending != "" {
		// After the end the party can still look around and talk it over,
		// but nothing in the world changes.
		switch verb {
		case "help":
			c.direct("help", "This game is over. look [thing or person]; inventory; map; say <text>; shout <text>; leave to go back to the lobby.", nil)
			return c.out, nil
		case "look", "map", "inventory", "say", "shout":
		default:
			return nil, protocol.Fail("FINISHED", "This game is over. Type leave to go back to the lobby.")
		}
	}
	switch verb {
	case "help":
		c.help()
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
		for _, v := range s.itemViews(actor) {
			names = append(names, v.Name)
		}
		text := strings.Join(names, ", ")
		if text == "" {
			text = "You carry nothing."
		}
		c.direct("inventory", text, nil)
	case "talk", "ask", "charm":
		err = c.converse(verb, target, input, hook)
	case "show":
		err = c.show(target)
	case "open", "use", "take", "drop":
		err = c.interact(verb, target)
	case "press", "push":
		// Pressing a person is pressing them about something.
		if verb == "press" && c.startsWithNPC(target) {
			err = c.converse(verb, target, input, hook)
			break
		}
		// Buttons are used by pressing them, unless the world
		// gives the word an action of its own.
		if !s.verbs[verb] {
			verb = "use"
		}
		err = c.interact(verb, target)
	default:
		if s.verbs[verb] {
			err = c.interact(verb, target)
			break
		}
		// Any exit's word works as a command on its own: "out", "upstairs".
		if _, ok := s.exits(s.parent(actor))[verb]; ok && arg == "" {
			err = c.walk(verb)
			break
		}
		err = protocol.Fail("UNKNOWN_COMMAND", "Unknown command. Type help.")
	}
	if err != nil {
		return nil, err
	}
	return c.out, nil
}

// helpSections lists the commands by what they are for. Each entry is a
// usage and what it does; help lays them out in two aligned columns.
// Keep each line under about 48 characters: the client's command pane is
// narrow, and a wrapped line breaks the columns.
var helpSections = []struct {
	title    string
	commands [][2]string
}{
	{"Look around", [][2]string{
		{"look", "Describe this room"},
		{"look <thing>", "Look closer (also: x)"},
		{"map", "Places you know"},
		{"inventory", "What you carry (also: i)"},
	}},
	{"Move", [][2]string{
		{"go <exit>", "Walk that way"},
		{"<exit>", "Same: north, n, out"},
	}},
	{"Things", [][2]string{
		{"take <thing>", "Pick it up"},
		{"drop <thing>", "Put it down"},
		{"open <thing>", "Open a door or box"},
		{"use <thing>", "Use or switch it"},
	}},
	{"People", [][2]string{
		{"talk <npc>", "Start a conversation"},
		{"ask <npc> <words>", "Ask them something"},
		{"ask <npc> about x", "Ask about a topic"},
		{"charm <npc> <x>", "Ask warmly about x"},
		{"press <npc> <x>", "Push them on x"},
		{"show <x> to <npc>", "Show them a thing"},
		{"say <words>", "Speak to the room"},
		{"shout <words>", "Heard further away"},
	}},
	{"Game", [][2]string{
		{"start", "Begin once all have joined"},
		{"help", "This list"},
	}},
}

func (c *command) start(now int64) error {
	if !c.manifest.AnyoneCanStart && c.actor != c.host {
		return protocol.Fail("HOST_ONLY", "Only the host can start the game.")
	}
	if c.started {
		return protocol.Fail("ALREADY_STARTED", "The game has already started.")
	}
	c.started = true
	c.Flags[world.StartedFlag] = true
	c.ElapsedMS = 0
	c.LastTime = now
	c.direct("started", c.manifest.StartText, nil)
	// The opening plays out over time when the world paces it.
	c.openingNext, c.openingAt = 0, now
	for c.openingNext >= 0 {
		c.out = append(c.out, c.open()...)
		if c.manifest.OpeningPaceMS > 0 {
			c.openingAt = now + c.manifest.OpeningPaceMS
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
	if !c.passable(exit) {
		if exit.Blocked != "" {
			c.direct("blocked", exit.Blocked, nil)
			return nil
		}
		return protocol.Fail("BLOCKED", "That way is closed.")
	}
	name := c.players[c.actor].name
	dest := entity(exit.To)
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
			if to := exits[dir].To; to != "" {
				paths = append(paths, dir+" → "+c.names[entity(to)])
			}
		}
		lines = append(lines, c.names[room]+": "+strings.Join(paths, ", "))
	}
	c.direct("map", strings.Join(lines, "\n"), nil)
}

func (c *command) speak(verb, arg string) error {
	if arg == "" {
		return protocol.Fail("MISSING_ARGUMENT", "Provide a message.")
	}
	data := map[string]string{"speaker": c.actor.clientID(), "mode": verb}
	c.direct("speech", "You "+verb+": "+arg, data)
	listeners := slices.DeleteFunc(c.speechRecipients(c.actor, verb == "shout"), func(other string) bool { return other == c.actor.clientID() })
	if len(listeners) > 0 {
		text := c.players[c.actor].name + " " + verb + "s: " + arg
		c.out = append(c.out, c.Event(listeners, "world", "speech", text, data))
	}
	return nil
}

func (c *command) converse(verb, target, input string, hook DialogueHook) error {
	parts := strings.Fields(target)
	skip := 0
	if len(parts) > 1 && parts[0] == "to" {
		parts, skip = parts[1:], 1
	}
	if len(parts) == 0 {
		return protocol.Fail("MISSING_ARGUMENT", "Name an NPC.")
	}
	// The NPC is named by the first words: talk takes them all, and ask
	// takes the most that name someone here and the rest as what is said.
	e, words := entity(""), 0
	for n := min(len(parts), 4); n > 0 && words == 0; n-- {
		if verb == "talk" && n != len(parts) {
			break
		}
		if found := c.npcHere(strings.Join(parts[:n], " ")); found != (entity("")) {
			e, words = found, n
		}
	}
	if words == 0 {
		return protocol.Fail("NO_NPC", "That person is not here.")
	}
	n, _ := c.speechOf(e)
	if sp, ok := n.dialogue.(world.Speech); ok && sp.HasLines() {
		said := afterFields(input, 1+skip+words)
		if verb == "talk" || strings.TrimSpace(said) == "" {
			_ = c.speakLine(e, n, "", tones[verb])
			return nil
		}
		// A topic the party doesn't know, or none, gets a line for anything.
		topic, ok := c.topicIn(e, said)
		if !ok {
			topic = noTopic
		}
		l := c.speakLine(e, n, topic, tones[verb])
		if hook != nil {
			turn := world.Turn{Normalized: said, Reply: l.Text, Sets: l.Sets}
			if l.On == 0 && l.Topic != "" {
				turn.Outcome, turn.Question = matcher.Answer, l.Topic
			}
			hook(e.clientID(), said, turn)
		}
		return nil
	}
	if verb == "charm" || verb == "press" {
		return protocol.Fail("NO_TOPICS", capitalize(c.name(e))+" only answers questions. Try ask.")
	}
	// The NPC speaks under the name they had when they began.
	speaker := capitalize(c.name(e))
	var text string
	var topics []string
	if verb == "talk" {
		text, topics = n.Hello()
	} else {
		said := afterFields(input, 1+skip+words)
		turn := n.Respond(said, c.Flags)
		text = turn.Reply
		if turn.Sets != "" {
			c.Flags[turn.Sets] = true
		}
		if hook != nil {
			hook(e.clientID(), said, turn)
		}
	}
	data := map[string]any{"npc": e.clientID()}
	if len(topics) > 0 {
		data["topics"] = topics
	}
	c.direct("dialogue", speaker+": "+text, data)
	if n.publicReplies {
		c.observe(c.parent(c.actor), "dialogue", speaker+": "+text)
	}
	return nil
}

// npcHere finds an NPC in reach (in the actor's room, or carried) by id,
// any of its names or the end of one ("alder" for "Mr. Alder").
func (c *command) npcHere(target string) entity {
	t := bare(strings.ToLower(target))
	best, rank := entity(""), 0
	for _, e := range c.speakers {
		if !c.inReach(e) {
			continue
		}
		if r := c.nameRank(e, t); r > rank {
			best, rank = e, r
		}
	}
	return best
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
