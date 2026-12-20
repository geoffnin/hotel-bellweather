package game

import (
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"slices"
	"strings"
)

// inReach is whether the actor can reach e: in the same room, or carried.
func (c *command) inReach(e entity) bool {
	parent := c.parent(e)
	return parent == c.actor || parent == c.parent(c.actor)
}

// words are the words that refer to an entity: its name now, the name it
// started with and its aliases, all lowercase and without a leading article.
func (s *State) words(e entity) []string {
	base, ok := s.names[e]
	if !ok {
		base = s.players[e].name
	}
	out := []string{}
	if base != "" {
		out = append(out, bare(strings.ToLower(base)))
	}
	if now := bare(strings.ToLower(s.name(e))); now != "" && !slices.Contains(out, now) {
		out = append(out, now)
	}
	for _, a := range s.naming[e].Aliases {
		out = append(out, bare(a))
	}
	return out
}

// nameRank reports how well target names e: 3 for its id, 2 for one of its
// names, 1 for the end of a name ("kit" for "first aid kit"), 0 for not at
// all.
func (s *State) nameRank(e entity, target string) int {
	names := s.words(e)
	if e.clientID() == target {
		return 3
	}
	if slices.Contains(names, target) {
		return 2
	}
	for _, n := range names {
		if strings.HasSuffix(n, " "+target) {
			return 1
		}
	}
	return 0
}

// resolve finds anything in reach that a player can name: an item here or
// carried, then an NPC, then a player here (yourself as "me"), then the room
// itself and its visible exits. Only visible exits are addressable, and a
// door's direction is a local alias for the same entity on either side. An
// id beats a whole name, which beats the end of a name; that order breaks
// ties. What a verb can do with it is up to its components.
func (c *command) resolve(target string) (entity, bool) {
	room := c.parent(c.actor)
	t := strings.Join(strings.Fields(bare(strings.ToLower(strings.TrimSpace(target)))), " ")
	if t == "me" || t == "myself" || t == "self" {
		return c.actor, true
	}
	var candidates []entity
	for _, e := range c.quiet {
		if c.inReach(e) {
			candidates = append(candidates, e)
		}
	}
	for _, e := range c.speakers {
		if c.inReach(e) {
			candidates = append(candidates, e)
		}
	}
	candidates = append(candidates, slices.Collect(c.at(room, c.party))...)
	candidates = append(candidates, room)
	exits := c.exits(room)
	doors := map[entity]bool{}
	for _, dir := range world.Keys(exits) {
		e := entity(exits[dir].ID)
		candidates = append(candidates, e)
		if t == dir {
			doors[e] = true
		}
	}
	for _, want := range []int{3, 2, 1} {
		for _, e := range candidates {
			if c.nameRank(e, t) == want || (want == 2 && doors[e]) {
				return e, true
			}
		}
	}
	return entity(""), false
}

// name is what players call an entity now: its introduced name once that
// flag is set.
func (s *State) name(e entity) string {
	if name, ok := s.renamed[e]; ok {
		return name
	}
	if i := s.naming[e].Introduction; i != nil && s.Flags[i.When] {
		return i.Name
	}
	if name, ok := s.names[e]; ok {
		return name
	}
	return s.players[e].name
}

// detail finds a detail of the room's description by one of its names.
func (s *State) detail(room entity, target string) (world.Detail, bool) {
	t := strings.Join(strings.Fields(bare(strings.ToLower(target))), " ")
	for _, d := range s.descriptions[room].Details {
		if slices.Contains(d.Names, t) {
			return d, true
		}
	}
	return world.Detail{}, false
}

// splitTool splits "panel with key" or "key on panel" into the thing and
// what it's used with. Without one, tool is empty.
func splitTool(target string) (thing, tool string) {
	for _, sep := range []string{" with ", " on ", " in "} {
		if a, b, ok := strings.Cut(target, sep); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(b) != "" {
			return strings.TrimSpace(a), strings.TrimSpace(b)
		}
	}
	return target, ""
}

// unlocks finds the thing in reach that needs item to work: using a key is
// using it on the lock it fits, when that lock is here.
func (c *command) unlocks(verb string, item entity) (entity, bool) {
	var candidates []entity
	candidates = append(candidates, c.quiet...)
	candidates = append(candidates, c.speakers...)
	room := c.parent(c.actor)
	candidates = append(candidates, room)
	exits := c.exits(room)
	for _, dir := range world.Keys(exits) {
		candidates = append(candidates, entity(exits[dir].ID))
	}
	for _, e := range candidates {
		if e == item || (e != room && !c.isExit(e) && !c.inReach(e)) {
			continue
		}
		if a, ok := c.actions[e][verb]; ok && a.RequiresItem != "" && c.authored[a.RequiresItem] == item {
			return e, true
		}
	}
	return entity(""), false
}

