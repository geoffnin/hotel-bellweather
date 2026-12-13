package dialogue

import (
	"slices"
	"strings"
	"unicode"
)

// Embedder turns a sentence into a unit-length vector; embed.Model is one.
type Embedder interface {
	Embed(sentence string) []float32
}

// Example is one sentence a player might say. Question is the question it
// belongs to, or "" for a near miss: a sentence no question should answer.
type Example struct {
	Question string
	Text     string
}

// Defaults for Index.Threshold and Index.Margin, tuned on the clerk's eval.
const (
	DefaultThreshold = 0.45
	DefaultMargin    = 0.03
)

// Index matches a player's line to questions by meaning: each question
// scores the cosine similarity of its closest example.
type Index struct {
	embed     Embedder
	examples  []Example
	vectors   [][]float32
	Threshold float32
	Margin    float32
}

// NewIndex embeds every example once, up front.
func NewIndex(e Embedder, examples []Example) *Index {
	ix := &Index{embed: e, examples: examples, Threshold: DefaultThreshold, Margin: DefaultMargin}
	for _, ex := range examples {
		ix.vectors = append(ix.vectors, e.Embed(Normalize(ex.Text)))
	}
	return ix
}

// Outcome is what the NPC does with a line.
type Outcome int

const (
	NotUnderstood Outcome = iota
	Answer
	Clarify
)

// Candidate is a question's best score for a line. Question is "" for the
// near misses taken together.
type Candidate struct {
	Question string
	Score    float32
	Example  string
}

// Decision is the matcher's verdict, with the evidence for logs and evals.
type Decision struct {
	Outcome Outcome
	// Question is set when the outcome is Answer.
	Question string
	// Choices are the questions to ask between when the outcome is Clarify.
	Choices []string
	// Candidates are every question's best score, best first.
	Candidates []Candidate
	Normalized string
}

// Decide matches a line against the questions that eligible allows (nil
// allows all). A line is answered when its best question scores at least
// Threshold and beats the runner-up by at least Margin; within Margin of
// each other, the NPC asks which was meant. A line closest to a near miss,
// or scoring below Threshold, is not understood.
func (ix *Index) Decide(line string, eligible func(question string) bool) Decision {
	d := Decision{Normalized: Normalize(line)}
	v := ix.embed.Embed(d.Normalized)
	best := map[string]int{}
	for i, ex := range ix.examples {
		if ex.Question != "" && eligible != nil && !eligible(ex.Question) {
			continue
		}
		score := dot(v, ix.vectors[i])
		if j, ok := best[ex.Question]; !ok || score > d.Candidates[j].Score {
			if !ok {
				best[ex.Question] = len(d.Candidates)
				d.Candidates = append(d.Candidates, Candidate{})
			}
			d.Candidates[best[ex.Question]] = Candidate{ex.Question, score, ex.Text}
		}
	}
	slices.SortStableFunc(d.Candidates, func(a, b Candidate) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		return strings.Compare(a.Question, b.Question)
	})
	if len(d.Candidates) == 0 || d.Candidates[0].Score < ix.Threshold || d.Candidates[0].Question == "" {
		return d
	}
	top := d.Candidates[0]
	for _, c := range d.Candidates[1:] {
		if c.Question == "" {
			continue
		}
		if c.Score >= ix.Threshold && top.Score-c.Score < ix.Margin {
			d.Outcome, d.Choices = Clarify, []string{top.Question, c.Question}
			return d
		}
		break
	}
	d.Outcome, d.Question = Answer, top.Question
	return d
}

func dot(a, b []float32) float32 {
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

var (
	apostrophes = strings.NewReplacer("'", "", "’", "", "‘", "", "`", "")
	// Chat shorthand players type, spelled out so the model knows the word.
	shorthand = map[string]string{
		"u": "you", "ur": "your", "r": "are", "ya": "you", "pls": "please", "plz": "please",
		//nolint:misspell // The typo is the point: players type it.
		"teh": "the", "wat": "what", "wut": "what", "whats": "what is", "wheres": "where is",
		"whos": "who is", "hows": "how is", "thx": "thanks", "abt": "about", "w": "with",
	}
)

// Normalize lowercases a line, drops apostrophes ("where's" becomes
// "wheres", as players often type it anyway) and other punctuation, and
// spells out common chat shorthand.
func Normalize(line string) string {
	words := strings.FieldsFunc(apostrophes.Replace(strings.ToLower(line)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i, w := range words {
		if full, ok := shorthand[w]; ok {
			words[i] = full
		}
	}
	return strings.Join(words, " ")
}
