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
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
	botrun "hotel-bellweather/tests/playtest"
)

// AI help for the Characters workspace. A character's profile holds a tone
// matrix: sample lines at points on a few tone axes (rude to polite, casual
// to formal), five steps each. The author writes anchors; a chat model
// writes variants of a point (write) and the points between anchors (fill,
// fill.go); a judge reads where a line's tone sits (judge, judge.go) so the
// doubtful AI lines go back to the author. All of this is authoring: the
// lines are fixed text in the world, and nothing here runs in the game. The
// one piece the game needs at run time, matching a player's words to a
// topic, uses the local embedding model the server ships with (judge.go).

// assistTimeout caps one model call.
const assistTimeout = 3 * time.Minute

// assistMaxOutput caps a reply's tokens.
const assistMaxOutput = 4000

// writer is the model AI help writes with.
type writer struct {
	provider string
	model    string
	call     func(ctx context.Context, system, user string) (string, error)
}

// pickWriter finds the first writer in the providers file whose provider
// has a key. Tests replace it.
var pickWriter = func(worldDir string) (writer, error) {
	folder, ok := findPlaytest(worldDir)
	if !ok {
		return writer{}, errors.New("AI help needs the playtest folder (its providers file names the models it can use); open a world inside the repository checkout")
	}
	ps, err := botrun.LoadProviders(filepath.Join(folder, "providers.textproto"))
	if err != nil {
		return writer{}, err
	}
	names := map[string]bool{}
	for _, p := range ps.GetProviders() {
		names[p.GetApiKeyEnv()] = true
	}
	loadDotEnv(filepath.Join(filepath.Dir(folder), ".env"), names)
	for _, m := range ps.GetWriters() {
		for _, p := range ps.GetProviders() {
			if p.GetName() != m.GetProvider() || (p.GetApiKeyEnv() != "" && os.Getenv(p.GetApiKeyEnv()) == "") {
				continue
			}
			p, model := p, m.GetModel()
			return writer{provider: p.GetName(), model: model, call: func(ctx context.Context, system, user string) (string, error) {
				return botrun.Complete(ctx, p, model, system, user, assistMaxOutput)
			}}, nil
		}
	}
	return writer{}, errors.New("no AI provider has a key: add one in Settings (the gear at the top right)")
}

// Entity returns a copy of an entity in the working copy.
func (w *Workspace) Entity(id string) (*worldpb.Entity, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := w.find(id)
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return proto.Clone(w.table.Entities[i]).(*worldpb.Entity), nil
}

// profileOf returns a character with its profile, which must have axes.
func (w *Workspace) profileOf(id string) (*worldpb.Entity, *worldpb.Profile, error) {
	e, err := w.Entity(id)
	if err != nil {
		return nil, nil, err
	}
	p := e.GetProfile()
	if p == nil || len(p.GetAxes()) == 0 {
		return nil, nil, fmt.Errorf("%s has no profile with tone axes", id)
	}
	return e, p, nil
}

// stepWords says a step on an axis in words: "very casual", "polite",
// "between rude and polite".
func stepWords(a *worldpb.ToneAxis, step int32) string {
	switch {
	case step <= -2:
		return "very " + a.GetLow()
	case step == -1:
		return a.GetLow()
	case step == 0:
		return "between " + a.GetLow() + " and " + a.GetHigh()
	case step == 1:
		return a.GetHigh()
	default:
		return "very " + a.GetHigh()
	}
}

// pointWords says a point of the matrix in words, one axis per clause.
func pointWords(axes []*worldpb.ToneAxis, at []int32) string {
	parts := make([]string, 0, len(axes))
	for i, a := range axes {
		if i < len(at) {
			parts = append(parts, fmt.Sprintf("%s %d (%s)", a.GetId(), at[i], stepWords(a, at[i])))
		}
	}
	return strings.Join(parts, ", ")
}

