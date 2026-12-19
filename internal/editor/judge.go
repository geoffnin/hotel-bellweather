package editor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/embed"
	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Two first-pass readings of a line. Its tone comes from a hosted judge
// (decide.go), which only the editor calls, to place and check authored
// and AI-written lines. What a player's line is about comes from the
// local embedding model the server ships with, so the game can answer
// players without any service: the same matcher, with the threshold
// calibrated here, is the one a distributed server runs.

// AxisScore is where a line sits on one tone axis.
type AxisScore struct {
	Axis string `json:"axis"`
	// Probabilities of the five steps, -2 to 2.
	Probabilities []float64 `json:"probabilities"`
	// At is the weighted mean step, from -2 to 2.
	At         float64 `json:"at"`
	Confidence float64 `json:"confidence"`
}

// TopicMatch is what a player's line is about, by the local matcher: the
// cosine similarity of the line to each topic's closest ask.
type TopicMatch struct {
	// Topic is the best topic, and Score its similarity.
	Topic string  `json:"topic"`
	Score float64 `json:"score"`
	// Closest is the ask that scored it.
	Closest string `json:"closest"`
	// Others are the next topics, best first.
	Others []TopicScore `json:"others"`
	// Matched is set when Score reaches the threshold.
	Matched   bool    `json:"matched"`
	Threshold float64 `json:"threshold"`
}

type TopicScore struct {
	Topic string  `json:"topic"`
	Score float64 `json:"score"`
}

// Judgment is a first-pass reading of a line.
type Judgment struct {
	Topic *TopicMatch `json:"topic,omitempty"`
	Axes  []AxisScore `json:"axes"`
	Model string      `json:"model"`
}

// localModel is the embedding model the server matches lines with, loaded
// on first use. Tests replace it.
var localModel = sync.OnceValues(func() (dialogue.Embedder, error) {
	dir := embed.Locate()
	if dir == "" {
		return nil, errors.New("the topic matcher needs the local embedding model: run make model (or scripts/fetch-model.sh) in the repository")
	}
	return embed.Load(dir)
})

// modelName names the local model, which a threshold is calibrated on.
const modelName = "potion-base-8M"

// matcher builds a character's local topic matcher from its asks.
func matcher(p *worldpb.Profile) (*dialogue.Index, error) {
	model, err := localModel()
	if err != nil {
		return nil, err
	}
	var examples []dialogue.Example
	for _, a := range p.GetAsks() {
		for _, t := range a.GetSays() {
			examples = append(examples, dialogue.Example{Question: a.GetTopic(), Text: t.GetValue()})
		}
	}
	if len(examples) == 0 {
		return nil, errors.New("add asks first: example lines players might say about each topic")
	}
	ix := dialogue.NewIndex(model, examples)
	ix.Threshold = p.GetTopicThreshold()
	return ix, nil
}

func match(ix *dialogue.Index, line string) *TopicMatch {
	d := ix.Decide(line, nil)
	m := &TopicMatch{Threshold: round3(float64(ix.Threshold)), Others: []TopicScore{}}
	for i, c := range d.Candidates {
		if i == 0 {
			m.Topic, m.Score, m.Closest = c.Question, round3(float64(c.Score)), c.Example
			m.Matched = c.Question != "" && c.Score >= ix.Threshold
			continue
		}
		if len(m.Others) < 3 {
			m.Others = append(m.Others, TopicScore{c.Question, round3(float64(c.Score))})
		}
	}
	return m
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

// Match matches a player's line to one of a character's topics with the
// local matcher. It needs no service.
func (w *Workspace) Match(id, line string) (*TopicMatch, error) {
	_, p, err := w.profileOf(id)
	if err != nil {
		return nil, err
	}
	ix, err := matcher(p)
	if err != nil {
		return nil, err
	}
	return match(ix, line), nil
}

// Judge reads a line's tone on a character's axes with a hosted judge.
// player says the line is what a player says to the character rather than
// what the character says.
func (w *Workspace) Judge(ctx context.Context, d decider, id, text string, player bool) (*Judgment, error) {
	e, p, err := w.profileOf(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("there is nothing to judge")
	}
	who := cmpText(e.GetName(), id)
	speaker := "the character's line, as " + who + " says it"
	if player {
		speaker = "what the player says to " + who
	}
	q := Questions{Scales: map[string]Scale{}}
	for _, a := range p.GetAxes() {
		q.Scales["tone_"+a.GetId()] = Scale{Instructions: fmt.Sprintf("How %s or %s is %s?", a.GetLow(), a.GetHigh(), speaker), Levels: levels(a)}
	}
	ans, err := d.decide(ctx, text, q)
	if err != nil {
		return nil, err
	}
	out := &Judgment{Model: d.name}
	for _, a := range p.GetAxes() {
		s, ok := ans.Scales["tone_"+a.GetId()]
		if !ok || len(s.Probabilities) != 2*world.ToneSteps+1 {
			return nil, fmt.Errorf("%s gave no tone for %s", d.name, a.GetId())
		}
		out.Axes = append(out.Axes, AxisScore{Axis: a.GetId(), Probabilities: s.Probabilities, At: math.Round((s.Score-world.ToneSteps)*100) / 100, Confidence: s.Confidence})
	}
	return out, nil
}

// TestCase is one topic test sentence: what a player says, and the topic
// it must match, or none.
type TestCase struct {
	Says  string `json:"says"`
	Topic string `json:"topic"`
}

// CaseResult is how a test sentence went.
type CaseResult struct {
	TestCase
	Got     string  `json:"got"`
	Score   float64 `json:"score"`
	Closest string  `json:"closest"`
}

// Calibration is what a run of test sentences says about the threshold.
type Calibration struct {
	Results []CaseResult `json:"results"`
	Model   string       `json:"model"`
	// The scores of sentences that reached their own topic, and of
	// sentences that must match nothing.
	Match  []float64 `json:"match"`
	Reject []float64 `json:"reject"`
	// Wrong counts sentences whose best topic is another one, which no
	// threshold fixes; a threshold can only make them miss.
	Wrong int `json:"wrong"`
	// Suggested is the threshold with the fewest mistakes, in the middle
	// of the widest gap among those; Mistakes is how many it makes,
	// counting wrong ones.
	Suggested float64 `json:"suggested"`
	Mistakes  int     `json:"mistakes"`
}

// Calibrate runs a character's topic test sentences through the local
// matcher. The test sentences are never among what it matches against.
func (w *Workspace) Calibrate(id string, cases []TestCase) (*Calibration, error) {
	_, p, err := w.profileOf(id)
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, errors.New("add test sentences first")
	}
	ix, err := matcher(p)
	if err != nil {
		return nil, err
	}
	out := &Calibration{Results: []CaseResult{}, Model: modelName, Match: []float64{}, Reject: []float64{}}
	for _, c := range cases {
		m := match(ix, c.Says)
		out.Results = append(out.Results, CaseResult{TestCase: c, Got: m.Topic, Score: m.Score, Closest: m.Closest})
		switch {
		case c.Topic != "" && m.Topic == c.Topic:
			out.Match = append(out.Match, m.Score)
		case c.Topic != "":
			out.Wrong++
		default:
			out.Reject = append(out.Reject, m.Score)
		}
	}
	out.Suggested, out.Mistakes = suggest(out.Match, out.Reject)
	out.Mistakes += out.Wrong
	return out, nil
}

