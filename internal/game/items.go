package game

import (
	"hotel-bellweather/internal/protocol"
	"strings"
)

// Resolve exact IDs before display names, preserving authored ID order on ties.
func (c *command) resolveItem(target string) (entity, bool) {
	room := c.parent(c.actor)
	visible := func(e entity) bool {
		parent := c.parent(e)
		return parent == room || parent == c.actor
	}
	target = bare(target)
	exact := itemID(target)
	if _, ok := c.items[exact]; ok && visible(exact) {
		return exact, true
	}
	for _, e := range c.itemOrder {
		if visible(e) && bare(strings.ToLower(c.items[e].name)) == target {
			return e, true
		}
	}
	// A short name works too: "kit" for "first aid kit".
	for _, e := range c.itemOrder {
		if visible(e) && strings.HasSuffix(strings.ToLower(c.items[e].name), " "+target) {
			return e, true
		}
	}
	return entity{}, false
}

func (c *command) interact(verb, target string) error {
	if target == "" {
		return protocol.Fail("MISSING_ARGUMENT", "Name an item.")
	}
	e, ok := c.resolveItem(target)
	if !ok {
		return protocol.Fail("NO_ITEM", "You cannot see that item here.")
	}
	switch verb {
	case "take", "drop":
		return c.transfer(verb, e)
	}
	action, ok := c.actions[e][verb]
	if !ok {
		return protocol.Fail("NO_ACTION", "You cannot "+verb+" that.")
	}
	if action.Undo != "" && c.Flags[action.Flag] {
		delete(c.Flags, action.Flag)
		c.direct("interaction", action.Undo, nil)
		c.observe(c.parent(c.actor), "interaction", c.players[c.actor].name+" "+action.UndoObservation)
		return nil
	}
	if action.Flag != "" && c.Flags[action.Flag] {
		c.direct("interaction", action.Repeat, nil)
		return nil
	}
	c.direct("interaction", action.Result, nil)
	c.observe(c.parent(c.actor), "interaction", c.players[c.actor].name+" "+action.Observation)
	if action.Flag != "" {
		c.Flags[action.Flag] = true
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
	if e, ok := c.resolveItem(target); ok {
		c.direct("examine", c.items[e].description, nil)
		return nil
	}
	t := bare(target)
	for e := range c.at(room, c.npcOrder) {
		n := c.npcs[e]
		if e.id == t || bare(strings.ToLower(n.name)) == t {
			text := n.description
			if text == "" {
				text = capitalize(n.name) + " is here."
			}
			c.direct("examine", text, map[string]string{"npc": e.id})
			return nil
		}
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