// axesBrief lists the axes for a prompt.
func axesBrief(axes []*worldpb.ToneAxis) string {
	var b strings.Builder
	for _, a := range axes {
		fmt.Fprintf(&b, "- %s: -2 very %s, -1 %s, 0 neutral, 1 %s, 2 very %s\n", a.GetId(), a.GetLow(), a.GetLow(), a.GetHigh(), a.GetHigh())
	}
	return b.String()
}

// ProfileSheet is the markdown a new profile starts from: a heading per
// section, each with a comment saying what goes in it, as in a GitHub
// issue template. Writers read the sheet without the comments.
const ProfileSheet = `## Who they are
<!-- Who they are in the story, in a line or two. -->

## Voice
<!-- How they talk: words they use and avoid, rhythm, verbal habits, what they call people. -->

## Wants
<!-- What they want, from the party and in general, and what they'll do to get it. -->

## Background
<!-- Where they come from, and what happened to them before the game. -->

## Secrets
<!-- What they know, and what they hide. -->

## Never
<!-- What they would never say or do. -->

## Relationships
<!-- How they feel about the other characters. -->
`

var comment = regexp.MustCompile(`(?s)<!--.*?-->`)
var blankLines = regexp.MustCompile(`\n{3,}`)

// sheetText is a profile sheet as a writer reads it: without the
// template's comments, or the headings left with nothing under them.
func sheetText(md string) string {
	md = comment.ReplaceAllString(md, "")
	var out []string
	lines := strings.Split(md, "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			empty := true
			for _, next := range lines[i+1:] {
				t := strings.TrimSpace(next)
				if strings.HasPrefix(t, "#") {
					break
				}
				if t != "" {
					empty = false
					break
				}
			}
			if empty {
				continue
			}
		}
		out = append(out, l)
	}
	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}

// characterBrief is the profile as a prompt reads it.
func characterBrief(e *worldpb.Entity, p *worldpb.Profile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Character: %s (id %s)\n", cmpText(e.GetName(), e.GetId()), e.GetId())
	if sheet := sheetText(p.GetSheet().GetValue()); sheet != "" {
		b.WriteString("Profile:\n" + sheet + "\n")
	}
	return b.String()
}

func cmpText(t *worldpb.Text, fallback string) string {
	if v := strings.TrimSpace(t.GetValue()); v != "" {
		return v
	}
	return fallback
}

// sampleSubject names what a sample is about.
func sampleSubject(on worldpb.LineOn, topic string) string {
	switch on {
	case worldpb.LineOn_LINE_ON_GREETING:
		return "greeting"
	case worldpb.LineOn_LINE_ON_ANYTHING:
		return "fallback (a topic they know nothing about)"
	}
	return "topic " + topic
}

// WriteRequest asks for variants at one point of a character's matrix.
type WriteRequest struct {
	Entity string `json:"entity"`
	// On is "", "LINE_ON_GREETING" or "LINE_ON_ANYTHING".
	On    string  `json:"on"`
	Topic string  `json:"topic"`
	At    []int32 `json:"at"`
	// The author's line, or their description of it.
	Line string `json:"line"`
	Do   string `json:"instruction"`
	// How many variants to write.
	Count int `json:"count"`
	// Drafts already there, not to repeat.
	Avoid []string `json:"avoid"`
}

// Drafts are AI-written lines for one point, with AI provenance, as
// protojson Text.
type Drafts struct {
	Drafts []json.RawMessage `json:"drafts"`
	Model  string            `json:"model"`
}

// maxVariants caps one write.
const maxVariants = 10

