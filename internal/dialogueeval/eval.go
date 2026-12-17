// Package dialogueeval runs every NPC's test sentences through the dialogue
// matcher and scores the results, for CI and for tuning.
package dialogueeval

import (
	"fmt"
	"slices"
	"strings"

	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Verdict is how one test sentence went.
type Verdict string

const (
	// Right: the expected question answered, the expected clarification
	// asked, or an off-topic line not understood.
	Right Verdict = "right"
	// Wrong: a confident answer to the wrong question, or to a line the NPC
	// should not have understood. The worst outcome for a player.
	Wrong Verdict = "wrong"
	// Clarified: the NPC asked which question was meant when the line had
	// one clear answer. Mild.
	Clarified Verdict = "clarified"
	// Missed: the NPC did not understand a line it should have.
	Missed Verdict = "missed"
)

// Result is one test sentence and what the NPC did with it.
type Result struct {
	NPC  string
	Set  worldpb.CaseSet
	Says string
	// Want is the expected question, "clarify: a, b", or "" for off-topic.
	Want    string
	Turn    world.Turn
	Verdict Verdict
}

// Run evaluates every NPC that has a tests file in the world directory.
func Run(w *world.World, directory string) ([]Result, error) {
	var out []Result
	for _, id := range world.Keys(w.Speech) {
		tests, found, err := world.LoadDialogueTests(directory, id)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		npc := w.Speech[id]
		for i, c := range tests.GetCases() {
			says := c.GetSays().GetValue()
			if strings.TrimSpace(says) == "" || c.GetSet() == worldpb.CaseSet_CASE_SET_UNSPECIFIED {
				return nil, fmt.Errorf("%s: case %d needs says and a set", world.TestsFile(id), i+1)
			}
			for _, q := range append([]string{c.GetQuestion()}, c.GetClarifyBetween()...) {
				if q != "" && !npc.HasQuestion(q) {
					return nil, fmt.Errorf("%s: case %d names unknown question %q", world.TestsFile(id), i+1, q)
				}
			}
			r := Result{NPC: id, Set: c.GetSet(), Says: says, Want: c.GetQuestion(), Turn: npc.Respond(says, nil)}
			if len(c.GetClarifyBetween()) > 0 {
				r.Want = "clarify: " + strings.Join(c.GetClarifyBetween(), ", ")
			}
			r.Verdict = judge(c, r.Turn)
			out = append(out, r)
		}
	}
	return out, nil
}

func judge(c *worldpb.DialogueCase, t world.Turn) Verdict {
	switch {
	case len(c.GetClarifyBetween()) > 0:
		want, got := slices.Sorted(slices.Values(c.GetClarifyBetween())), slices.Sorted(slices.Values(t.Choices))
		if t.Outcome == dialogue.Clarify && slices.Equal(want, got) {
			return Right
		}
		if t.Outcome == dialogue.NotUnderstood {
			return Missed
		}
		return Wrong
	case c.GetQuestion() == "":
		if t.Outcome == dialogue.NotUnderstood {
			return Right
		}
		return Wrong
	}
	switch {
	case t.Outcome == dialogue.Answer && t.Question == c.GetQuestion():
		return Right
	case t.Outcome == dialogue.Answer:
		return Wrong
	case t.Outcome == dialogue.Clarify && slices.Contains(t.Choices, c.GetQuestion()):
		return Clarified
	case t.Outcome == dialogue.Clarify:
		return Wrong
	}
	return Missed
}

// Failed lists the regression cases that did not come out right.
func Failed(results []Result) []Result {
	var out []Result
	for _, r := range results {
		if r.Set == worldpb.CaseSet_CASE_SET_REGRESSION && r.Verdict != Right {
			out = append(out, r)
		}
	}
	return out
}

// Markdown renders a report: a table per NPC and set, then every sentence
// that did not come out right, with the matcher's best guesses.
func Markdown(results []Result) string {
	var b strings.Builder
	b.WriteString("## Dialogue eval\n\n")
	b.WriteString("| NPC | Set | Lines | Right | Wrong | Clarified | Missed |\n|---|---|---|---|---|---|---|\n")
	type key struct {
		npc string
		set worldpb.CaseSet
	}
	counts := map[key]map[Verdict]int{}
	var keys []key
	for _, r := range results {
		k := key{r.NPC, r.Set}
		if counts[k] == nil {
			counts[k] = map[Verdict]int{}
			keys = append(keys, k)
		}
		counts[k][r.Verdict]++
	}
	for _, k := range keys {
		c := counts[k]
		n := c[Right] + c[Wrong] + c[Clarified] + c[Missed]
		fmt.Fprintf(&b, "| %s | %s | %d | %s | %s | %d | %d |\n", k.npc, setName(k.set), n, pct(c[Right], n), pct(c[Wrong], n), c[Clarified], c[Missed])
	}
	var misses []Result
	for _, r := range results {
		if r.Verdict != Right {
			misses = append(misses, r)
		}
	}
	if len(misses) > 0 {
		b.WriteString("\n| NPC | Set | Player says | Expected | Verdict | Got | Best guesses |\n|---|---|---|---|---|---|---|\n")
		for _, r := range misses {
			want := r.Want
			if want == "" {
				want = "(not understood)"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", r.NPC, setName(r.Set), cell(r.Says), cell(want), r.Verdict, cell(got(r.Turn)), cell(guesses(r.Turn)))
		}
	}
	return b.String()
}

func setName(s worldpb.CaseSet) string {
	if s == worldpb.CaseSet_CASE_SET_REGRESSION {
		return "regression"
	}
	return "held out"
}

func pct(n, total int) string {
	if total == 0 {
		return "0"
	}
	return fmt.Sprintf("%d (%d%%)", n, n*100/total)
}

func got(t world.Turn) string {
	switch t.Outcome {
	case dialogue.Answer:
		return t.Question
	case dialogue.Clarify:
		return "clarify: " + strings.Join(t.Choices, ", ")
	}
	return "(not understood)"
}

func guesses(t world.Turn) string {
	if t.Layer == world.LayerPattern {
		return "phrasing pattern"
	}
	var parts []string
	for _, c := range t.Candidates[:min(3, len(t.Candidates))] {
		q := c.Question
		if q == "" {
			q = "near miss"
		}
		parts = append(parts, fmt.Sprintf("%s %.2f", q, c.Score))
	}
	return strings.Join(parts, ", ")
}

func cell(s string) string { return strings.ReplaceAll(s, "|", "\\|") }
