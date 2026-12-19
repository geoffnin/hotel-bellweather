package world

import (
	"strings"
	"testing"
)

// The clerk's profile loads, and the loader checks its tone matrix. The
// engine never reads a profile.
func TestProfilesAreChecked(t *testing.T) {
	const hotel = "../../worlds/hotel"
	if _, err := Load(hotel); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, old, new, want string }{
		{"a step too far", "at: 1\n      at: 1\n      at: 0\n      line: {\n        value: \"Of course.", "at: 3\n      at: 1\n      at: 0\n      line: {\n        value: \"Of course.", "steps run from -2 to 2"},
		{"too few steps", "at: 1\n      at: 1\n      at: 0\n      line: {\n        value: \"Of course.", "at: 1\n      at: 1\n      line: {\n        value: \"Of course.", "has 2 steps"},
		{"a topic that isn't an entity", "topic: \"key\"", "topic: \"spoon\"", "isn't an entity"},
		{"a greeting with a topic", "on: LINE_ON_GREETING\n      at", "on: LINE_ON_GREETING\n      topic: \"key\"\n      at", "has no topic"},
		{"two samples at one point", "at: -1\n      at: 1\n      at: 0", "at: 1\n      at: 1\n      at: 0", "same point"},
		{"two axes with one id", "id: \"warmth\"\n      low: \"annoyed\"", "id: \"formality\"\n      low: \"annoyed\"", "two tone axes called formality"},
		{"an axis without ends", "low: \"annoyed\"", "low: \"\"", "words for both ends"},
		{"an unknown line kind", "on: LINE_ON_GREETING\n      at", "on: 7\n      at", "line kind 7"},
		{"a threshold that isn't a number", "topic_threshold: 0.5", "topic_threshold: nan", "runs from 0 to 1"},
		{"a mood dial without ends", "low: \"hostile\"", "low: \"\"", "mood dial warmth needs words"},
		{"an influence from no dial", "mood: \"patience\"\n      weight: 1", "mood: \"temper\"\n      weight: 1", "isn't a mood dial"},
		{"an influence on no axis", "axis: \"formality\"", "axis: \"volume\"", "isn't a tone axis"},
		{"an influence too strong", "weight: -1", "weight: 3", "-2 to 2"},
		{"an axis resting off the scale", "high: \"formal\"\n      rest: 1", "high: \"formal\"\n      rest: 3", "rests at step 3"},
		{"a profile without speech", "speech: {\n    dialogue: \"dialogue/clerk.textproto\"\n  }\n", "", "needs speech"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string {
				if !strings.Contains(s, tc.old) {
					t.Fatalf("hotel has no %q", tc.old)
				}
				return strings.Replace(s, tc.old, tc.new, 1)
			})
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
