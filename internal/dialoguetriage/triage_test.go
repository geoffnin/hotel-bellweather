package dialoguetriage

import (
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"strings"
	"testing"
)

func turn(said string, layer telemetrypb.Layer, outcome telemetrypb.Outcome, nearest string, score float32) *telemetrypb.Event {
	t := &telemetrypb.DialogueTurn{Npc: "clerk", Said: said, Layer: layer, Outcome: outcome}
	if score > 0 {
		t.Candidates = []*telemetrypb.Candidate{{Question: nearest, Score: score}}
	}
	if outcome == telemetrypb.Outcome_OUTCOME_CLARIFIED {
		t.ClarifyBetween = []string{"key", "bell"}
	}
	return &telemetrypb.Event{Payload: &telemetrypb.Event_DialogueTurn{DialogueTurn: t}}
}

func TestReport(t *testing.T) {
	sim, none := telemetrypb.Layer_LAYER_SIMILARITY, telemetrypb.Outcome_OUTCOME_NOT_UNDERSTOOD
	b := NewBuilder()
	b.Add(turn("Where's the loo?", sim, none, "place", 0.40))
	b.Add(turn("wheres the loo", sim, none, "place", 0.40))
	b.Add(turn("do you sell pizza", sim, none, "who", 0.10))
	b.Add(turn("key or bell", sim, telemetrypb.Outcome_OUTCOME_CLARIFIED, "key", 0.6))
	b.Add(turn("you work here?", sim, telemetrypb.Outcome_OUTCOME_ANSWERED, "place", 0.47))
	b.Add(turn("where is the key", telemetrypb.Layer_LAYER_PATTERN, telemetrypb.Outcome_OUTCOME_ANSWERED, "", 0))
	b.Add(&telemetrypb.Event{})
	r := b.Report()
	if r.Turns != 6 || r.Patterns != 1 || len(r.Misses) != 3 || len(r.Weakest) != 1 {
		t.Fatalf("grouping: %+v", r)
	}
	if r.Misses[0].Count != 2 || r.Misses[0].Normalized != "where is the loo" {
		t.Fatalf("the two loo lines should group first: %+v", r.Misses[0])
	}
	if got := r.Misses[0].Suggestion(0.45); !strings.Contains(got, "example to place") {
		t.Fatalf("a near line should be suggested as an example: %s", got)
	}
	md := r.Markdown(0.45, 50)
	for _, want := range []string{"6 turns (clerk 6)", "Where's the loo?", "new question", "you work here?"} {
		if !strings.Contains(md, want) {
			t.Fatalf("report lacks %q:\n%s", want, md)
		}
	}
}
