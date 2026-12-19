package editor

import (
	"context"
	"strings"
	"testing"
)

// fakeWriter answers every call with reply and records the prompts.
func fakeWriter(t *testing.T, reply string) *[]string {
	t.Helper()
	var prompts []string
	old := pickWriter
	pickWriter = func(string) (writer, string, error) {
		return writer{provider: "fake", model: "m", call: func(_ context.Context, system, user string) (string, error) {
			prompts = append(prompts, user)
			return reply, nil
		}}, "../..", nil
	}
	t.Cleanup(func() { pickWriter = old })
	return &prompts
}

// TestAssistTriesEachProposal flags the clerk's fallback to "we need a
// room": a proposal that adds a topic is tried on a copy and shows the new
// reply; one that names a missing topic says why it can't be used; the
// working copy is untouched.
func TestAssistTriesEachProposal(t *testing.T) {
	w := open(t, hotel(t))
	prompts := fakeWriter(t, `{"diagnosis": "Nothing named a room.",
	 "proposals": [
	  {"title": "Add a vacancy topic", "why": "Players will ask for a room.",
	   "new_topics": [{"id": "vacancy", "name": "a room for the night", "aliases": ["room", "rooms", "vacancy"]}],
	   "new_lines": [{"topic": "vacancy", "text": "Full up, I'm afraid. Every key but the {key} is out.", "tones": ["ask"]}]},
	  {"title": "Broken", "new_lines": [{"topic": "nowhere", "text": "Hm."}]}
	 ]}`)
	before := w.Revision()
	res, err := w.Assist(context.Background(), assistRequest{
		talkRequest: talkRequest{NPC: "clerk", Typed: []string{"talk clerk", "ask clerk hi, we need a room for the night. Do you have any?"}},
		File:        clerkFile, Turn: 1, Note: "He should say they're full.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(*prompts) != 1 || !strings.Contains((*prompts)[0], "THE AUTHOR FLAGGED") || !strings.Contains((*prompts)[0], "they're full") || !strings.Contains((*prompts)[0], "no topic matched") {
		t.Fatalf("prompt: %s", (*prompts)[0])
	}
	if res.Diagnosis == "" || len(res.Proposals) != 2 || res.Model != "fake/m" {
		t.Fatalf("%+v", res)
	}
	good, bad := res.Proposals[0], res.Proposals[1]
	if good.Problem != "" || !strings.Contains(good.Reply, "Full up") || len(good.Entities) != 1 || !strings.Contains(string(good.Dialogue), "Full up") {
		t.Fatalf("good: %+v", good)
	}
	if !strings.Contains(string(good.Dialogue), "ORIGIN_AI") {
		t.Fatal("proposed text is marked as AI-written")
	}
	if bad.Problem == "" {
		t.Fatalf("bad: %+v", bad)
	}
	if w.Revision() != before {
		t.Fatal("trying proposals must not change the working copy")
	}
}

func TestProbeFindsGaps(t *testing.T) {
	w := open(t, hotel(t))
	fakeWriter(t, `{"lines": [{"typed": "ask clerk do you have a room for tonight", "why": "a bed"}, {"typed": "ask clerk about the key", "why": "the puzzle"}]}`)
	res, err := w.Probe(context.Background(), probeRequest{talkRequest: talkRequest{NPC: "clerk"}, File: clerkFile})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 2 || res.Lines[0].Gap != "no topic" || res.Lines[1].Gap != "" || res.Lines[1].Reply == "" {
		t.Fatalf("%+v", res.Lines)
	}
}

// TestAssistAliases puts words for a topic the proposal adds on that topic,
// so the preview hears them, and refuses words for an entity that isn't
// there.
func TestAssistAliases(t *testing.T) {
	w := open(t, hotel(t))
	fakeWriter(t, `{"diagnosis": "d", "proposals": [
	  {"title": "Vacancy", "new_topics": [{"id": "vacancy", "name": "a room for the night"}],
	   "new_aliases": [{"topic": "vacancy", "words": ["bed"]}],
	   "new_lines": [{"topic": "vacancy", "text": "Full up, I'm afraid."}]},
	  {"title": "Ghost", "new_aliases": [{"topic": "nobody", "words": ["ghost"]}]}
	 ]}`)
	res, err := w.Assist(context.Background(), assistRequest{
		talkRequest: talkRequest{NPC: "clerk", Typed: []string{"talk clerk", "ask clerk about a bed"}},
		File:        clerkFile, Turn: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	good, bad := res.Proposals[0], res.Proposals[1]
	if good.Problem != "" || !strings.Contains(good.Reply, "Full up") || len(good.Aliases) != 0 || !strings.Contains(string(good.Entities[0]), "bed") {
		t.Fatalf("good: %+v", good)
	}
	if !strings.Contains(bad.Problem, "nobody") {
		t.Fatalf("bad: %+v", bad)
	}
}
