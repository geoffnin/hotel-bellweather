package core

import (
	"io"
	"log/slog"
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

	expect(t, run(ann, "say voss, are you there?")[ann], `You say, "voss, are you there?"`)
	expect(t, run(ann, "ask maid about voss")[ann], "I just do the linen.")
	expect(t, run(ann, "take glove")[ann], "You take a leather glove.")
	h := run(ann, "show maid glove")
	expect(t, h[ann], "That's Mr. Voss's.")
	expect(t, h[ann], "New name: Mr. Voss (the manager).")
	if _, ok := g.VocabPane(bo).Targets["mr. voss"]; !ok {
		t.Error("the new name isn't in the vocabulary")
	}

	// The name works for the whole party, as a person and as a topic.
	h = run(bo, "ask voss about the glove")
	expect(t, h[bo], "You ask the manager about the glove.")
	expect(t, h[bo], "I must have dropped it on the lawn.")
	expect(t, run(bo, "ask maid about voss")[bo], "He keeps to his office.")
	expect(t, run(ann, "say to mr. voss good evening")[ann], `You say to the manager, "good evening"`)
	// Hearing it again teaches nothing new.
	expect(t, run(ann, "show glove to maid")[ann], "That's Mr. Voss's.")
	if s := run(ann, "show glove to maid")[ann]; strings.Contains(s, "New name") {
		t.Errorf("the name was taught twice: %q", s)
	}
	// He takes the name only when he gives it.
	expect(t, run(bo, "ask voss who are you")[bo], "The manager: Voss. I run this house.")
	expect(t, run(bo, "ask voss about the glove")[bo], "Mr. Voss: Mine.")
}