// Write asks a model for variants at one point of a character's matrix.
func (w *Workspace) Write(ctx context.Context, wr writer, req WriteRequest) (*Drafts, error) {
	e, p, err := w.profileOf(req.Entity)
	if err != nil {
		return nil, err
	}
	switch {
	case req.Count < 1 || req.Count > maxVariants:
		return nil, fmt.Errorf("ask for 1 to %d variants, not %d", maxVariants, req.Count)
	case checkPoint(p, req.At) != nil:
		return nil, checkPoint(p, req.At)
	case strings.TrimSpace(req.Line) == "" && strings.TrimSpace(req.Do) == "":
		return nil, errors.New("write the line, or describe it, first")
	}
	on := worldpb.LineOn(worldpb.LineOn_value[req.On])
	var b strings.Builder
	b.WriteString(characterBrief(e, p))
	b.WriteString("\nTone axes (five steps each):\n" + axesBrief(p.GetAxes()))
	fmt.Fprintf(&b, "\nWrite for the %s, at this point: %s.\n", sampleSubject(on, req.Topic), pointWords(p.GetAxes(), req.At))
	if l := strings.TrimSpace(req.Line); l != "" {
		fmt.Fprintf(&b, "The author's line for this point: %q\nWrite %d variants of it: the same meaning and tone, worded differently.\n", l, req.Count)
	} else {
		fmt.Fprintf(&b, "The author describes the line: %s\nWrite %d lines that do this.\n", strings.TrimSpace(req.Do), req.Count)
	}
	if len(req.Avoid) > 0 {
		b.WriteString("Don't repeat these drafts:\n")
		for _, a := range req.Avoid {
			fmt.Fprintf(&b, "- %s\n", a)
		}
	}
	examples := 0
	b.WriteString("\nThe character's other sample lines, as examples of their voice, with where each sits:\n")
	for _, s := range p.GetSamples() {
		if l := strings.TrimSpace(s.GetLine().GetValue()); l != "" && examples < 24 {
			fmt.Fprintf(&b, "- [%s; %s] %s\n", sampleSubject(s.GetOn(), s.GetTopic()), pointWords(p.GetAxes(), s.GetAt()), l)
			examples++
		}
	}
	if file := e.GetSpeech().GetDialogue(); file != "" {
		if d, err := w.Dialogue(file); err == nil {
			for _, l := range d.GetLines() {
				if l.GetOn() == on && l.GetTopic() == req.Topic && examples < 36 {
					fmt.Fprintf(&b, "- [in the game today] %s\n", l.GetText().GetValue())
					examples++
				}
			}
		}
	}
	if examples == 0 {
		b.WriteString("(none yet)\n")
	}
	system := "You write lines for a character in a multiplayer text adventure. Lines are what the character says aloud, in their voice, at the tone asked for. " +
		"Rules: stay in character; one to three short sentences; present tense; never name game commands or syntax; never tell players what they feel or decide; " +
		"hint at other topics by mentioning them, marked {entity_id} as in the examples, and keep marks the author used. Text without quotation marks is speech. " +
		`Reply with JSON only: {"lines": ["...", ...]}.`
	reply, err := wr.call(ctx, system, b.String())
	if err != nil {
		return nil, err
	}
	var got struct {
		Lines []string `json:"lines"`
	}
	if err := json.Unmarshal([]byte(reply), &got); err != nil {
		return nil, fmt.Errorf("the model's reply isn't the JSON asked for: %w", err)
	}
	out := &Drafts{Drafts: []json.RawMessage{}, Model: wr.provider + "/" + wr.model}
	when := w.now().UTC().Format(time.RFC3339)
	for _, l := range got.Lines {
		if l = strings.TrimSpace(l); l == "" || len(out.Drafts) == req.Count {
			continue
		}
		t := &worldpb.Text{Value: l, Provenance: &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_AI, Author: wr.model + " (world editor)", ChangedAt: when}}
		raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(t)
		if err != nil {
			return nil, err
		}
		out.Drafts = append(out.Drafts, raw)
	}
	if len(out.Drafts) == 0 {
		return nil, errors.New("the model wrote no lines")
	}
	return out, nil
}

