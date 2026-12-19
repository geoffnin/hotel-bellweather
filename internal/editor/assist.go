package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
	botrun "hotel-bellweather/tests/playtest"
)

// AI help for the Dialogue workspace's chat. The author flags a reply that
// isn't right; a model reads the NPC's dialogue file, the world's names,
// the writing rules and the chat, and proposes edits: new topics, words a
// topic answers to, new or rewritten lines. Each proposal is tried on a
// copy of the working copy (it must load, and the flagged message is
// replayed against it) before the author sees it. Accepting one is an
// ordinary, undoable edit, with its text marked as AI-written. A probe asks
// the model what players might say to the NPC and runs each through the
// game, to find gaps nobody has tried yet. Nothing here runs in the game:
// players never talk to a model.

// assistTimeout caps one model call.
const assistTimeout = 3 * time.Minute

// assistMaxOutput caps a reply's tokens.
const assistMaxOutput = 6000

// writer is the model AI help writes with.
type writer struct {
	provider string
	model    string
	call     func(ctx context.Context, system, user string) (string, error)
}

// pickWriter finds the first writer in the providers file whose provider
// has a key. Tests replace it.
var pickWriter = func(worldDir string) (writer, string, error) {
	folder, ok := findPlaytest(worldDir)
	if !ok {
		return writer{}, "", errors.New("AI help needs the playtest folder (its providers file names the models it can use); open a world inside the repository checkout")
	}
	ps, err := botrun.LoadProviders(filepath.Join(folder, "providers.textproto"))
	if err != nil {
		return writer{}, "", err
	}
	names := map[string]bool{}
	for _, p := range ps.GetProviders() {
		names[p.GetApiKeyEnv()] = true
	}
	root := filepath.Dir(folder)
	loadDotEnv(filepath.Join(root, ".env"), names)
	for _, m := range ps.GetWriters() {
		for _, p := range ps.GetProviders() {
			if p.GetName() != m.GetProvider() || (p.GetApiKeyEnv() != "" && os.Getenv(p.GetApiKeyEnv()) == "") {
				continue
			}
			p, model := p, m.GetModel()
			return writer{provider: p.GetName(), model: model, call: func(ctx context.Context, system, user string) (string, error) {
				return botrun.Complete(ctx, p, model, system, user, assistMaxOutput)
			}}, root, nil
		}
	}
	return writer{}, root, errors.New("no AI provider has a key: add one in Settings (the gear at the top right)")
}

type assistRequest struct {
	talkRequest
	File string `json:"file"`
	// Turn is the index in Typed of the message whose reply isn't right.
	Turn int `json:"turn"`
	// Note is what the author wants instead, if they said.
	Note string `json:"note"`
}

// What the model writes.
type modelTopic struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
}

type modelAliases struct {
	Topic string   `json:"topic"`
	Words []string `json:"words"`
}

type modelLine struct {
	On             string   `json:"on"`
	Topic          string   `json:"topic"`
	Text           string   `json:"text"`
	Again          string   `json:"again"`
	Tones          []string `json:"tones"`
	RapportAtLeast *int32   `json:"rapport_at_least"`
	RapportAtMost  *int32   `json:"rapport_at_most"`
	Flags          []string `json:"flags"`
	NotFlags       []string `json:"not_flags"`
	Rapport        int32    `json:"rapport"`
	Sets           string   `json:"sets"`
}

type modelRewrite struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

type modelProposal struct {
	Title    string         `json:"title"`
	Why      string         `json:"why"`
	Topics   []modelTopic   `json:"new_topics"`
	Aliases  []modelAliases `json:"new_aliases"`
	Lines    []modelLine    `json:"new_lines"`
	Rewrites []modelRewrite `json:"rewrites"`
}

type modelReply struct {
	Diagnosis string          `json:"diagnosis"`
	Proposals []modelProposal `json:"proposals"`
}

// A proposal as the page gets it: what it changes, as the edits Accept
// makes, and what the NPC says with it.
type assistProposal struct {
	Title string `json:"title"`
	Why   string `json:"why"`
	// Entities are new topic entities, as protojson.
	Entities []json.RawMessage `json:"entities"`
	// Aliases are words added to existing entities, by id.
	Aliases map[string][]string `json:"aliases"`
	// Dialogue is the whole file with the proposal, as protojson.
	Dialogue json.RawMessage `json:"dialogue,omitempty"`
	// Changes describe the proposal in a line each.
	Changes []string `json:"changes"`
	// Reply is what the NPC says to the flagged message with the proposal.
	Reply string `json:"reply,omitempty"`
	// Problem is why the proposal can't be used, if it can't.
	Problem string `json:"problem,omitempty"`
}

