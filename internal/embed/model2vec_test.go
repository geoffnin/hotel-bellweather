package embed

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestWords checks the BERT normalization and splitting without a model.
func TestWords(t *testing.T) {
	for in, want := range map[string][]string{
		"Where's the KEY?":  {"where", "'", "s", "the", "key", "?"},
		"naïve  café\tbell": {"naive", "cafe", "bell"},
		"a\u0000b\u200bc":   {"abc"},
		"$5 <tag> a_b":      {"$", "5", "<", "tag", ">", "a", "_", "b"},
		"東京 hotel":          {"東", "京", "hotel"},
		"   ":               nil,
		"“quoted” — dash…":  {"“", "quoted", "”", "—", "dash", "…"},
	} {
		if got := Words(in); !slices.Equal(got, want) {
			t.Errorf("Words(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMatchesReferenceImplementation compares tokens and vectors with the
// Python model2vec package's output for the pinned model, saved in
// testdata/golden.json. It needs the model (scripts/fetch-model.sh).
func TestMatchesReferenceImplementation(t *testing.T) {
	m := load(t)
	data, err := os.ReadFile(filepath.Join("testdata", "golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Sentences []struct {
			Text   string    `json:"text"`
			Tokens []string  `json:"tokens"`
			Vector []float64 `json:"vector"`
		} `json:"sentences"`
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	for _, s := range golden.Sentences {
		if got := m.Tokens(s.Text); !slices.Equal(got, s.Tokens) && (len(got) != 0 || len(s.Tokens) != 0) {
			t.Errorf("Tokens(%q) = %q, want %q", s.Text, got, s.Tokens)
		}
		got := m.Embed(s.Text)
		if len(got) != len(s.Vector) {
			t.Fatalf("Embed(%q) has %d dimensions, want %d", s.Text, len(got), len(s.Vector))
		}
		for i := range got {
			if math.Abs(float64(got[i])-s.Vector[i]) > 1e-5 {
				t.Errorf("Embed(%q)[%d] = %v, want %v", s.Text, i, got[i], s.Vector[i])
				break
			}
		}
	}
}

func load(t testing.TB) *Model {
	t.Helper()
	dir := Locate()
	if dir == "" {
		t.Skip("no model: run scripts/fetch-model.sh or set BELLWEATHER_MODEL")
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func BenchmarkEmbed(b *testing.B) {
	m := load(b)
	for b.Loop() {
		m.Embed("um do you happen to know where the brass key ended up")
	}
}