func profileRoutes(mux *http.ServeMux, w *Workspace) {
	worldDir := func() string { return w.root.Name() }
	judge := func(rw http.ResponseWriter, r *http.Request, req any, run func(context.Context, decider) (any, error)) {
		if !decode(rw, r, req) {
			return
		}
		d, err := pickDecider(worldDir())
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), assistTimeout)
		defer cancel()
		out, err := run(ctx, d)
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, out)
	}
	ask := func(rw http.ResponseWriter, r *http.Request, req any, run func(context.Context, writer) (any, error)) {
		if !decode(rw, r, req) {
			return
		}
		wr, err := pickWriter(worldDir())
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), assistTimeout)
		defer cancel()
		out, err := run(ctx, wr)
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, out)
	}
	// POST /api/profile/match matches a player's line to a topic with the
	// local matcher the server ships with. No service is called.
	mux.HandleFunc("POST /api/profile/match", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Entity string `json:"entity"`
			Text   string `json:"text"`
		}
		if !decode(rw, r, &req) {
			return
		}
		m, err := w.Match(req.Entity, req.Text)
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, m)
	})
	// POST /api/profile/judge reads a line's tone with the hosted judge.
	mux.HandleFunc("POST /api/profile/judge", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Entity string `json:"entity"`
			Text   string `json:"text"`
			Player bool   `json:"player"`
		}
		judge(rw, r, &req, func(ctx context.Context, d decider) (any, error) {
			return w.Judge(ctx, d, req.Entity, req.Text, req.Player)
		})
	})
	// POST /api/profile/calibrate runs topic test sentences through the
	// local matcher and reports the scores each group gets.
	mux.HandleFunc("POST /api/profile/calibrate", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Entity string     `json:"entity"`
			Cases  []TestCase `json:"cases"`
		}
		if !decode(rw, r, &req) {
			return
		}
		c, err := w.Calibrate(req.Entity, req.Cases)
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, c)
	})
	// GET and PUT /api/profile/cases read and write a character's topic
	// test sentences, on disk at once: they are tests, not the world.
	mux.HandleFunc("GET /api/profile/cases", func(rw http.ResponseWriter, r *http.Request) {
		cs, err := w.TopicCases(r.URL.Query().Get("entity"))
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]any{"cases": cs, "file": world.TopicCasesFile(r.URL.Query().Get("entity"))})
	})
	mux.HandleFunc("PUT /api/profile/cases", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Entity string     `json:"entity"`
			Cases  []TestCase `json:"cases"`
		}
		if !decode(rw, r, &req) {
			return
		}
		if err := w.SaveTopicCases(req.Entity, req.Cases); err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]any{"cases": req.Cases})
	})
	// POST /api/profile/fill writes lines between the anchors of a topic,
	// and judges how well each fits its point.
	mux.HandleFunc("POST /api/profile/fill", func(rw http.ResponseWriter, r *http.Request) {
		var req FillRequest
		ask(rw, r, &req, func(ctx context.Context, wr writer) (any, error) {
			d, err := pickDecider(worldDir())
			if err != nil {
				return nil, err
			}
			filled, err := w.Fill(ctx, wr, d, req)
			return map[string]any{"filled": filled, "model": wr.provider + "/" + wr.model, "judge": d.name}, err
		})
	})
	// POST /api/profile/write writes variants for one point of the matrix.
	mux.HandleFunc("POST /api/profile/write", func(rw http.ResponseWriter, r *http.Request) {
		var req WriteRequest
		ask(rw, r, &req, func(ctx context.Context, wr writer) (any, error) { return w.Write(ctx, wr, req) })
	})
}

// checkPoint says what is wrong with a point of a profile's matrix, if
// anything: one step per axis, each from -2 to 2.
func checkPoint(p *worldpb.Profile, at []int32) error {
	if len(at) != len(p.GetAxes()) {
		return fmt.Errorf("the point has %d steps; the profile has %d axes", len(at), len(p.GetAxes()))
	}
	for _, step := range at {
		if step < -world.ToneSteps || step > world.ToneSteps {
			return fmt.Errorf("the point has step %d; steps run from %d to %d", step, -world.ToneSteps, world.ToneSteps)
		}
	}
	return nil
}
