package playtest

import (
	"fmt"
	"hotel-bellweather/tests/playtest/playtestpb"
	"strings"
)

var experienceText = map[playtestpb.Experience]string{
	playtestpb.Experience_EXPERIENCE_NONE:    "You have never played a text adventure. You don't know their conventions; act on instinct and type what feels natural.",
	playtestpb.Experience_EXPERIENCE_SOME:    "You've played a couple of text adventures, years ago.",
	playtestpb.Experience_EXPERIENCE_VETERAN: "You've played a lot of text adventures and know the usual commands.",
}

// systemPrompt is the same for every turn of a bot, so it caches.
func systemPrompt(brief string, p *playtestpb.Persona, name string, host bool, others []string) string {
	var b strings.Builder
	b.WriteString("You are playing a game as a real person would. Stay in character as the player, not as an assistant.\n\n")
	b.WriteString("## The game\n")
	b.WriteString(strings.TrimSpace(brief))
	b.WriteString("\n\n## You\n")
	fmt.Fprintf(&b, "Your name in the game is %s.\n", name)
	b.WriteString(strings.TrimSpace(p.About))
	b.WriteString("\n")
	if t := experienceText[p.Experience]; t != "" {
		b.WriteString(t + "\n")
	}
	switch {
	case p.Talkativeness >= 0.66:
		b.WriteString("You like to talk with the people you play with.\n")
	case p.Talkativeness <= 0.33:
		b.WriteString("You don't say much to other players unless you need to.\n")
	}
	if len(others) == 0 {
		b.WriteString("You are playing alone.\n")
	} else {
		fmt.Fprintf(&b, "You are playing with %s. You only know what you see and hear in the game.\n", strings.Join(others, ", "))
	}
	if host {
		b.WriteString("You started this game, so you are the driver. Everyone is already here. Type `start` to begin.\n")
	}
	b.WriteString(`
## How each turn works
Each turn you are shown what you just read in the game. Reply with your plan as a JSON object with these fields:
- commands: up to 5 commands to type, in order, exactly as you'd type them. An empty list means you wait.
- interrupt_on: things that should make you stop and look again before finishing the plan: speech (someone talks where you can hear), name (someone says your name), movement (someone arrives or leaves), npc (a character speaks), room (you see a room), action (someone does something), world (something changes around you), failure (a command fails).
- wait_seconds: when commands is empty, how long you'd wait for something to happen.
- goal: in a few words, what you're trying to do right now.
- want: in a few words, what you want out of the game at the moment.
- note_kind and note: only if something just felt confusing, broken, delightful or boring, say so in a sentence, the way a player would mutter it. Otherwise note_kind is "none" and note is empty.
- done: true only when you'd stop playing and walk away.
Play naturally. Don't try to be thorough for the sake of it.
`)
	return b.String()
}

// trimHistory keeps a bot's history under a token budget by dropping the
// oldest half at a time, so the cached prefix changes rarely.
func trimHistory(system string, history []Exchange, read string, maxTokens int64) []Exchange {
	size := func(h []Exchange) int64 {
		n := estimateTokens(system) + estimateTokens(read)
		for _, e := range h {
			n += estimateTokens(e.Read) + estimateTokens(e.Reply)
		}
		return n
	}
	for len(history) > 1 && size(history) > maxTokens {
		history = history[len(history)/2:]
	}
	return history
}