type assistResponse struct {
	Diagnosis string           `json:"diagnosis"`
	Model     string           `json:"model"`
	Revision  int              `json:"revision"`
	Proposals []assistProposal `json:"proposals"`
}

const assistSystem = `You help an author write NPC dialogue for a multiplayer text adventure. You never speak to players: you propose edits to the world's data, which the author reviews.

How topic dialogue works in this engine:
- A player types "ask <npc> <words>", "charm <npc> <words>", "press <npc> <words>", "show <thing> to <npc>" or "talk <npc>".
- The engine finds the topic in the words: an entity whose name or alias is the whole phrase, else the longest name or alias contained in it (a multi-word name's last word counts too). "who are you" means the NPC itself. No topic found means the "anything" line; "talk" means the greeting.
- Every topic is an entity id. A topic that is no thing or place in the world (a rumour, "the manager", "a room for the night") is a name-only entity: an id, a name, and aliases (the words players will use for it).
- A Line has: on ("greeting", "anything", or "" for a topic reply), topic (entity id), text, again (said instead after the first time), tones (any of ask, charm, press, show; none = any tone), rapport_at_least / rapport_at_most (party rapport bounds), flags / not_flags (flags that must be set / unset), rapport (change the first time the line is heard), sets (a flag it sets).
- The most specific line that holds wins (one point per condition).
- In text, {id} names an entity: players see its name highlighted and learn it as a topic. Use it to hint at what else to ask.
- Players read a reply as the NPC's words in quotes. To add a gesture, write the quotes yourself: The clerk glances at the stairs. "Full up, I'm afraid."

Write in the NPC's voice and follow the writing rules given. Keep lines short (one to three sentences). Never invent game mechanics, rooms, items or flags that the world doesn't have unless a proposal adds them as name-only topics. Prefer adding a topic or aliases over rewriting the fallback.

Reply with one JSON object only:
{"diagnosis": "one or two sentences: why the NPC answered as it did",
 "proposals": [
  {"title": "short name for the change",
   "why": "one sentence",
   "new_topics": [{"id": "lowercase-id", "name": "name as players read it", "aliases": ["words", "players", "use"]}],
   "new_aliases": [{"topic": "existing-entity-id", "words": ["more words"]}],
   "new_lines": [{"on": "", "topic": "id", "text": "...", "again": "", "tones": [], "rapport_at_least": null, "rapport_at_most": null, "flags": [], "not_flags": [], "rapport": 0, "sets": ""}],
   "rewrites": [{"line": 0, "text": "new text for the line with that index"}]}
 ]}
Give two or three proposals that differ in approach or tone. Leave out empty fields if you like.`

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Assist asks the model for proposals for one flagged reply.
func (w *Workspace) Assist(ctx context.Context, req assistRequest) (assistResponse, error) {
	if req.Turn < 0 || req.Turn >= len(req.Typed) {
		return assistResponse{}, errors.New("pick a message in the chat")
	}
	start := w.Revision()
	before, err := w.Chat(req.talkRequest)
	if err != nil {
		return assistResponse{}, err
	}
	d, err := w.Dialogue(req.File)
	if err != nil {
		return assistResponse{}, err
	}
	if len(d.GetLines()) == 0 {
		return assistResponse{}, errors.New("AI help works on topic-line dialogue for now; this file is written as questions")
	}
	wr, root, err := pickWriter(w.root.Name())
	if err != nil {
		return assistResponse{}, err
	}
	user, revision, err := w.assistContext(root, req, before)
	if err != nil {
		return assistResponse{}, err
	}
	if revision != start {
		return assistResponse{}, errors.New("the world changed while the request was being put together; ask again")
	}
	ctx, cancel := context.WithTimeout(ctx, assistTimeout)
	defer cancel()
	text, err := wr.call(ctx, assistSystem, user)
	if err != nil {
		return assistResponse{}, err
	}
	var reply modelReply
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return assistResponse{}, fmt.Errorf("the model's reply wasn't the JSON asked for: %w", err)
	}
	res := assistResponse{Diagnosis: reply.Diagnosis, Model: wr.provider + "/" + wr.model, Revision: revision, Proposals: []assistProposal{}}
	stampAI := &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_AI, Author: wr.model, ChangedAt: w.now().UTC().Format(time.RFC3339)}
	for _, mp := range reply.Proposals {
		res.Proposals = append(res.Proposals, w.tryProposal(req, d, mp, stampAI))
	}
	return res, nil
}

