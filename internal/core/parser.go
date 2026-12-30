package core

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Command handles a line a player typed: it finds the verb and the entity
// in reach that the rest of the line names, and raises the verb's signal
// there with `by` the player. Replies go to the player's command stream.
func (g *Game) Command(player Entity, line string) {
	g.begin()
	g.command(player, line, 0)
	g.drain()
}

func (g *Game) command(player Entity, line string, depth int) {
	words := strings.Fields(line)
	if len(words) == 0 {
		return
	}
	say := func(s string) { g.append(player, "command", s, "", nil) }
	word := strings.ToLower(words[0])
	defs := g.reg.verbs[word]
	if len(defs) == 0 {
		say("You can't " + word + " here.")
		return
	}
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), words[0]))
	if v := defs[0]; v.GetMeans() != "" {
		if depth > 2 {
			return
		}
		g.command(player, strings.TrimSpace(v.GetMeans()+" "+rest), depth+1)
		return
	}
	// A word can be several verbs: one per component that answers it, and
	// one that takes the rest of the line as text. A thing in reach that
	// answers wins, and the text verb takes what no thing answers.
	var textVerb *verbDef
	var objects []*verbDef
	for _, v := range defs {
		if v.GetText() {
			textVerb = v
		} else {
			objects = append(objects, v)
		}
	}
	raiseText := func() {
		if rest == "" {
			say(capitalize(word) + " what?")
			return
		}
		if !g.Has(player, textVerb.component) {
			say("You can't " + word + ".")
			return
		}
		g.queue = append(g.queue, &Signal{Name: textVerb.GetSignal(), By: player, origin: player, From: player, Args: map[string]any{"text": rest}})
	}
	// "look at the clock", "knock at the door": a leading "at" names
	// nothing.
	phrase := object(strings.TrimPrefix(object(rest)+" ", "at "))
	if phrase == "" {
		// The first bare verb whose target has its component answers.
		bare := false
		for _, v := range objects {
			if v.GetBare() == "" {
				continue
			}
			bare = true
			from := text(g.resolve(v.GetBare(), map[string]any{"by": player}, 0))
			if g.Has(from, v.component) {
				g.queue = append(g.queue, &Signal{Name: v.GetSignal(), By: player, origin: player, From: from})
				return
			}
		}
		if bare {
			say("You can't " + word + " here.")
			return
		}
		if textVerb != nil {
			raiseText()
			return
		}
		say("What do you want to " + word + "?")
		return
	}
	// A phrase that is no whole name can be the end of one: "edric" for
	// Lord Edric, "corridor" for the long corridor.
	in := g.reach(player)
	match := g.named
	if !slices.ContainsFunc(in, func(e Entity) bool { return g.named(e, phrase) }) {
		match = g.namedEnd
	}
	var named, answer []Entity
	var verb []*verbDef
	for _, e := range in {
		if !match(e, phrase) {
			continue
		}
		named = append(named, e)
		for _, v := range objects {
			if g.Has(e, v.component) {
				answer, verb = append(answer, e), append(verb, v)
				break
			}
		}
	}
	// A thing and an exit can share a name, like the front doors and the
	// way out through them: the thing answers, and the exit only when
	// nothing else does.
	if len(answer) > 1 && slices.ContainsFunc(verb, func(v *verbDef) bool { return v.component != cExit }) {
		var a []Entity
		var vs []*verbDef
		for i, v := range verb {
			if v.component != cExit {
				a, vs = append(a, answer[i]), append(vs, v)
			}
		}
		answer, verb = a, vs
	}
	switch {
	case len(answer) == 0 && textVerb != nil:
		raiseText()
	case len(named) == 0:
		missing := "You don't see that here."
		for _, v := range objects {
			if v.GetMissing() != "" {
				missing = v.GetMissing()
				break
			}
		}
		say(missing)
	case len(answer) == 0:
		say("You can't " + word + " that.")
	case len(answer) > 1:
		names := make([]any, len(answer))
		for i, e := range answer {
			names[i] = g.nameOf(e)
		}
		say("Which do you mean: " + strings.Replace(text(names), " and ", " or ", 1) + "?")
	default:
		g.queue = append(g.queue, &Signal{Name: verb[0].GetSignal(), By: player, origin: player, From: answer[0]})
	}
}

// reach lists what a player's command can name: the room, what is placed
// in it, what is inside holders there that can be seen into, and what
// the player carries. Hidden entities are left out.
func (g *Game) reach(player Entity) []Entity {
	var out []Entity
	seen := map[Entity]bool{}
	var add func(e Entity)
	add = func(e Entity) {
		if seen[e] || g.Has(e, cHidden) {
			return
		}
		seen[e] = true
		if e != player {
			out = append(out, e)
		}
		if e == player || g.raw(e, cLocation, "seen_inside") == true {
			for _, c := range g.Contents(e) {
				add(c)
			}
		}
	}
	room := g.roomOf(player)
	if room != "" {
		seen[room] = true
		out = append(out, room)
		for _, c := range g.Contents(room) {
			add(c)
		}
	}
	add(player)
	return out
}

// named reports whether a phrase is one of an entity's names: its name or
// an alias, with or without a leading article.
func (g *Game) named(e Entity, phrase string) bool {
	names := []any{g.readField(e, cNames, "name", 0)}
	if l, ok := g.readField(e, cNames, "aliases", 0).([]any); ok {
		names = append(names, l...)
	}
	return slices.ContainsFunc(names, func(n any) bool {
		s := strings.ToLower(text(n))
		return s != "" && (s == phrase || object(s) == phrase)
	})
}

// namedEnd reports whether a phrase ends one of an entity's names, at a
// word: "edric" for "Lord Edric".
func (g *Game) namedEnd(e Entity, phrase string) bool {
	names := []any{g.readField(e, cNames, "name", 0)}
	if l, ok := g.readField(e, cNames, "aliases", 0).([]any); ok {
		names = append(names, l...)
	}
	return slices.ContainsFunc(names, func(n any) bool {
		return strings.HasSuffix(strings.ToLower(text(n)), " "+phrase)
	})
}

func (g *Game) nameOf(e Entity) string {
	if n := text(g.readField(e, cNames, "name", 0)); n != "" {
		return n
	}
	return e
}

// object is the phrase after a verb in lower case, without a leading
// article.
func object(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	for _, a := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(s, a) {
			return strings.TrimPrefix(s, a)
		}
	}
	return s
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}
