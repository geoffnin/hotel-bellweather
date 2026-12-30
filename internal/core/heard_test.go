package core

import (
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// A name heard from one person lets the party call another by it: shown
// the glove, the maid names Mr. Voss, and "voss" then reaches the manager,
// who still goes by "the manager" until he gives his name himself.
func TestNamesHeardFromOthers(t *testing.T) {
	g, _, err := Load(std, "testdata/heard", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ann := g.Join("Ann")
	bo := g.Join("Bo")
	heard(g)
	run := func(p Entity, line string) map[Entity]string {
		t.Helper()
		g.Command(p, line)
		return heard(g)
	}

	h := run(ann, "say voss, are you there?")
	expect(t, h[bo], `Ann says, "voss, are you there?"`)
	if h[ann] != "" {
		t.Errorf("the speaker heard their own words: %q", h[ann])
	}
	expect(t, run(ann, "ask maid about voss")[ann], "I just do the linen.")
	expect(t, run(ann, "take glove")[ann], "You take a leather glove.")
	h = run(ann, "show maid glove")
	expect(t, h[ann], "That's Mr. Voss's.")
	expect(t, h[ann], "New name: Mr. Voss (the manager).")
	if _, ok := g.VocabPane(bo).Targets["mr. voss"]; !ok {
		t.Error("the new name isn't in the vocabulary")
	}

	// The name works for the whole party, as a person and as a topic.
	h = run(bo, "ask voss about the glove")
	expect(t, h[ann], "Bo asks the manager about the glove.")
	expect(t, h[bo], "I must have dropped it on the lawn.")
	expect(t, run(bo, "ask maid about voss")[bo], "He keeps to his office.")
	expect(t, run(ann, "say to mr. voss good evening")[bo], `Ann says to the manager, "good evening"`)
	// Hearing it again teaches nothing new.
	expect(t, run(ann, "show glove to maid")[ann], "That's Mr. Voss's.")
	if s := run(ann, "show glove to maid")[ann]; strings.Contains(s, "New name") {
		t.Errorf("the name was taught twice: %q", s)
	}
	// A line that names someone already known by that name still makes
	// them a topic, without a "New name" note.
	h = run(ann, "ask maid about the cook")
	expect(t, h[ann], "Mrs. Hale feeds us all.")
	if strings.Contains(h[ann], "New name") {
		t.Errorf("a name already known was taught: %q", h[ann])
	}
	if known, _ := g.Get("world", "Topics", "known").([]any); !slices.Contains(known, any("cook")) {
		t.Errorf("the cook isn't a topic: %v", known)
	}
	// He takes the name only when he gives it.
	expect(t, run(bo, "ask voss who are you")[bo], "The manager: Voss. I run this house.")
	expect(t, run(bo, "ask voss about the glove")[bo], "Mr. Voss: Mine.")
}