// assistContext is the user message: the NPC, the file, the world's
// names, the writing rules and the chat.
func (w *Workspace) assistContext(root string, req assistRequest, chat talkResponse) (string, int, error) {
	text, err := w.DialogueText(req.File)
	if err != nil {
		return "", 0, err
	}
	npc, err := w.Text(req.NPC)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The NPC (%s):\n%s\n", req.NPC, npc)
	fmt.Fprintf(&b, "Their dialogue file (%s); lines are numbered from 0 in order:\n%s\n", req.File, text)
	w.mu.Lock()
	revision := w.revision
	b.WriteString("Entities in the world (id: name; aliases):\n")
	for _, e := range w.table.GetEntities() {
		name := e.GetName().GetValue()
		if name == "" {
			continue
		}
		fmt.Fprintf(&b, "- %s: %s", e.GetId(), name)
		if words := e.GetAliases().GetWords(); len(words) > 0 {
			fmt.Fprintf(&b, "; %s", strings.Join(words, ", "))
		}
		b.WriteString("\n")
	}
	w.mu.Unlock()
	if rules, err := os.ReadFile(filepath.Join(root, "docs", "review-guidelines.md")); err == nil {
		fmt.Fprintf(&b, "\nWriting rules:\n%s\n", rules)
	}
	fmt.Fprintf(&b, "\nThe chat (setup: rapport %d, flags %v, carrying %v, topics known %v):\n", req.Rapport, req.Flags, req.Carrying, req.Topics)
	for i, t := range chat.Turns {
		mark := ""
		if i == req.Turn {
			mark = "   <-- THE AUTHOR FLAGGED THIS REPLY"
		}
		fmt.Fprintf(&b, "> %s%s\n", t.Typed, mark)
		if t.Error != nil {
			fmt.Fprintf(&b, "  (refused: %s)\n", t.Error.Message)
		}
		for _, e := range t.Said {
			fmt.Fprintf(&b, "  %s", e.Text)
			if m, ok := e.Data.(map[string]any); ok {
				if l, ok := m["line"]; ok {
					fmt.Fprintf(&b, "   [line %v", l)
					if tp, ok := m["topic"]; ok {
						fmt.Fprintf(&b, ", topic %v", tp)
					} else {
						b.WriteString(", no topic matched")
					}
					b.WriteString("]")
				}
			}
			b.WriteString("\n")
		}
		if i == req.Turn {
			break
		}
	}
	if note := strings.TrimSpace(req.Note); note != "" {
		fmt.Fprintf(&b, "\nWhat the author wants instead: %s\n", note)
	} else {
		b.WriteString("\nThe author didn't say what they want instead: propose what a good writer would.\n")
	}
	return b.String(), revision, nil
}

var tones = map[string]worldpb.Tone{"ask": worldpb.Tone_TONE_ASK, "charm": worldpb.Tone_TONE_CHARM, "press": worldpb.Tone_TONE_PRESS, "show": worldpb.Tone_TONE_SHOW}

