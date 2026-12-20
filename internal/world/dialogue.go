package world

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/dialogue"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

type dialogueTopic struct {
	Reply string
	// Sets is a flag the reply sets.
	Sets        string
	VariantFlag string
	Variant     string
}

type npcDialogue struct {
	Greeting string
	Fallback string
	Topics   map[string]dialogueTopic
	Labels   map[string]string
	matcher  *dialogue.Matcher
	index    *dialogue.Index
	// Lines is topic dialogue; when set, the rest is unused.
	Lines []Line
}

// readDialogue reads each NPC's dialogue file and adds the flags its
// replies set to flags, so the rest of the world can use them.
func (w *World) readDialogue(read func(string, proto.Message) error, flags map[string]bool) (map[string]*worldpb.Dialogue, error) {
	files := map[string]*worldpb.Dialogue{}
	w.talk = map[string]*worldpb.Dialogue{}
	for _, d := range w.dialogues() {
		id, npc := d.label, *d.speech
		if !filepath.IsLocal(npc.Dialogue) {
			return nil, fmt.Errorf("npc %s: dialogue must be a relative file within the world: %q", id, npc.Dialogue)
		}
		file := &worldpb.Dialogue{}
		if err := read(npc.Dialogue, file); err != nil {
			return nil, fmt.Errorf("npc %s: %w", id, err)
		}
		for _, q := range file.GetQuestions() {
			if f := q.GetSets(); f != "" {
				if !identifier.MatchString(f) {
					return nil, fmt.Errorf("npc %s: question %s sets an invalid flag %q", id, q.GetId(), f)
				}
				if f == WonFlag || f == LostFlag {
					return nil, fmt.Errorf("npc %s: %s: question %s sets %q, but only an action can end the game", id, npc.Dialogue, q.GetId(), f)
				}
				flags[f] = true
			}
		}
		for _, l := range file.GetLines() {
			if f := l.GetSets(); f != "" {
				if !identifier.MatchString(f) || f == WonFlag || f == LostFlag {
					return nil, fmt.Errorf("npc %s: %s: a line sets %q, which isn't a flag a line can set", id, npc.Dialogue, f)
				}
				flags[f] = true
			}
		}
		ids := map[string]bool{}
		for _, l := range file.GetLines() {
			if l.GetId() == "" {
				continue
			}
			if !identifier.MatchString(l.GetId()) {
				return nil, fmt.Errorf("npc %s: %s: %q isn't a valid line id", id, npc.Dialogue, l.GetId())
			}
			if ids[l.GetId()] {
				return nil, fmt.Errorf("npc %s: %s: two lines have the id %q", id, npc.Dialogue, l.GetId())
			}
			ids[l.GetId()] = true
		}
		files[d.key] = file
		w.talk[npc.Dialogue] = file
	}
	return files, nil
}

func (w *World) compileDialogue(files map[string]*worldpb.Dialogue, flags map[string]bool, embedder dialogue.Embedder) error {
	for _, d := range w.dialogues() {
		id, npc := d.label, d.speech
		if lines := files[d.key].GetLines(); len(lines) > 0 {
			ids := map[string]bool{}
			for e := range w.entities {
				ids[e] = true
			}
			compiled, err := compileLines(npc.Dialogue, lines, ids, flags)
			if err != nil {
				return fmt.Errorf("npc %s: %w", id, err)
			}
			npc.dialogue = &npcDialogue{Lines: compiled}
			w.store(d)
			continue
		}
		bundle, err := compileNPCDialogue(npc.Dialogue, files[d.key], flags, embedder)
		if err != nil {
			return fmt.Errorf("npc %s: %w", id, err)
		}
		npc.dialogue = bundle
		w.store(d)
	}
	return nil
}

// dialogueRef is one dialogue file to load: an NPC's own, or one of its
// sets'. speech is where it is compiled to.
type dialogueRef struct {
	key, label, npc string
	speech          *Speech
}

// store keeps a compiled dialogue: an NPC's own speech is a copy, so it
// goes back into w.Speech.
func (w *World) store(d dialogueRef) {
	if d.key == d.npc {
		w.Speech[d.npc] = *d.speech
	}
}

// dialogues lists every NPC's dialogues in a fixed order. An NPC's own
// speech is written back to w.Speech once compiled; sets are pointers.
func (w *World) dialogues() []dialogueRef {
	var out []dialogueRef
	for _, id := range Keys(w.Speech) {
		npc := w.Speech[id]
		out = append(out, dialogueRef{id, id, id, &npc})
		for _, set := range Keys(npc.Sets) {
			out = append(out, dialogueRef{id + "/" + set, id + " (set " + set + ")", id, npc.Sets[set]})
		}
	}
	return out
}

// scriptLine finds the line number in a matcher error.
var scriptLine = regexp.MustCompile(`^line (\d+): `)

