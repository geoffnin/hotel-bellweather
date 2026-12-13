// Package dialoguetriage turns logged dialogue turns into an authoring to-do
// list: lines NPCs did not understand or had to clarify, grouped and counted,
// each with the nearest question and a suggested fix, plus the weakest lines
// that were answered by meaning, to spot-check for confident wrong answers.
package dialoguetriage

import (
	"fmt"
	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"sort"
	"strings"
)

// NearBand is how far below the threshold a nearest question still counts as
// "nearly understood": such lines are probably new examples for it.
const NearBand = 0.10

// Line is one distinct normalized line an NPC heard, with how often.
type Line struct {
	World                 string // Fingerprint of the world version that heard it.
	NPC, Normalized, Said string // Said is the first raw form seen.
	Outcome               telemetrypb.Outcome
	Count                 int
	Nearest               string // Best-scoring question ("" for a near miss or none).
	Score                 float32
	Between               []string // For clarified lines.
}

// Suggestion says what an author should probably do about a line.
func (l Line) Suggestion(threshold float32) string {
	switch {
	case l.Outcome == telemetrypb.Outcome_OUTCOME_CLARIFIED:
		return "if one of " + strings.Join(l.Between, ", ") + " is meant, add it as an example there or a near miss on the others"
	case l.Outcome == telemetrypb.Outcome_OUTCOME_ANSWERED:
		return "check the answer is right; if not, add it as a near miss on " + l.Nearest
	case l.Nearest != "" && l.Score >= threshold-NearBand:
		return "add as an example to " + l.Nearest + " if that is what was meant"
	default:
		return "new question, a fact, or an in-character don't-know line"
	}
}

// Report holds the grouped lines.
type Report struct {
	Turns    int
	Misses   []Line // Not understood or clarified, most frequent first.
	Weakest  []Line // Answered by meaning, lowest score first.
	ByNPC    map[string]int
	Patterns int // Turns decided by an authored phrasing.
}

// Builder groups turns as they are read.
type Builder struct {
	lines map[string]*Line
	r     Report
}

func NewBuilder() *Builder {
	return &Builder{lines: map[string]*Line{}, r: Report{ByNPC: map[string]int{}}}
}

// Add records one event; events that are not dialogue turns are skipped.
func (b *Builder) Add(e *telemetrypb.Event) {
	t := e.GetDialogueTurn()
	if t == nil {
		return
	}
	b.r.Turns++
	b.r.ByNPC[t.GetNpc()]++
	if t.GetLayer() == telemetrypb.Layer_LAYER_PATTERN {
		b.r.Patterns++
		return
	}
	normalized := t.GetNormalized()
	if normalized == "" {
		normalized = dialogue.Normalize(t.GetSaid())
	}
	// Lines from different world versions are kept apart: a fix may have changed the answer.
	key := e.GetWorldFingerprint() + "\x00" + t.GetNpc() + "\x00" + t.GetOutcome().String() + "\x00" + normalized
	l, ok := b.lines[key]
	if !ok {
		l = &Line{World: e.GetWorldFingerprint(), NPC: t.GetNpc(), Normalized: normalized, Said: t.GetSaid(), Outcome: t.GetOutcome(), Between: t.GetClarifyBetween()}
		if c := t.GetCandidates(); len(c) > 0 {
			l.Nearest, l.Score = c[0].GetQuestion(), c[0].GetScore()
		}
		b.lines[key] = l
	}
	l.Count++
}

// Report sorts and returns what was gathered.
func (b *Builder) Report() Report {
	r := b.r
	r.Misses, r.Weakest = nil, nil
	for _, l := range b.lines {
		if l.Outcome == telemetrypb.Outcome_OUTCOME_ANSWERED {
			r.Weakest = append(r.Weakest, *l)
		} else {
			r.Misses = append(r.Misses, *l)
		}
	}
	sort.Slice(r.Misses, func(i, j int) bool {
		a, b := r.Misses[i], r.Misses[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.NPC != b.NPC {
			return a.NPC < b.NPC
		}
		if a.Normalized != b.Normalized {
			return a.Normalized < b.Normalized
		}
		return a.World < b.World
	})
	sort.Slice(r.Weakest, func(i, j int) bool {
		a, b := r.Weakest[i], r.Weakest[j]
		if a.Score != b.Score {
			return a.Score < b.Score
		}
		if a.Normalized != b.Normalized {
			return a.Normalized < b.Normalized
		}
		return a.World < b.World
	})
	return r
}

// Markdown renders the report, listing at most limit lines per table.
func (r Report) Markdown(threshold float32, limit int) string {
	var s strings.Builder
	npcs := make([]string, 0, len(r.ByNPC))
	for n := range r.ByNPC {
		npcs = append(npcs, n)
	}
	sort.Strings(npcs)
	parts := make([]string, len(npcs))
	for i, n := range npcs {
		parts[i] = fmt.Sprintf("%s %d", n, r.ByNPC[n])
	}
	fmt.Fprintf(&s, "## Dialogue triage\n\n%d turns (%s); %d matched an authored phrasing.\n\n", r.Turns, strings.Join(parts, ", "), r.Patterns)
	cell := func(text string) string {
		return strings.NewReplacer("|", "\\|", "\r\n", " ", "\r", " ", "\n", " ").Replace(text)
	}
	table := func(title string, lines []Line) {
		fmt.Fprintf(&s, "### %s (%d distinct)\n\n", title, len(lines))
		if len(lines) == 0 {
			s.WriteString("None.\n\n")
			return
		}
		s.WriteString("| Times | World | NPC | Line | Outcome | Nearest | Score | Suggestion |\n|---:|---|---|---|---|---|---:|---|\n")
		for i, l := range lines {
			if i == limit {
				fmt.Fprintf(&s, "\n%d more not shown.\n", len(lines)-limit)
				break
			}
			nearest := l.Nearest
			if nearest == "" && l.Score > 0 {
				nearest = "(near miss / off topic)"
			}
			outcome := strings.ToLower(strings.TrimPrefix(l.Outcome.String(), "OUTCOME_"))
			world := l.World
			if len(world) > 8 {
				world = world[:8]
			}
			fmt.Fprintf(&s, "| %d | %s | %s | %s | %s | %s | %.2f | %s |\n", l.Count, world, l.NPC, cell(l.Said), outcome, nearest, l.Score, l.Suggestion(threshold))
		}
		s.WriteString("\n")
	}
	table("Not understood or clarified", r.Misses)
	table("Answered by meaning, weakest first (check for wrong answers)", r.Weakest)
	return s.String()
}
