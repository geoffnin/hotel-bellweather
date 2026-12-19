package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Filling the matrix: the author writes anchors at a few points, and an AI
// writes the points between them, each from the profile and the anchors
// nearest it. Every written line is then judged for tone, and its fit says
// how sure the judge is that the line sits where it was written for, so
// the editor can put the doubtful ones to the author.

// FillRequest asks for lines at points of one topic.
type FillRequest struct {
	Entity string    `json:"entity"`
	On     string    `json:"on"`
	Topic  string    `json:"topic"`
	Points [][]int32 `json:"points"`
}

// Filled is one line written for a point, with how well it fits there.
type Filled struct {
	At   []int32         `json:"at"`
	Text json.RawMessage `json:"text"`
	Fit  float64         `json:"fit"`
	Axes []AxisScore     `json:"axes,omitempty"`
	// Error says why the line couldn't be judged; its fit is then 0.
	Error string `json:"error,omitempty"`
}

// maxFill caps the points of one fill: one 5×5 view.
const maxFill = 25

// distance is how far apart two points are, in steps.
func distance(a, b []int32) float64 {
	d := 0.0
	for i := range min(len(a), len(b)) {
		d += float64((a[i] - b[i]) * (a[i] - b[i]))
	}
	return math.Sqrt(d)
}

// fit is the lowest probability, over the axes, of a point's step: how
// sure the judge is that a line sits at that point.
func fit(axes []AxisScore, at []int32) float64 {
	f := 1.0
	for i, a := range axes {
		if i < len(at) && len(a.Probabilities) == 5 {
			f = min(f, a.Probabilities[at[i]+2])
		}
	}
	return math.Round(f*1000) / 1000
}

// Fill writes lines for points of a character's matrix and judges them.
func (w *Workspace) Fill(ctx context.Context, wr writer, d decider, req FillRequest) ([]Filled, error) {
	e, p, err := w.profileOf(req.Entity)
	if err != nil {
		return nil, err
	}
	if len(req.Points) == 0 || len(req.Points) > maxFill {
		return nil, fmt.Errorf("fill 1 to %d points at a time, not %d", maxFill, len(req.Points))
	}
	on := worldpb.LineOn(worldpb.LineOn_value[req.On])
	type anchor struct {
		at   []int32
		line string
	}
	var anchors []anchor
	for _, s := range p.GetSamples() {
		if s.GetAnchor() && s.GetOn() == on && s.GetTopic() == req.Topic {
			if l := strings.TrimSpace(s.GetLine().GetValue()); l != "" {
				anchors = append(anchors, anchor{s.GetAt(), l})
			} else if i := strings.TrimSpace(s.GetInstruction().GetValue()); i != "" {
				anchors = append(anchors, anchor{s.GetAt(), "(described, not yet written) " + i})
			}
		}
	}
	if len(anchors) == 0 {
		return nil, errors.New("write an anchor for this topic first: the lines between anchors are written from them")
	}
	for _, pt := range req.Points {
		if err := checkPoint(p, pt); err != nil {
			return nil, err
		}
	}
	var b strings.Builder
	b.WriteString(characterBrief(e, p))
	b.WriteString("\nTone axes (five steps each):\n" + axesBrief(p.GetAxes()))
	fmt.Fprintf(&b, "\nThe author's anchor lines for the %s, with where each sits:\n", sampleSubject(on, req.Topic))
	for _, a := range anchors {
		fmt.Fprintf(&b, "- [%s] %s\n", pointWords(p.GetAxes(), a.at), a.line)
	}
	b.WriteString("\nWrite one line for each point below. Each says what the nearest anchors say, moved to that point's tone. Keep the facts of the anchors; change only the manner.\n")
	for i, pt := range req.Points {
		near := slices.Clone(anchors)
		slices.SortFunc(near, func(x, y anchor) int { return int(math.Copysign(1, distance(x.at, pt)-distance(y.at, pt))) })
		fmt.Fprintf(&b, "%d. %s (nearest anchor: %s)\n", i+1, pointWords(p.GetAxes(), pt), pointWords(p.GetAxes(), near[0].at))
	}
	system := "You write lines for a character in a multiplayer text adventure, filling in a matrix of tones between the author's anchor lines. Lines are what the character says aloud, in their voice. " +
		"Rules: stay in character; one to three short sentences; present tense; never name game commands or syntax; never tell players what they feel or decide; keep {entity_id} marks the anchors use. Text without quotation marks is speech. " +
		fmt.Sprintf(`Reply with JSON only: {"lines": ["line for point 1", ...]}, exactly %d lines in order.`, len(req.Points))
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
	if len(got.Lines) != len(req.Points) {
		return nil, fmt.Errorf("the model wrote %d lines for %d points", len(got.Lines), len(req.Points))
	}
	when := w.now().UTC().Format(time.RFC3339)
	out := make([]Filled, len(req.Points))
	for i, pt := range req.Points {
		l := strings.TrimSpace(got.Lines[i])
		raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(&worldpb.Text{Value: l, Provenance: &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_AI, Author: wr.model + " (world editor)", ChangedAt: when}})
		if err != nil {
			return nil, err
		}
		out[i] = Filled{At: pt, Text: raw}
		if l == "" {
			out[i].Error = "the model left this point empty"
			continue
		}
		j, err := w.Judge(ctx, d, req.Entity, l, false)
		if err != nil {
			out[i].Error = err.Error()
			continue
		}
		if !sameAxes(j.Axes, p.GetAxes()) {
			out[i].Error = "the tone axes changed while this line was written; fill it again"
			continue
		}
		out[i].Axes, out[i].Fit = j.Axes, fit(j.Axes, pt)
	}
	return out, nil
}

// sameAxes reports whether a judgment scored the axes the line was
// written for, in the same order.
func sameAxes(got []AxisScore, want []*worldpb.ToneAxis) bool {
	if len(got) != len(want) {
		return false
	}
	for i, a := range want {
		if got[i].Axis != a.GetId() {
			return false
		}
	}
	return true
}
