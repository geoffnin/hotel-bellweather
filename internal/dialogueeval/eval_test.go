package dialogueeval

import (
	"hotel-bellweather/internal/embed"
	"hotel-bellweather/internal/world"
	"testing"
)

// A shipping world's regression sentences must all reach their questions.
// The hotel's clerk uses topic lines, so Kings Road's steward is the one
// with sentences.
// CI fetches the model; without it locally the test is skipped.
func TestShippingWorldRegressions(t *testing.T) {
	dir := embed.Locate()
	if dir == "" {
		t.Skip("no embedding model: run scripts/fetch-model.sh")
	}
	m, err := embed.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.LoadWith("../../tests/worlds/kings-road-v2", m)
	if err != nil {
		t.Fatal(err)
	}
	results, err := Run(w, "../../tests/worlds/kings-road-v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("no test sentences found")
	}
	for _, r := range Failed(results) {
		t.Errorf("%s: %q want %q, got %s", r.NPC, r.Says, r.Want, r.Verdict)
	}
}