// tryProposal turns what the model wrote into edits, loads the working
// copy with them and replays the flagged message.
func (w *Workspace) tryProposal(req assistRequest, base *worldpb.Dialogue, mp modelProposal, stampAI *worldpb.Provenance) assistProposal {
	p := assistProposal{Title: mp.Title, Why: mp.Why, Entities: []json.RawMessage{}, Aliases: map[string][]string{}, Changes: []string{}}
	text := func(v string) *worldpb.Text {
		if v == "" {
			return nil
		}
		return &worldpb.Text{Value: v, Provenance: proto.Clone(stampAI).(*worldpb.Provenance)}
	}
	var add []*worldpb.Entity
	for _, t := range mp.Topics {
		if !idPattern.MatchString(t.ID) || t.Name == "" {
			p.Problem = fmt.Sprintf("the new topic %q needs a lowercase id and a name", t.ID)
			return p
		}
		e := &worldpb.Entity{Id: t.ID, Name: text(t.Name)}
		if len(t.Aliases) > 0 {
			e.Aliases = &worldpb.Aliases{Words: t.Aliases}
		}
		add = append(add, e)
		data, _ := marshal.Marshal(e)
		p.Entities = append(p.Entities, data)
		change := "New topic " + t.ID + " (" + t.Name
		if len(t.Aliases) > 0 {
			change += "; also " + strings.Join(t.Aliases, ", ")
		}
		p.Changes = append(p.Changes, change+")")
	}
	for _, a := range mp.Aliases {
		if a.Topic == "" || len(a.Words) == 0 {
			continue
		}
		// Words for a topic this proposal adds go on that topic itself, so
		// the preview and Accept make the same entity.
		if i := slices.IndexFunc(add, func(e *worldpb.Entity) bool { return e.GetId() == a.Topic }); i >= 0 {
			if add[i].Aliases == nil {
				add[i].Aliases = &worldpb.Aliases{}
			}
			add[i].Aliases.Words = append(add[i].Aliases.Words, a.Words...)
			data, _ := marshal.Marshal(add[i])
			p.Entities[i] = data
		} else if !w.has(a.Topic) {
			p.Problem = fmt.Sprintf("there is no %q to give the words %s", a.Topic, strings.Join(a.Words, ", "))
			return p
		} else {
			p.Aliases[a.Topic] = append(p.Aliases[a.Topic], a.Words...)
		}
		p.Changes = append(p.Changes, a.Topic+" also answers to "+strings.Join(a.Words, ", "))
	}
	d := proto.Clone(base).(*worldpb.Dialogue)
	for _, r := range mp.Rewrites {
		if r.Line < 0 || r.Line >= len(d.Lines) || r.Text == "" {
			p.Problem = fmt.Sprintf("there is no line %d to rewrite", r.Line)
			return p
		}
		d.Lines[r.Line].Text = text(r.Text)
		p.Changes = append(p.Changes, fmt.Sprintf("Line %d now reads: %s", r.Line+1, r.Text))
	}
	for _, ml := range mp.Lines {
		l := &worldpb.Line{Topic: ml.Topic, Text: text(ml.Text), Again: text(ml.Again), Rapport: ml.Rapport, Sets: ml.Sets}
		switch ml.On {
		case "greeting":
			l.On, l.Topic = worldpb.LineOn_LINE_ON_GREETING, ""
		case "anything":
			l.On, l.Topic = worldpb.LineOn_LINE_ON_ANYTHING, ""
		}
		when := &worldpb.LineWhen{RapportAtLeast: ml.RapportAtLeast, RapportAtMost: ml.RapportAtMost, Flags: ml.Flags, NotFlags: ml.NotFlags}
		for _, t := range ml.Tones {
			if tone, ok := tones[strings.ToLower(strings.TrimPrefix(strings.ToUpper(t), "TONE_"))]; ok {
				when.Tones = append(when.Tones, tone)
			}
		}
		if proto.Size(when) > 0 {
			l.When = when
		}
		d.Lines = append(d.Lines, l)
		about := ml.Topic
		switch l.On {
		case worldpb.LineOn_LINE_ON_GREETING:
			about = "greeting"
		case worldpb.LineOn_LINE_ON_ANYTHING:
			about = "anything"
		}
		change := "New line on " + about
		if c := lineConditions(l); c != "" {
			change += " (" + c + ")"
		}
		p.Changes = append(p.Changes, change+": "+ml.Text)
	}
	data, _ := marshal.Marshal(d)
	p.Dialogue = data
	pw, err := w.playableWith(req.File, d, add, p.Aliases)
	if err != nil {
		p.Problem = err.Error()
		return p
	}
	// Replay the chat up to the flagged message with the proposal in place.
	try := req.talkRequest
	try.Typed = try.Typed[:req.Turn+1]
	res, err := chatOn(pw, try)
	if err != nil {
		p.Problem = err.Error()
		return p
	}
	last := res.Turns[len(res.Turns)-1]
	for _, e := range last.Said {
		if e.Kind == "dialogue" {
			p.Reply = e.Text
		}
	}
	if last.Error != nil {
		p.Reply = last.Error.Message
	}
	return p
}

