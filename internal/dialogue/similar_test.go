package dialogue

import (
	"math"
	"testing"
)

// fixed maps whole normalized sentences to unit vectors at chosen angles, so
// cosine scores are exact.
type fixed map[string][]float32

func (f fixed) Embed(s string) []float32 { return f[s] }

func unit(score float64) []float32 {
	return []float32{float32(score), float32(math.Sqrt(1 - score*score))}
}

func TestDecide(t *testing.T) {
	e := fixed{
		"line": {1, 0},
		"a":    unit(0.46), "b": unit(0.44), "c": unit(0.30), "miss": unit(0.50),
	}
	cases := []struct {
		name     string
		examples []Example
		want     Outcome
	}{
		{"clear answer", []Example{{"a", "a"}, {"c", "c"}}, Answer},
		{"runner-up below threshold but within margin clarifies", []Example{{"a", "a"}, {"b", "b"}}, Clarify},
		{"top below threshold", []Example{{"c", "c"}}, NotUnderstood},
		{"near miss wins", []Example{{"a", "a"}, {"", "miss"}}, NotUnderstood},
	}
	for _, c := range cases {
		d := NewIndex(e, c.examples).Decide("line", nil)
		if d.Outcome != c.want {
			t.Errorf("%s: got %v want %v (%+v)", c.name, d.Outcome, c.want, d.Candidates)
		}
	}
}
