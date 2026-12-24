package game

import (
	"fmt"
	"hotel-bellweather/internal/protocol"
	"maps"
	"slices"
	"strings"
)

// How events and panes are presented: the style rule names the client
// draws them in, and the words a player can use. The client knows only
// rule names and colours; which rule fits is decided here.

// eventStyles are the style rules event kinds are drawn in, when it isn't
// the rule named after the kind itself.
var eventStyles = map[string]string{
	"dialogue": "npc", "travel": "scenery", "movement": "observe",
	"examine": "result", "map": "result", "inventory": "result",
	"moved": "result", "arrived": "result", "started": "result",
	"lobby": "system",
}

// Event addresses an event to players, with its style and, for a room's
// text, the room's name as a title run.
func (s *State) Event(ids []string, stream, kind, text string, data any) Delivery {
	m := protocol.Message{Type: "event", Game: s.Code, Stream: stream, Kind: kind, Text: text, Data: data, Style: eventStyles[kind]}
	room := entity(dataRoom(data))
	if _, ok := s.rooms[room]; ok && s.names[room] != "" && strings.HasPrefix(text, s.names[room]) {
		name := s.names[room]
		m.Runs = []protocol.Run{{Text: name, Style: "room.title"}}
		if rest := text[len(name):]; rest != "" {
			m.Runs = append(m.Runs, protocol.Run{Text: rest})
		}
	}
	return Delivery{ids, m}
}

// dataRoom is the room id an event's data names, if any.
func dataRoom(data any) string {
	switch d := data.(type) {
	case map[string]any:
		id, _ := d["room"].(string)
		return id
	case map[string]string:
		return d["room"]
	}
	return ""
}

// help is the help event: section titles as headings and each usage as a
// verb, lined up in two columns for a monospaced font.
func (c *command) help() {
	width := 0
	for _, section := range helpSections {
		for _, cmd := range section.commands {
			width = max(width, len(cmd[0]))
		}
	}
	var runs []protocol.Run
	add := func(text, style string) { runs = append(runs, protocol.Run{Text: text, Style: style}) }
	for i, section := range helpSections {
		if i > 0 {
			add("\n", "")
		}
		add(section.title, "panel.heading")
		add("\n", "")
		for _, cmd := range section.commands {
			add("  ", "")
			add(cmd[0], "verb")
			add(fmt.Sprintf("%*s  %s\n", width-len(cmd[0]), "", cmd[1]), "")
		}
	}
	listed := map[string]bool{}
	for _, section := range helpSections {
		for _, cmd := range section.commands {
			listed[strings.Fields(cmd[0])[0]] = true
		}
	}
	extra := []string{}
	for _, verb := range slices.Sorted(maps.Keys(c.verbs)) {
		if !listed[verb] {
			extra = append(extra, verb)
		}
	}
	if len(extra) > 0 {
		add("\nThis world also understands: "+strings.Join(extra, ", ")+".\n", "")
	}
	add("\nYour own words show here, not in the world stream.", "")
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	d := c.Event([]string{c.actor.clientID()}, "command", "help", b.String(), nil)
	d.Message.Runs = runs
	c.out = append(c.out, d)
}

// baseVerbs are the commands every world understands.
var baseVerbs = []string{"look", "go", "examine", "x", "open", "use", "take", "drop", "inventory", "i", "map", "help", "start",
	"north", "south", "east", "west", "up", "down", "n", "s", "e", "w"}

// socialVerbs talk to people; say and shout are followed by the player's own words.
var socialVerbs = []string{"talk", "ask", "charm", "press", "show", "say", "shout"}

// VocabPane is what the player can type now: the command words, with this
// world's own, and the names of the exits, things and people in reach.
func (s *State) VocabPane(id string) *protocol.VocabPane {
	self := playerID(id)
	here := s.parent(self)
	if _, ok := s.rooms[here]; !ok {
		return nil
	}
	pane := &protocol.VocabPane{Type: "vocab", Verbs: map[string]string{}, Targets: map[string]string{}, Speech: []string{"say", "shout"}}
	for _, v := range baseVerbs {
		pane.Verbs[v] = "verb"
	}
	for v := range s.verbs {
		pane.Verbs[v] = "verb"
	}
	for _, v := range socialVerbs {
		pane.Verbs[v] = "verb.social"
	}
	if s.ending != "" {
		pane.Verbs["leave"] = "verb"
	}
	for dir := range s.exits(here) {
		pane.Targets[dir] = "exit"
	}
	name := func(e entity, style string) {
		for _, n := range s.words(e) {
			pane.Targets[n] = style
		}
	}
	for e := range s.at(here, s.quiet) {
		name(e, s.itemStyle(e))
	}
	for e := range s.at(self, s.quiet) {
		name(e, s.itemStyle(e))
	}
	for e := range s.at(here, s.speakers) {
		name(e, "name.npc")
	}
	for e := range s.at(here, s.party) {
		if e != self {
			pane.Targets[s.players[e].name] = "name.player"
		}
	}
	return pane
}

func (s *State) itemStyle(e entity) string {
	if len(s.actions[e]) > 0 {
		return "item.usable"
	}
	return "item"
}

// Notice is the line a player gets on creating or joining a game: the
// world, the code to share and who starts it. Sharing tells the host to
// type share for an online code instead of handing out this game's own.
func (s *State) Notice(id string, created, sharing bool) string {
	if s.play != nil {
		return s.coreNotice(id, created, sharing)
	}
	e := playerID(id)
	var who string
	switch {
	case s.started:
		who = "The game is under way."
	case s.manifest.AnyoneCanStart:
		who = "Anyone types start to begin."
	case e == s.host:
		who = "Type start when everyone's in."
	default:
		who = "The host types start to begin."
	}
	world := s.world.Name
	if world == "" {
		world = "the game"
	}
	switch {
	case created && sharing:
		return fmt.Sprintf("You're waiting to begin %s. Type share to get a code friends can join with over the internet, before you start: nobody new can join once the game is under way. %s", world, who)
	case created:
		return fmt.Sprintf("You're waiting to begin %s. Game code %s: share it so friends can join. %s", world, s.Code, who)
	default:
		return fmt.Sprintf("You joined %s. %s", world, who)
	}
}