// lineConditions describes a line's conditions in a few words.
func lineConditions(l *worldpb.Line) string {
	var out []string
	w := l.GetWhen()
	if w != nil && w.RapportAtLeast != nil {
		out = append(out, fmt.Sprintf("rapport ≥ %d", w.GetRapportAtLeast()))
	}
	if w != nil && w.RapportAtMost != nil {
		out = append(out, fmt.Sprintf("rapport ≤ %d", w.GetRapportAtMost()))
	}
	out = append(out, w.GetFlags()...)
	for _, f := range w.GetNotFlags() {
		out = append(out, "not "+f)
	}
	for _, t := range w.GetTones() {
		out = append(out, strings.ToLower(strings.TrimPrefix(t.String(), "TONE_")))
	}
	if l.GetRapport() != 0 {
		out = append(out, fmt.Sprintf("rapport %+d", l.GetRapport()))
	}
	if l.GetSets() != "" {
		out = append(out, "sets "+l.GetSets())
	}
	return strings.Join(out, ", ")
}

type probeRequest struct {
	talkRequest
	File string `json:"file"`
}

type probeLine struct {
	Typed string `json:"typed"`
	// Why is what a player would want by saying it.
	Why   string `json:"why"`
	Reply string `json:"reply"`
	// Gap is set when the NPC fell back: no topic matched, or the game
	// refused the command.
	Gap string `json:"gap,omitempty"`
}

type probeResponse struct {
	Model string      `json:"model"`
	Lines []probeLine `json:"lines"`
}

const probeSystem = `You play-test NPC dialogue for a multiplayer text adventure. Given an NPC, their dialogue and the world, write what real players would plausibly type to this NPC when they first meet them: ordinary questions and requests a newcomer, a curious player, a rude player and a player stuck on the puzzle would try, in their own words. Include things the dialogue doesn't cover yet; that is the point.

Each command starts with one of: "ask <npc> ", "charm <npc> ", "press <npc> ", "show <thing> to <npc>", "talk <npc>". Use the NPC's name as players see it.

Reply with one JSON object only: {"lines": [{"typed": "ask clerk do you have a room for tonight", "why": "a newcomer wants a bed"}]}. Write 12 lines.`

// Probe asks the model what players might say to the NPC and replays each
// from the chat's setup.
func (w *Workspace) Probe(ctx context.Context, req probeRequest) (probeResponse, error) {
	wr, root, err := pickWriter(w.root.Name())
	if err != nil {
		return probeResponse{}, err
	}
	req.Typed = nil
	user, _, err := w.assistContext(root, assistRequest{talkRequest: req.talkRequest, File: req.File, Turn: -1}, talkResponse{})
	if err != nil {
		return probeResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, assistTimeout)
	defer cancel()
	text, err := wr.call(ctx, probeSystem, user)
	if err != nil {
		return probeResponse{}, err
	}
	var reply struct {
		Lines []struct {
			Typed string `json:"typed"`
			Why   string `json:"why"`
		} `json:"lines"`
	}
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return probeResponse{}, fmt.Errorf("the model's reply wasn't the JSON asked for: %w", err)
	}
	pw, _, err := w.Playable()
	if err != nil {
		return probeResponse{}, err
	}
	res := probeResponse{Model: wr.provider + "/" + wr.model, Lines: []probeLine{}}
	for _, l := range reply.Lines {
		typed := strings.TrimSpace(l.Typed)
		if typed == "" {
			continue
		}
		try := req.talkRequest
		try.Typed = []string{typed}
		out, err := chatOn(pw, try)
		if err != nil {
			return probeResponse{}, err
		}
		pl := probeLine{Typed: typed, Why: l.Why}
		t := out.Turns[0]
		if t.Error != nil {
			pl.Reply, pl.Gap = t.Error.Message, "refused"
		}
		for _, e := range t.Said {
			if e.Kind != "dialogue" {
				continue
			}
			pl.Reply = e.Text
			if m, ok := e.Data.(map[string]any); ok {
				if _, topic := m["topic"]; !topic && !strings.HasPrefix(typed, "talk") {
					pl.Gap = "no topic"
				}
			}
		}
		res.Lines = append(res.Lines, pl)
	}
	return res, nil
}

func assistRoutes(mux *http.ServeMux, w *Workspace) {
	mux.HandleFunc("POST /api/assist", func(rw http.ResponseWriter, r *http.Request) {
		var req assistRequest
		if !decode(rw, r, &req) {
			return
		}
		res, err := w.Assist(r.Context(), req)
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(rw, http.StatusOK, res)
	})
	mux.HandleFunc("POST /api/assist/probe", func(rw http.ResponseWriter, r *http.Request) {
		var req probeRequest
		if !decode(rw, r, &req) {
			return
		}
		res, err := w.Probe(r.Context(), req)
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(rw, http.StatusOK, res)
	})
}