// levels names the five steps of an axis, lowest first.
func levels(a *worldpb.ToneAxis) []string {
	out := make([]string, 0, 2*world.ToneSteps+1)
	for step := int32(-world.ToneSteps); step <= world.ToneSteps; step++ {
		out = append(out, stepWords(a, step))
	}
	return out
}

// suggest picks the threshold with the fewest mistakes: a match below it
// is missed, a reject at or above it is let through. Of the thresholds
// that tie, it takes the middle of the widest gap between confidences.
func suggest(match, reject []float64) (float64, int) {
	points := append(append([]float64{0, 1}, match...), reject...)
	slices.Sort(points)
	points = slices.Compact(points)
	best, bestErr, bestGap := 0.0, math.MaxInt, -1.0
	// Candidates are the middle of each gap, plus the ends (gap 0, so a
	// middle wins a tie).
	for i := 0; i <= len(points); i++ {
		var t, gap float64
		switch i {
		case 0:
			t = 0
		case len(points):
			t = 1
		default:
			t, gap = (points[i-1]+points[i])/2, points[i]-points[i-1]
		}
		errs := 0
		for _, m := range match {
			if m < t {
				errs++
			}
		}
		for _, r := range reject {
			if r >= t {
				errs++
			}
		}
		if errs < bestErr || errs == bestErr && gap > bestGap {
			best, bestErr, bestGap = t, errs, gap
		}
	}
	return math.Round(best*1000) / 1000, bestErr
}

// TopicCases reads a character's topic test sentences from disk.
func (w *Workspace) TopicCases(id string) ([]TestCase, error) {
	if _, err := w.Entity(id); err != nil {
		return nil, err
	}
	cs, err := world.LoadTopicCases(w.root.Name(), id)
	if err != nil {
		return nil, err
	}
	out := []TestCase{}
	for _, c := range cs.GetCases() {
		out = append(out, TestCase{Says: c.GetSays().GetValue(), Topic: c.GetTopic()})
	}
	return out, nil
}

// SaveTopicCases writes a character's topic test sentences to disk.
func (w *Workspace) SaveTopicCases(id string, cases []TestCase) error {
	if _, err := w.Entity(id); err != nil {
		return err
	}
	msg := &worldpb.TopicCases{}
	for _, c := range cases {
		if strings.TrimSpace(c.Says) == "" {
			continue
		}
		if c.Topic != "" {
			if _, err := w.Entity(c.Topic); err != nil {
				return fmt.Errorf("a test sentence is about %q, which isn't an entity", c.Topic)
			}
		}
		msg.Cases = append(msg.Cases, &worldpb.TopicCase{Says: &worldpb.Text{Value: strings.TrimSpace(c.Says)}, Topic: c.Topic})
	}
	data, err := world.MarshalFile(msg)
	if err != nil {
		return err
	}
	file := world.TopicCasesFile(id)
	if err := w.root.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := w.root.WriteFile(tmp, data, 0o644); err != nil {
		_ = w.root.Remove(tmp)
		return err
	}
	return w.root.Rename(tmp, file)
}
