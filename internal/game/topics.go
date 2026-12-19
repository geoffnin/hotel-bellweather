package game

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
)

// Topic dialogue (trial): players ask, charm or press an NPC about a topic,
// or show it a thing, and the NPC says its most specific line that holds.
// The party has a rapport with each NPC, learns topics from what NPCs say,
// and NPCs remember which lines the party has heard.

// lineKey is one line of one NPC.
type lineKey struct {
	npc   entity
	index int
}

// noTopic is what a player asks about when they name nothing the NPC can
// take up: it gets a line for anything.
const noTopic entity = "?"

// tones maps verbs to tones.
var tones = map[string]world.Tone{"ask": world.ToneAsk, "talk": world.ToneAsk, "charm": world.ToneCharm, "press": world.TonePress, "show": world.ToneShow}

// knows reports whether the party can bring a topic up: it heard an NPC
// mention it, it is in reach, or it is a room the player has been in.
func (c *command) knows(e entity) bool {
	return c.topics[e] || c.inReach(e) || slices.Contains(c.visited[c.actor], e)
}

// topicIn finds the topic a player means: the named entity the party
// knows, or this NPC has lines about, that hearTopic picks. ok is false
// when nothing known is named.
func (c *command) topicIn(npc entity, phrase string) (entity, bool) {
	// The party can bring up what it knows, and can always guess at what
	// this NPC has lines about.
	own := map[entity]bool{}
	if sp, ok := c.speech[npc].dialogue.(world.Speech); ok {
		for _, id := range sp.Topics() {
			own[entity(id)] = true
		}
	}
	h := c.hearTopic(npc, phrase, func(e entity) bool { return c.knows(e) || own[e] })
	return h.topic, h.Rule != ""
}

// Heard is how a phrase was taken as a topic, for the editor to show.
type Heard struct {
	// Phrase is the player's words as matched: lowercase, without
	// punctuation at the ends, a leading "about" or an article.
	Phrase string `json:"phrase"`
	// Topic is the entity taken up, by id, or "" when nothing was.
	Topic string `json:"topic"`
	// Rule says why: "id", "name", "name end" (the phrase is the end of a
	// name), "in phrase" (a name or a name's last word inside the phrase),
	// "about you" (the NPC itself), or "" for nothing.
	Rule string `json:"rule"`
	// Word is the name or alias that matched.
	Word  string `json:"word"`
	topic entity
}

// hearTopic finds the topic in a phrase among the entities can allows:
// the one whose id or name is the whole phrase (id first, then a name,
// then the end of a name), or failing that the longest name found inside
// it ("where's the key?"), a name's last word counting too, or failing
// that the NPC when asked "who are you".
func (c *command) hearTopic(npc entity, phrase string, can func(entity) bool) Heard {
	t := strings.Join(strings.Fields(bare(strings.ToLower(strings.Trim(phrase, " ?!.")))), " ")
	t = bare(strings.TrimSpace(strings.TrimPrefix(t+" ", "about ")))
	h := Heard{Phrase: t}
	if t == "" {
		return h
	}
	found := func(e entity, rule, word string) Heard {
		h.topic, h.Topic, h.Rule, h.Word = e, e.clientID(), rule, word
		return h
	}
	// Sorted, so ties go the same way every time.
	ids := slices.Sorted(maps.Keys(c.names))
	best, rank := entity(""), 0
	for _, e := range ids {
		if !can(e) {
			continue
		}
		if r := c.nameRank(e, t); r > rank {
			best, rank = e, r
		}
	}
	if rank > 0 {
		word := t
		if rank == 1 {
			for _, n := range c.words(best) {
				if strings.HasSuffix(n, " "+t) {
					word = n
					break
				}
			}
		}
		return found(best, []string{"", "name end", "name", "id"}[rank], word)
	}
	padded, length, word := " "+t+" ", 0, ""
	for _, e := range ids {
		if !can(e) {
			continue
		}
		for _, w := range c.words(e) {
			// A name's last word counts too: "the key" for "brass key".
			names := []string{w}
			if f := strings.Fields(w); len(f) > 1 && len(f[len(f)-1]) > 2 {
				names = append(names, f[len(f)-1])
			}
			for _, n := range names {
				if len(n) > length && strings.Contains(padded, " "+n+" ") {
					best, length, word = e, len(n), n
				}
			}
		}
	}
	if length > 0 {
		return found(best, "in phrase", word)
	}
	// "Who are you?" is about the NPC, when nothing else is named.
	for _, about := range []string{"who are you", "your name", "yourself"} {
		if t == "you" || strings.Contains(padded, " "+about+" ") {
			return found(npc, "about you", about)
		}
	}
	return h
}

// HearTopic shows how an NPC takes a player's phrase, for the editor: the
// topic among those known allows, and the topic it would be if the party
// knew everything, when that differs.
func (d *Definitions) HearTopic(npc, phrase string, known func(id string) bool) (heard, unknown Heard, err error) {
	e, ok := d.authored[npc]
	if !ok {
		return Heard{}, Heard{}, fmt.Errorf("no entity %q", npc)
	}
	s, err := d.New("hear", "hear", "Hear", 0)
	if err != nil {
		return Heard{}, Heard{}, err
	}
	c := &command{State: s}
	heard = c.hearTopic(e, phrase, func(x entity) bool { return known(x.clientID()) })
	if all := c.hearTopic(e, phrase, func(entity) bool { return true }); all.Topic != heard.Topic {
		unknown = all
	}
	return heard, unknown, nil
}

