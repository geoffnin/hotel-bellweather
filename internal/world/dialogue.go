package world

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/world/worldpb"
)

type dialogueTopic struct {
	Reply       string
	VariantFlag string
	Variant     string
}

type npcDialogue struct {
	Greeting string
	Fallback string
	Topics   map[string]dialogueTopic
	matcher  *dialogue.Matcher
}

func (w *World) loadDialogue(read func(string, proto.Message) error, flags map[string]bool) error {
	for _, id := range Keys(w.NPCs) {
		npc := w.NPCs[id]
		file := &worldpb.Dialogue{}
		if err := read(npc.Dialogue, file); err != nil {
			return fmt.Errorf("npc %s: %w", id, err)
		}
		bundle, err := compileNPCDialogue(npc.Dialogue, file, flags)
		if err != nil {
			return fmt.Errorf("npc %s: %w", id, err)
		}
		npc.dialogue = bundle
		w.NPCs[id] = npc
	}
	return nil
}

// scriptLine finds the line number in a matcher error.
var scriptLine = regexp.MustCompile(`^line (\d+): `)

func compileNPCDialogue(file string, in *worldpb.Dialogue, flags map[string]bool) (*npcDialogue, error) {
	bundle := &npcDialogue{Greeting: text(in.GetGreeting()), Fallback: text(in.GetFallback()), Topics: map[string]dialogueTopic{}}
	if strings.TrimSpace(bundle.Greeting) == "" || strings.TrimSpace(bundle.Fallback) == "" || len(in.GetQuestions()) == 0 {
		return nil, fmt.Errorf("%s: expected a greeting, fallback, and at least one question", file)
	}
	// The matcher reads RiveScript, so each phrasing becomes one trigger.
	// sources maps each generated line back to the phrasing it came from.
	script := []string{"! version = 2.0"}
	sources := map[int]string{}
	addRule := func(where, phrasing, route string) {
		sources[len(script)+1] = fmt.Sprintf("%s phrasing %q", where, phrasing)
		script = append(script, "+ "+phrasing, "- "+route)
		sources[len(script)] = sources[len(script)-1]
	}
	for _, q := range in.GetQuestions() {
		id := q.GetId()
		if _, dup := bundle.Topics[id]; dup {
			return nil, fmt.Errorf("%s: duplicate question %q", file, id)
		}
		if !identifier.MatchString(id) || strings.TrimSpace(text(q.GetReply())) == "" || len(q.GetPhrasings()) == 0 {
			return nil, fmt.Errorf("%s: question %q needs a valid id, a reply, and at least one phrasing", file, id)
		}
		topic := dialogueTopic{Reply: text(q.GetReply())}
		if v := q.GetVariant(); v != nil {
			if !flags[v.GetWhenFlag()] {
				return nil, fmt.Errorf("%s: question %s uses unknown flag %q", file, id, v.GetWhenFlag())
			}
			if strings.TrimSpace(text(v.GetReply())) == "" {
				return nil, fmt.Errorf("%s: question %s has an empty variant reply", file, id)
			}
			topic.VariantFlag, topic.Variant = v.GetWhenFlag(), text(v.GetReply())
		}
		bundle.Topics[id] = topic
		for _, p := range q.GetPhrasings() {
			if strings.ContainsAny(text(p), "\r\n") {
				return nil, fmt.Errorf("%s: question %s has a phrasing with a line break", file, id)
			}
			addRule("question "+id, text(p), "topic:"+id)
		}
	}
	for i, c := range in.GetClarifications() {
		if len(c.GetPhrasings()) == 0 || len(c.GetQuestions()) < 2 {
			return nil, fmt.Errorf("%s: clarification %d needs at least one phrasing and two questions", file, i+1)
		}
		for _, q := range c.GetQuestions() {
			if _, ok := bundle.Topics[q]; !ok {
				return nil, fmt.Errorf("%s: clarification %d names unknown question %q", file, i+1, q)
			}
		}
		for _, p := range c.GetPhrasings() {
			if strings.ContainsAny(text(p), "\r\n") {
				return nil, fmt.Errorf("%s: clarification %d has a phrasing with a line break", file, i+1)
			}
			addRule("clarification "+strconv.Itoa(i+1), text(p), "clarify:"+strings.Join(c.GetQuestions(), ","))
		}
	}
	matcher, err := dialogue.Compile(strings.Join(script, "\n")+"\n", Keys(bundle.Topics))
	if err != nil {
		if m := scriptLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ := strconv.Atoi(m[1])
			return nil, fmt.Errorf("%s: %s: %s", file, sources[line], strings.TrimPrefix(err.Error(), m[0]))
		}
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	bundle.matcher = matcher
	return bundle, nil
}

// Hello returns the greeting. The second result is kept for callers that list
// topic IDs; scripted NPCs have none.
func (n NPC) Hello() (string, []string) {
	return n.dialogue.Greeting, nil
}

// Answer matches an authored phrasing and uses the authored fallback on a miss.
func (n NPC) Answer(question string, flags map[string]bool) (text string, topics []string, ok bool) {
	bundle := n.dialogue
	match := bundle.matcher.Match(question)
	if len(match.Choices) > 0 {
		return "Which did you want to ask about, " + strings.Join(match.Choices, " or ") + "?", nil, true
	}
	topic, found := bundle.Topics[match.Topic]
	if !found {
		return bundle.Fallback, nil, true
	}
	if topic.VariantFlag != "" && flags[topic.VariantFlag] {
		return topic.Variant, nil, true
	}
	return topic.Reply, nil, true
}
