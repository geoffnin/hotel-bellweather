package game

import (
	"hotel-bellweather/internal/world"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// roomMemory is what a player saw of a room when they were last in it.
type roomMemory struct {
	additions []string
	items     []entity
	exits     []string
}

func (s *State) remember(room entity) roomMemory {
	m := roomMemory{additions: s.additions(room), exits: world.Keys(s.exits(room)), items: s.loose(room)}
	return m
}

func (s *State) additions(room entity) []string {
	var out []string
	for _, a := range s.descriptions[room].Additions {
		if (a.When == "" || s.Flags[a.When]) && s.matches(a.Conditions) {
			out = append(out, a.Text)
		}
	}
	return out
}

func (s *State) exitsLine(room entity) string {
	exits := s.exits(room)
	dirs := world.Keys(exits)
	if len(dirs) == 0 {
		return "Exits: none."
	}
	for i, d := range dirs {
		if !s.passable(exits[d]) {
			dirs[i] = d + " (locked)"
		}
	}
	return "Exits: " + strings.Join(dirs, ", ") + "."
}

// present lists who else is in the room, one sentence each: NPCs, then the
// other players in seat order.
func (s *State) present(viewer, room entity) []string {
	var out []string
	for e := range s.at(room, s.speakers) {
		out = append(out, capitalize(s.name(e))+" is here.")
	}
	for e := range s.at(room, s.party) {
		if e != viewer {
			out = append(out, s.players[e].name+" is here.")
		}
	}
	return out
}

// loose lists the items in a room that aren't scenery.
func (s *State) loose(room entity) []entity {
	var out []entity
	for e := range s.at(room, s.quiet) {
		if !s.scenery[e] {
			out = append(out, e)
		}
	}
	return out
}

func (s *State) itemNames(room entity, items []entity) []string {
	var names []string
	for _, e := range items {
		names = append(names, s.name(e))
	}
	return names
}

// lookText is the whole room, as on a first visit or a look: its name,
// description and additions, what is in it, who is there, and the exits.
func (s *State) lookText(viewer, room entity) string {
	lines := append([]string{s.names[room], s.descriptions[room].Text}, s.additions(room)...)
	if names := s.itemNames(room, s.loose(room)); len(names) > 0 {
		lines = append(lines, "You see: "+strings.Join(names, ", ")+".")
	}
	lines = append(lines, s.present(viewer, room)...)
	return strings.Join(append(lines, s.exitsLine(room)), "\n")
}

// briefText is a room you've been in before: its name and summary, what
// changed since you were last there, who is there, and the exits.
func (s *State) briefText(viewer, room entity, was roomMemory) string {
	lines := []string{s.names[room]}
	current := s.additions(room)
	if slices.ContainsFunc(was.additions, func(a string) bool { return !slices.Contains(current, a) }) {
		// Something you saw here has stopped being true: describe the room
		// as it is now, since there is no line that takes an addition back.
		lines = append(lines, s.descriptions[room].Text)
		lines = append(lines, current...)
	} else {
		if summary := s.descriptions[room].Summary; summary != "" {
			lines = append(lines, summary)
		}
		for _, a := range current {
			if !slices.Contains(was.additions, a) {
				lines = append(lines, a)
			}
		}
	}
	now := s.remember(room)
	var added, gone []entity
	for _, e := range now.items {
		if !slices.Contains(was.items, e) {
			added = append(added, e)
		}
	}
	for _, e := range was.items {
		if !slices.Contains(now.items, e) {
			gone = append(gone, e)
		}
	}
	if names := s.itemNames(room, added); len(names) > 0 {
		lines = append(lines, "New here: "+strings.Join(names, ", ")+".")
	}
	if names := s.itemNames(room, gone); len(names) > 0 {
		lines = append(lines, "Gone: "+strings.Join(names, ", ")+".")
	}
	var opened []string
	for _, d := range now.exits {
		if !slices.Contains(was.exits, d) {
			opened = append(opened, d)
		}
	}
	if len(opened) > 0 {
		lines = append(lines, "New way: "+strings.Join(opened, ", ")+".")
	}
	lines = append(lines, s.present(viewer, room)...)
	return strings.Join(append(lines, s.exitsLine(room)), "\n")
}

// enter moves a player into a room. The command stream gets the room: all
// of it on a first visit, and only its name, what changed and who is there
// on a return. The world stream gets a short note of arriving: the room's
// name and who is there.
func (s *State) enter(e, room entity, kind string) []Delivery {
	was, been := s.seen[e][room]
	if err := s.move(e, room); err != nil {
		return nil
	}
	text := s.lookText(e, room)
	if been && !s.manifest.FullDescriptions {
		text = s.briefText(e, room, was)
	}
	out := []Delivery{s.Event([]string{e.clientID()}, "command", kind, text, map[string]any{"room": room.clientID(), "first": !been})}
	out = append(out, s.Event([]string{e.clientID()}, "world", "room",
		strings.Join(append([]string{s.names[room]}, s.present(e, room)...), "\n"), map[string]any{"room": room.clientID(), "short": true}))
	s.see(e, room)
	return out
}

// see records the room as the player sees it now.
func (s *State) see(e, room entity) {
	if s.seen[e] == nil {
		s.seen[e] = map[entity]roomMemory{}
	}
	s.seen[e][room] = s.remember(room)
}

func capitalize(name string) string {
	r, size := utf8.DecodeRuneInString(name)
	if size == 0 {
		return name
	}
	return string(unicode.ToUpper(r)) + name[size:]
}