// speakLine says what an NPC with topic dialogue says to the actor about a
// topic ("" for a greeting) in a tone.
func (c *command) speakLine(npc entity, n speech, topic entity, tone world.Tone) world.Line {
	sp := n.dialogue.(world.Speech)
	l, ok := sp.Pick(string(topic), tone, c.rapport[npc], c.Flags, func(i int) int { return c.heard[lineKey{npc, i}] })
	if !ok {
		return l
	}
	// The NPC speaks under the name they had when they began.
	speaker := capitalize(c.name(npc))
	key := lineKey{npc, l.Index}
	text := l.Text
	if c.heard[key] > 0 && l.Again != "" {
		text = l.Again
	}
	before := c.rapport[npc]
	// Rapport moves the first time the party hears a line, so the same
	// compliment can't be repeated for more.
	if c.heard[key] == 0 {
		c.rapport[npc] += int(l.Rapport)
	}
	c.heard[key]++
	if l.Sets != "" {
		c.Flags[l.Sets] = true
	}
	runs, learned := c.topicRuns("", quoted(text))
	data := map[string]any{"npc": npc.clientID(), "rapport": c.rapport[npc], "line": l.Index}
	if topic != "" && topic != noTopic {
		data["topic"] = topic.clientID()
	}
	if len(learned) > 0 {
		data["topics"] = learned
	}
	m := c.Event([]string{c.actor.clientID()}, "command", "dialogue", plain(runs), data)
	m.Message.Runs = runs
	c.out = append(c.out, m)
	var notes []string
	if d := c.rapport[npc] - before; d != 0 {
		word := "warms to you"
		if d < 0 {
			word = "cools toward you"
		}
		notes = append(notes, speaker+" "+word+".")
	}
	if len(learned) > 0 {
		names := make([]string, len(learned))
		for i, id := range learned {
			names[i] = c.topicName(entity(id))
		}
		notes = append(notes, "New topic: "+strings.Join(names, ", ")+".")
	}
	if len(notes) > 0 {
		c.direct("topics", strings.Join(notes, " "), map[string]any{"topics": learned})
	}
	overheard := l.Overheard
	if overheard == "" && n.publicReplies {
		overheard = text
	}
	if overheard != "" {
		overheard = strings.ReplaceAll(overheard, "{asker}", c.players[c.actor].name)
		heard, _ := c.topicRuns("", overheard)
		if l.Overheard == "" {
			heard, _ = c.topicRuns("", saidBy(speaker, overheard))
		}
		c.observe(c.parent(c.actor), "dialogue", plain(heard))
	}
	return l
}

// quoted is a reply as the asker reads it: the NPC's words in quotes, no
// name, since the asker knows who answered. Text that already has quotes is
// narration around speech, such as `The clerk glances at the door. "Not
// here."`, and shows as written.
func quoted(text string) string {
	if strings.ContainsAny(text, "\"“") {
		return text
	}
	return "\"" + text + "\""
}

// saidBy is a reply as others in the room read it: who said it, then the
// words in quotes, or the narration as written.
func saidBy(speaker, text string) string {
	if strings.ContainsAny(text, "\"“") {
		return text
	}
	return speaker + " says, \"" + text + "\""
}

// topicRuns turns line text into runs, each {id} as its entity's name in
// the topic style, and learns those topics for the party. learned lists
// the ones new to the party.
func (c *command) topicRuns(prefix, text string) ([]protocol.Run, []string) {
	runs := []protocol.Run{}
	if prefix != "" {
		runs = append(runs, protocol.Run{Text: prefix})
	}
	var learned []string
	at := 0
	for _, m := range world.Mentions.FindAllStringSubmatchIndex(text, -1) {
		if m[0] > at {
			runs = append(runs, protocol.Run{Text: text[at:m[0]]})
		}
		e := entity(text[m[2]:m[3]])
		runs = append(runs, protocol.Run{Text: c.topicName(e), Style: "topic"})
		if !c.topics[e] {
			c.topics[e] = true
			learned = append(learned, e.clientID())
		}
		at = m[1]
	}
	if at < len(text) {
		runs = append(runs, protocol.Run{Text: text[at:]})
	}
	return runs, learned
}

// topicName is an entity's name as it reads mid-sentence: a place whose
// name is a title, like "Lounge", reads "lounge"; "The Penny Cinema" keeps
// its capitals.
func (c *command) topicName(e entity) string {
	name := c.name(e)
	if _, room := c.rooms[e]; !room && !c.zones[string(e)] {
		return name
	}
	words := strings.Fields(name)
	for _, w := range words[min(1, len(words)):] {
		if w != strings.ToLower(w) {
			return name
		}
	}
	return strings.ToLower(name[:1]) + name[1:]
}

func plain(runs []protocol.Run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// show puts a carried thing to an NPC: "show key to clerk".
func (c *command) show(target string) error {
	thing, who, ok := strings.Cut(target, " to ")
	if !ok {
		return protocol.Fail("MISSING_ARGUMENT", "Show what to whom? show <thing> to <person>")
	}
	npc := c.npcHere(strings.TrimSpace(who))
	if npc == "" {
		return protocol.Fail("NO_NPC", "That person is not here.")
	}
	e, found := c.resolve(thing)
	if !found || c.parent(e) != c.actor {
		return protocol.Fail("NOT_CARRIED", "You aren't carrying that.")
	}
	n := c.speech[npc]
	if sp, ok := n.dialogue.(world.Speech); !ok || !sp.HasLines() {
		return protocol.Fail("NO_TOPICS", capitalize(c.name(npc))+" isn't interested.")
	}
	_ = c.speakLine(npc, n, e, world.ToneShow)
	return nil
}

// startsWithNPC reports whether the first words of target name an NPC in
// reach, as in "press clerk about key".
func (c *command) startsWithNPC(target string) bool {
	parts := strings.Fields(target)
	for n := min(len(parts), 4); n > 0; n-- {
		if c.npcHere(strings.Join(parts[:n], " ")) != "" {
			return true
		}
	}
	return false
}
