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
	exact := itemID(target)
	if _, ok := c.items[exact]; ok && visible(exact) {
		return exact, true
	}
	for _, e := range c.itemOrder {
		if visible(e) && strings.ToLower(c.items[e].name) == target {
			return e, true
		}
	}
	return entity{}, false
}

// resolveNPC finds an NPC in the actor's room by id, then by name.
func (c *command) resolveNPC(target string) (entity, bool) {
	room := c.parent(c.actor)
	if e := npcID(target); c.parent(e) == room {
		if _, ok := c.npcs[e]; ok {
			return e, true
		}
	}
	for _, e := range c.npcOrder {
		if c.parent(e) == room && strings.ToLower(c.npcs[e].name) == target {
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
	if !ok && verb == "examine" {
		if n, ok := c.resolveNPC(target); ok && c.npcs[n].description != "" {
			c.direct("examine", c.npcs[n].description, nil)
			return nil
		}
	}
	if !ok {
		return protocol.Fail("NO_ITEM", "You cannot see that item here.")
	}
	switch verb {
	case "examine":
		c.direct("examine", c.items[e].description, nil)
		return nil
	case "take", "drop":
		return c.transfer(verb, e)
	}
	action, ok := c.actions[e][verb]
	if !ok {
		return protocol.Fail("NO_ACTION", "You cannot "+verb+" that.")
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
