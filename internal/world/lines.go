package world

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Topic dialogue (trial): an NPC whose dialogue file has lines answers by
// topic. Of the lines whose conditions hold, the most specific is said.

// Tone is how a player puts a topic to an NPC.
type Tone = worldpb.Tone

const (
	ToneAsk   = worldpb.Tone_TONE_ASK
	ToneCharm = worldpb.Tone_TONE_CHARM
	TonePress = worldpb.Tone_TONE_PRESS
	ToneShow  = worldpb.Tone_TONE_SHOW
)

// Line is one compiled line of topic dialogue.
type Line struct {
	// Index is the line's place in the file, which breaks ties.
	Index int
	On    worldpb.LineOn
	Topic string
	Text  string
	Again string
	// Overheard is what others in the room hear; empty means the line.
	Overheard       string
	AtLeast, AtMost *int32
	Flags, NotFlags []string
	Tones           []Tone
	Rapport         int32
	Sets            string
	// Score is how specific the line is: one per condition set.
	Score int
}

// Mentions are the {id} topic marks in line text.
var Mentions = regexp.MustCompile(`\{([a-z][a-z0-9_-]*)\}`)

// Holds reports whether the line's conditions hold.
func (l Line) Holds(tone Tone, rapport int, flags map[string]bool) bool {
	if l.AtLeast != nil && rapport < int(*l.AtLeast) || l.AtMost != nil && rapport > int(*l.AtMost) {
		return false
	}
	for _, f := range l.Flags {
		if !flags[f] {
			return false
		}
	}
	for _, f := range l.NotFlags {
		if flags[f] {
			return false
		}
	}
	return len(l.Tones) == 0 || slices.Contains(l.Tones, tone)
}

// HasLines reports whether the NPC uses topic dialogue.
func (n Speech) HasLines() bool { return n.dialogue != nil && len(n.dialogue.Lines) > 0 }

// Topics are the entities this NPC has lines about, in file order.
func (n Speech) Topics() []string {
	var out []string
	for _, l := range n.dialogue.Lines {
		if l.On == worldpb.LineOn_LINE_ON_UNSPECIFIED && !slices.Contains(out, l.Topic) {
			out = append(out, l.Topic)
		}
	}
	return out
}

// Pick chooses what the NPC says: a greeting when topic is "", else a line
// about the topic, else a line for anything. Of the lines that hold, the
// most specific wins; then the one heard least; then the first.
func (n Speech) Pick(topic string, tone Tone, rapport int, flags map[string]bool, heard func(index int) int) (Line, bool) {
	pick := func(on worldpb.LineOn, topic string) (Line, bool) {
		var best Line
		found := false
		for _, l := range n.dialogue.Lines {
			if l.On != on || l.Topic != topic || !l.Holds(tone, rapport, flags) {
				continue
			}
			if !found || l.Score > best.Score || l.Score == best.Score && heard(l.Index) < heard(best.Index) {
				best, found = l, true
			}
		}
		return best, found
	}
	if topic == "" {
		return pick(worldpb.LineOn_LINE_ON_GREETING, "")
	}
	if l, ok := pick(worldpb.LineOn_LINE_ON_UNSPECIFIED, topic); ok {
		return l, true
	}
	return pick(worldpb.LineOn_LINE_ON_ANYTHING, "")
}

// compileLines checks and compiles a dialogue file's lines. ids are every
// entity id; flags are the world's flags.
func compileLines(file string, in []*worldpb.Line, ids map[string]bool, flags map[string]bool) ([]Line, error) {
	out := make([]Line, 0, len(in))
	greeting, anything := false, false
	for i, l := range in {
		where := fmt.Sprintf("%s: line %d", file, i+1)
		line := Line{Index: i, On: l.GetOn(), Topic: l.GetTopic(), Text: text(l.GetText()), Again: text(l.GetAgain()), Overheard: text(l.GetOverheard()), Rapport: l.GetRapport(), Sets: l.GetSets()}
		switch line.On {
		case worldpb.LineOn_LINE_ON_UNSPECIFIED:
			if !ids[line.Topic] {
				return nil, fmt.Errorf("%s: topic %q is not an entity", where, line.Topic)
			}
		default:
			if line.Topic != "" {
				return nil, fmt.Errorf("%s: a %s line has no topic", where, strings.ToLower(strings.TrimPrefix(line.On.String(), "LINE_ON_")))
			}
		}
		if strings.TrimSpace(line.Text) == "" {
			return nil, fmt.Errorf("%s: needs text", where)
		}
		for _, t := range []string{line.Text, line.Again, line.Overheard} {
			for _, m := range Mentions.FindAllStringSubmatch(t, -1) {
				if !ids[m[1]] && m[1] != "asker" {
					return nil, fmt.Errorf("%s: {%s} is not an entity", where, m[1])
				}
			}
		}
		w := l.GetWhen()
		if w != nil && w.RapportAtLeast != nil {
			v := w.GetRapportAtLeast()
			line.AtLeast, line.Score = &v, line.Score+1
		}
		if w != nil && w.RapportAtMost != nil {
			v := w.GetRapportAtMost()
			line.AtMost, line.Score = &v, line.Score+1
		}
		line.Flags, line.NotFlags, line.Tones = w.GetFlags(), w.GetNotFlags(), w.GetTones()
		for _, f := range slices.Concat(line.Flags, line.NotFlags, []string{line.Sets}) {
			if f != "" && !flags[f] {
				return nil, fmt.Errorf("%s: unknown flag %q", where, f)
			}
		}
		if slices.Contains(line.Tones, worldpb.Tone_TONE_UNSPECIFIED) {
			return nil, fmt.Errorf("%s: tones must name a tone", where)
		}
		line.Score += len(line.Flags) + len(line.NotFlags)
		if len(line.Tones) > 0 {
			line.Score++
		}
		if line.Score == 0 && line.On == worldpb.LineOn_LINE_ON_GREETING {
			greeting = true
		}
		if line.Score == 0 && line.On == worldpb.LineOn_LINE_ON_ANYTHING {
			anything = true
		}
		out = append(out, line)
	}
	if !greeting || !anything {
		return nil, fmt.Errorf("%s: topic dialogue needs a greeting line and an anything line with no conditions, so the NPC always has something to say", file)
	}
	return out, nil
}
