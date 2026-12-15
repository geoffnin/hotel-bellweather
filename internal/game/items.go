package game

import (
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"strings"
)

func (c *command) inReach(e entity) bool {
	parent := c.parent(e)
	return parent == c.actor || parent == c.parent(c.actor)
}

// Only visible exits are addressable, including by ID. A door's direction
// is a local alias for the same entity on either side.
func (c *command) resolve(target string) (entity, bool) {
	room := c.parent(c.actor)
	t := bare(target)
	var exact, name, short entity
	match := func(e entity, label string) {
		label = bare(strings.ToLower(label))
		switch {
		case e.id == t && exact == (entity{}):
			exact = e
		case label == t && name == (entity{}):
			name = e
		case strings.HasSuffix(label, " "+t) && short == (entity{}):
			short = e
		}
	}
	for _, e := range c.itemOrder {
		if c.inReach(e) {
			match(e, c.items[e].name)
		}
	}
	for _, e := range c.npcOrder {
		if c.inReach(e) {
			match(e, c.npcs[e].name)
		}
	}
	match(room, c.rooms[room].Name)
	exits := c.exits(room)
	for _, dir := range world.Keys(exits) {
		e := exitID(exits[dir].ID)
		match(e, c.doors[e].Name)
		if name == (entity{}) && t == dir {
			name = e
		}
	}
	for _, e := range []entity{exact, name, short} {
		if e != (entity{}) {
			return e, true
		}
	}
	return entity{}, false
}

func (c *command) interact(verb, target string) error {
	e := c.parent(c.actor)
	if target == "" {
		if _, ok := c.actions[e][verb]; !ok {
			return protocol.Fail("MISSING_ARGUMENT", "Name a target.")
		}
	} else {
		var ok bool
		e, ok = c.resolve(target)
		if !ok {
			return protocol.Fail("NO_ITEM", "You cannot see that here.")
		}
	}
	if verb == "take" || verb == "drop" {
		return c.transfer(verb, e)
	}
	action, ok := c.actions[e][verb]
	if !ok {
		return protocol.Fail("NO_ACTION", "You cannot "+verb+" that.")
	}
	if !c.matches(action.Conditions) || (action.RequiresItem != "" && c.parent(c.authored[action.RequiresItem]) != c.actor) {
		if action.Blocked != "" {
			c.direct("interaction", action.Blocked, nil)
			return nil
		}
		return protocol.Fail("BLOCKED", "You cannot do that yet.")
	}
	key := property{e, action.State}
	active := action.Flag != "" && c.Flags[action.Flag] || action.State != "" && c.states[key]
	if active {
		if action.Undo == "" {
			c.direct("interaction", action.Repeat, nil)
			return nil
		}
		if action.Flag != "" {
			delete(c.Flags, action.Flag)
		}
		if action.State != "" {
			delete(c.states, key)
		}
		c.direct("interaction", action.Undo, nil)
		c.observe(c.parent(c.actor), "interaction", c.players[c.actor].name+" "+action.UndoObservation)
		return c.change(action.UndoChanges)
	}
	c.direct("interaction", action.Result, nil)
	c.observe(c.parent(c.actor), "interaction", c.players[c.actor].name+" "+action.Observation)
	if action.Flag != "" {
		c.Flags[action.Flag] = true
	}
	if action.State != "" {
		c.states[key] = true
	}
	if err := c.change(action.Changes); err != nil {
		return err
	}
	if effect := action.Effect; effect != nil {
		recipients := c.audience(roomID(effect.Room), entity{})
		c.out = append(c.out, c.Event(recipients, "world", "effect", effect.Text, nil))
	}
	return nil
}

func (c *command) transfer(verb string, e entity) error {
	if !c.portable[e] {
		return protocol.Fail("FIXED_ITEM", "That item cannot be carried.")
	}
	room := c.parent(c.actor)
	dest := room
	if verb == "take" {
		if c.parent(e) != room {
			return protocol.Fail("ALREADY_HELD", "You already carry that.")
		}
		dest = c.actor
	} else if c.parent(e) != c.actor {
		return protocol.Fail("NOT_HELD", "You are not carrying that.")
	}
	if err := c.move(e, dest); err != nil {
		return err
	}
	name := c.items[e].name
	if n, ok := c.npcs[e]; ok {
		name = n.name
	}
	c.direct("item", "You "+verb+" "+name+".", nil)
	c.observe(room, "interaction", c.players[c.actor].name+" "+verb+"s "+name+".")
	return nil
}

// bare drops a leading article, so "the clerk" and "clerk" name the same thing.
func bare(name string) string {
	for _, a := range []string{"the ", "a ", "an "} {
		if rest, ok := strings.CutPrefix(name, a); ok {
			return strings.TrimSpace(rest)
		}
	}
	return name
}

// look shows the room with no target, or else one thing in reach: an item
// here or carried, an NPC here, or another player here.
func (c *command) look(target string) error {
	room := c.parent(c.actor)
	target = strings.TrimSpace(strings.TrimPrefix(target+" ", "at "))
	if t := bare(target); t == "" || t == "room" || t == "here" || t == "around" {
		c.direct("examine", c.lookText(c.actor, room), map[string]string{"room": room.id})
		c.see(c.actor, room)
		return nil
	}
	t := bare(target)
	if e, ok := c.resolve(target); ok {
		switch e {
		case room:
			c.direct("examine", c.lookText(c.actor, room), map[string]string{"room": room.id})
			c.see(c.actor, room)
		case exitID(e.id):
			text := c.doors[e].Description
			if text == "" {
				return protocol.Fail("NO_ITEM", "You cannot see that here.")
			}
			c.direct("examine", text, nil)
		case npcID(e.id):
			n := c.npcs[e]
			text := n.description
			if text == "" {
				text = capitalize(n.name) + " is here."
			}
			c.direct("examine", text, map[string]string{"npc": e.id})
		default:
			c.direct("examine", c.items[e].description, nil)
		}
		return nil
	}
	for e := range c.at(room, c.seatOrder) {
		if name := strings.ToLower(c.players[e].name); name == strings.ToLower(target) || bare(name) == t {
			text := c.players[e].name + " is here with you."
			if e == c.actor {
				text = "You look yourself over. Still in one piece."
			}
			c.direct("examine", text, nil)
			return nil
		}
	}
	return protocol.Fail("NO_ITEM", "You cannot see that here.")
}
