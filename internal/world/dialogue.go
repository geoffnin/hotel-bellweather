package world

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"hotel-bellweather/internal/dialogue"
)

type dialogueVariant struct {
	WhenFlag string `json:"whenFlag"`
	Reply    string `json:"reply"`
}

type dialogueTopic struct {
	Reply   string           `json:"reply"`
	Variant *dialogueVariant `json:"variant,omitempty"`
}

type npcDialogue struct {
	Greeting string                   `json:"greeting"`
	Fallback string                   `json:"fallback"`
	Topics   map[string]dialogueTopic `json:"topics"`
	matcher  *dialogue.Matcher
}

// dialogueSource keeps the authored files in the world archive. Restored games
// compile these bytes and never load dialogue from the current world directory.
type dialogueSource struct {
	Script  []byte `json:"script"`
	Replies []byte `json:"replies"`
}

func (w *World) readDialogue(read func(string) ([]byte, error)) error {
	files := map[string]dialogueSource{}
	for _, id := range Keys(w.NPCs) {
		npc := w.NPCs[id]
		if npc.Dialogue == "" {
			continue
		}
		script, err := read(filepath.Join(npc.Dialogue, "input.rive"))
		if err != nil {
			return fmt.Errorf("npc %s: %w", id, err)
		}
		replies, err := read(filepath.Join(npc.Dialogue, "replies.json"))
		if err != nil {
			return fmt.Errorf("npc %s: %w", id, err)
		}
		files[id] = dialogueSource{Script: script, Replies: replies}
	}
	w.DialogueFiles = files
	return nil
}

func (w *World) compileDialogue(flags map[string]bool) error {
	sources := maps.Clone(w.DialogueFiles)
	for _, id := range Keys(w.NPCs) {
		npc := w.NPCs[id]
		if npc.Dialogue == "" {
			continue
		}
		source, ok := sources[id]
		if !ok {
			return fmt.Errorf("npc %s: missing dialogue bundle", id)
		}
		bundle, err := compileNPCDialogue(npc.Dialogue, source, flags)
		if err != nil {
			return fmt.Errorf("npc %s: %w", id, err)
		}
		npc.dialogue = bundle
		w.NPCs[id] = npc
		delete(sources, id)
	}
	if len(sources) != 0 {
		return fmt.Errorf("unexpected dialogue bundles: %s", strings.Join(Keys(sources), ", "))
	}
	return nil
}

func compileNPCDialogue(dir string, source dialogueSource, flags map[string]bool) (*npcDialogue, error) {
	replies := filepath.Join(dir, "replies.json")
	bundle := &npcDialogue{}
	if err := decodeWorldFile(replies, source.Replies, bundle); err != nil {
		return nil, err
	}
	if strings.TrimSpace(bundle.Greeting) == "" || strings.TrimSpace(bundle.Fallback) == "" || len(bundle.Topics) == 0 {
		return nil, fmt.Errorf("%s: expected a greeting, fallback, and at least one topic", replies)
	}
	for _, id := range Keys(bundle.Topics) {
		topic := bundle.Topics[id]
		if !identifier.MatchString(id) || strings.TrimSpace(topic.Reply) == "" {
			return nil, fmt.Errorf("%s: invalid topic %q or empty reply", replies, id)
		}
		if topic.Variant != nil {
			if !flags[topic.Variant.WhenFlag] {
				return nil, fmt.Errorf("%s: topic %s uses unknown flag %q", replies, id, topic.Variant.WhenFlag)
			}
			if strings.TrimSpace(topic.Variant.Reply) == "" {
				return nil, fmt.Errorf("%s: topic %s has an empty variant reply", replies, id)
			}
		}
	}
	script := filepath.Join(dir, "input.rive")
	matcher, err := dialogue.Compile(string(source.Script), Keys(bundle.Topics))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", script, err)
	}
	bundle.matcher = matcher
	return bundle, nil
}

// Hello returns the greeting and IDs of the NPC's available topics.
func (n NPC) Hello() (string, []string) {
	if n.dialogue != nil {
		return n.dialogue.Greeting, Keys(n.dialogue.Topics)
	}
	return n.Greeting, Keys(n.Topics)
}

// Answer matches an authored phrase for scripted NPCs and uses the authored
// fallback on a miss. NPCs with inline dialogue still resolve exact topic IDs.
func (n NPC) Answer(question string, flags map[string]bool) (text string, topics []string, ok bool) {
	if n.dialogue == nil {
		id := strings.Join(strings.Fields(strings.ToLower(question)), "-")
		text, ok = n.Topics[id]
		return text, Keys(n.Topics), ok
	}

	bundle := n.dialogue
	match := bundle.matcher.Match(question)
	if len(match.Choices) > 0 {
		return "Which did you want to ask about, " + strings.Join(match.Choices, " or ") + "?", match.Choices, true
	}
	topic, found := bundle.Topics[match.Topic]
	topics = Keys(bundle.Topics)
	if !found {
		return bundle.Fallback, topics, true
	}
	if topic.Variant != nil && flags[topic.Variant.WhenFlag] {
		return topic.Variant.Reply, topics, true
	}
	return topic.Reply, topics, true
}