func (c *command) interact(verb, target string) error {
	e := c.parent(c.actor)
	if _, whole := c.resolve(target); !whole && verb != "take" && verb != "drop" {
		if thing, tool := splitTool(target); tool != "" {
			// "use panel with key" and "use key on panel" are the same: the
			// one with the action is the target, as long as both are here.
			a, okA := c.resolve(thing)
			b, okB := c.resolve(tool)
			if !okA || !okB {
				return protocol.Fail("NO_ITEM", "You cannot see that here.")
			}
			if _, has := c.actions[a][verb]; !has {
				if _, has := c.actions[b][verb]; has {
					a = b
				}
			}
			return c.act(verb, a)
		}
	}
	if target == "" {
		if _, ok := c.actions[e][verb]; !ok {
			return protocol.Fail("MISSING_ARGUMENT", "Name a target.")
		}
	} else {
		var ok bool
		e, ok = c.resolve(target)
		if !ok {
			if _, fixed := c.detail(c.parent(c.actor), target); fixed && verb == "take" {
				return protocol.Fail("FIXED_ITEM", "You can't carry that.")
			}
			return protocol.Fail("NO_ITEM", "You cannot see that here.")
		}
	}
	if verb == "take" || verb == "drop" {
		return c.transfer(verb, e)
	}
	return c.act(verb, e)
}

// act runs e's action for verb. A thing with no action of its own, such as
// a key, works the thing here that needs it.
func (c *command) act(verb string, e entity) error {
	if _, ok := c.actions[e][verb]; !ok {
		if lock, ok := c.unlocks(verb, e); ok {
			e = lock
		}
	}
	action, ok := c.actions[e][verb]
	if _, button := c.buttons[e]; !ok && button && verb == "use" {
		return c.pressButton(e)
	}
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
	c.schedule(c.actor, action.Later)
	if send := action.Send; send != nil {
		c.out = append(c.out, c.raise(e, c.actor, send, nil)...)
	}
	if action.Flag == world.WonFlag || action.Flag == world.LostFlag {
		c.ending = c.players[c.actor].name + " " + action.Observation
		c.won = action.Flag == world.WonFlag
	}
	if effect := action.Effect; effect != nil {
		recipients := c.audience(entity(effect.Room), entity(""))
		c.out = append(c.out, c.Event(recipients, "world", "effect", effect.Text, nil))
	}
	return nil
}

// pressButton presses a button: the player and the room see it pressed,
// and whatever listens decides what happens.
func (c *command) pressButton(e entity) error {
	name := c.name(e)
	for _, a := range []string{"the ", "a ", "an "} {
		if len(name) > len(a) && strings.EqualFold(name[:len(a)], a) {
			name = strings.TrimSpace(name[len(a):])
			break
		}
	}
	c.direct("interaction", "You press the "+name+".", nil)
	c.observe(c.parent(c.actor), "interaction", c.players[c.actor].name+" presses the "+name+".")
	c.out = append(c.out, c.press(e, c.actor)...)
	return nil
}

func (c *command) transfer(verb string, e entity) error {
	// Only things with the Portable component can be carried: never a
	// player, yourself included.
	if !c.portable[e] {
		if e == c.actor {
			return protocol.Fail("FIXED_ITEM", "You can't carry yourself.")
		}
		if name := c.name(e); name != "" {
			return protocol.Fail("FIXED_ITEM", "You can't carry "+name+".")
		}
		return protocol.Fail("FIXED_ITEM", "You can't carry that.")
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
	name := c.name(e)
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
// here or carried, an NPC or player here, or a detail of the room. What it
// shows is the thing's Description; without one, only that it is there.
func (c *command) look(target string) error {
	room := c.parent(c.actor)
	target = strings.TrimSpace(strings.TrimPrefix(target+" ", "at "))
	if t := bare(target); t == "" || t == "room" || t == "here" || t == "around" {
		c.direct("examine", c.lookText(c.actor, room), map[string]string{"room": room.clientID()})
		c.see(c.actor, room)
		return nil
	}
	if e, ok := c.resolve(target); ok {
		switch {
		case e == room:
			c.direct("examine", c.lookText(c.actor, room), map[string]string{"room": room.clientID()})
			c.see(c.actor, room)
		case c.isExit(e):
			text := c.descriptions[e].Text
			if text == "" {
				return protocol.Fail("NO_ITEM", "You cannot see that here.")
			}
			c.direct("examine", text, nil)
		default:
			var data map[string]string
			if _, ok := c.speech[e]; ok {
				data = map[string]string{"npc": e.clientID()}
			}
			c.direct("examine", c.describeThing(e), data)
		}
		return nil
	}
	if d, ok := c.detail(room, target); ok {
		c.direct("examine", d.Text, nil)
		return nil
	}
	return protocol.Fail("NO_ITEM", "You cannot see that here.")
}

// describeThing is what a player sees looking at an item, NPC or player.
func (c *command) describeThing(e entity) string {
	if c.isThing(e) {
		d := c.descriptions[e]
		if d.Text == "" {
			return capitalize(c.name(e)) + " is here."
		}
		lines := []string{d.Text}
		for _, a := range d.Additions {
			if (a.When == "" || c.Flags[a.When]) && c.matches(a.Conditions) {
				lines = append(lines, a.Text)
			}
		}
		return strings.Join(lines, " ")
	}
	name := c.players[e].name
	if c.playerDescription != "" {
		return strings.ReplaceAll(c.playerDescription, "{name}", name)
	}
	if e == c.actor {
		return "You look yourself over. Still in one piece."
	}
	return name + " is here with you."
}

// isExit is whether e has the exit component.
func (s *State) isExit(e entity) bool {
	return s.doors[e]
}
