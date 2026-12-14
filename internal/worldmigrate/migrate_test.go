package worldmigrate

import (
	"os"
	"path/filepath"
	"testing"

	"hotel-bellweather/internal/world"
)

// The committed v2 observatory test world is exactly what the converter
// makes from its v1 original, and it loads.
func TestObservatoryConvertsToCommittedV2(t *testing.T) {
	files, notes, err := V1ToV2("testdata/v1-observatory")
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 {
		t.Fatalf("notes: %q", notes)
	}
	const committed = "../../tests/worlds/observatory"
	for _, f := range files {
		want, err := os.ReadFile(filepath.Join(committed, f.Path))
		if err != nil {
			t.Fatal(err)
		}
		if string(want) != string(f.Data) {
			t.Errorf("%s differs from the converter's output", f.Path)
		}
	}
	dir := t.TempDir()
	if err := Write(dir, files); err != nil {
		t.Fatal(err)
	}
	if _, err := world.Load(dir); err != nil {
		t.Fatal(err)
	}
}