func compileNPCDialogue(file string, in *worldpb.Dialogue, flags map[string]bool, embedder dialogue.Embedder) (*npcDialogue, error) {
	bundle := &npcDialogue{Greeting: text(in.GetGreeting()), Fallback: text(in.GetFallback()), Topics: map[string]dialogueTopic{}, Labels: map[string]string{}}
	var examples []dialogue.Example
	sentences := func(where string, list []*worldpb.Text, question string) error {
		for _, t := range list {
			if strings.TrimSpace(text(t)) == "" || strings.ContainsAny(text(t), "\r\n") {
				return fmt.Errorf("%s: %s has an empty sentence or one with a line break", file, where)
			}
			examples = append(examples, dialogue.Example{Question: question, Text: text(t)})
		}
		return nil
	}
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
		if !identifier.MatchString(id) || strings.TrimSpace(text(q.GetReply())) == "" || len(q.GetPhrasings())+len(q.GetExamples()) == 0 {
			return nil, fmt.Errorf("%s: question %q needs a valid id, a reply, and at least one phrasing or example", file, id)
		}
		if err := sentences("question "+id+" examples", q.GetExamples(), id); err != nil {
			return nil, err
		}
		if err := sentences("question "+id+" near_misses", q.GetNearMisses(), ""); err != nil {
			return nil, err
		}
		bundle.Labels[id] = id
		if l := strings.TrimSpace(text(q.GetLabel())); l != "" {
			bundle.Labels[id] = l
		}
		topic := dialogueTopic{Reply: text(q.GetReply()), Sets: q.GetSets()}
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
	if err := sentences("off_topic", in.GetOffTopic(), ""); err != nil {
		return nil, err
	}
	if t, m := in.GetThreshold(), in.GetClarifyMargin(); t < 0 || t > 1 || m < 0 || m > 1 {
		return nil, fmt.Errorf("%s: threshold and clarify_margin must be between 0 and 1", file)
	}
	if embedder != nil && len(examples) > 0 {
		bundle.index = dialogue.NewIndex(embedder, examples)
		if t := in.GetThreshold(); t > 0 {
			bundle.index.Threshold = t
		}
		if m := in.GetClarifyMargin(); m > 0 {
			bundle.index.Margin = m
		}
	}
	if len(script) == 1 {
		return bundle, nil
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
func (n Speech) Hello() (string, []string) {
	return n.dialogue.Greeting, nil
}

// Layer says which part of the matcher decided a turn.
type Layer int

const (
	LayerNone Layer = iota
	LayerPattern
	LayerSimilarity
)

// Turn is how an NPC handled one line, with the matcher's evidence for logs
// and evals.
type Turn struct {
	Layer      Layer
	Outcome    dialogue.Outcome
	Question   string
	Choices    []string
	Candidates []dialogue.Candidate
	Normalized string
	Reply      string
	// Sets is a flag the reply sets, if any.
	Sets string
}

// Respond answers a line: an authored phrasing pattern wins when one matches;
// otherwise the line is matched by meaning against the examples; a line
// neither understands gets the fallback.
func (n Speech) Respond(line string, flags map[string]bool) Turn {
	bundle := n.dialogue
	turn := Turn{Normalized: dialogue.Normalize(line)}
	if bundle.matcher != nil {
		match := bundle.matcher.Match(line)
		if len(match.Choices) > 0 {
			turn.Layer, turn.Outcome, turn.Choices = LayerPattern, dialogue.Clarify, match.Choices
		} else if _, ok := bundle.Topics[match.Topic]; ok {
			turn.Layer, turn.Outcome, turn.Question = LayerPattern, dialogue.Answer, match.Topic
		}
	}
	if turn.Layer == LayerNone && bundle.index != nil {
		d := bundle.index.Decide(line, nil)
		turn.Layer, turn.Outcome, turn.Question, turn.Choices, turn.Candidates, turn.Normalized = LayerSimilarity, d.Outcome, d.Question, d.Choices, d.Candidates, d.Normalized
	}
	switch turn.Outcome {
	case dialogue.Clarify:
		labels := make([]string, len(turn.Choices))
		for i, q := range turn.Choices {
			labels[i] = bundle.Labels[q]
		}
		prompt := n.Clarification
		if prompt == "" {
			prompt = "Which did you want to ask about, {choices}?"
		}
		turn.Reply = strings.ReplaceAll(prompt, "{choices}", strings.Join(labels, " or "))
	case dialogue.Answer:
		topic := bundle.Topics[turn.Question]
		turn.Reply, turn.Sets = topic.Reply, topic.Sets
		if topic.VariantFlag != "" && flags[topic.VariantFlag] {
			turn.Reply = topic.Variant
		}
	default:
		turn.Reply = bundle.Fallback
	}
	return turn
}

// Answer is Respond's reply alone.
func (n Speech) Answer(question string, flags map[string]bool) (text string, topics []string, ok bool) {
	return n.Respond(question, flags).Reply, nil, true
}

// HasQuestion reports whether the NPC can answer a question id.
func (n Speech) HasQuestion(id string) bool {
	_, ok := n.dialogue.Topics[id]
	return ok
}
