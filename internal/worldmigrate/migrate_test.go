package worldmigrate

import (
	"os"
	"path/filepath"
	"strings"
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

// v1 ids were unique per kind only. A world entity id that a v1 room already
// uses gets a suffix; a room and an item sharing an id stop the conversion.
func TestIDCollisions(t *testing.T) {
	copyV1 := func(t *testing.T, edit func(string) string) string {
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS("testdata/v1-observatory")); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "observatory.textproto")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		changed := edit(string(data))
		if changed == string(data) {
			t.Fatal("edit changed nothing")
		}
		if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	dir := copyV1(t, func(s string) string { return strings.ReplaceAll(s, `"quiet"`, `"world"`) })
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files[0].Data), `id: "world-2"`) {
		t.Fatalf("world entity id not made unique:\n%s", files[0].Data)
	}
	if err := Write(dir, files); err != nil {
		t.Fatal(err)
	}
	if _, err := world.Load(dir); err != nil {
		t.Fatal(err)
	}

	dir = copyV1(t, func(s string) string { return strings.Replace(s, `id: "coin"`, `id: "atrium"`, 1) })
	if _, _, err := V1ToV2(dir); err == nil || !strings.Contains(err.Error(), `id "atrium" is used by more than one`) {
		t.Fatalf("want a collision error, got %v", err)
	}
}

func TestWriteLeavesV1WorldOnFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/v1-observatory")); err != nil {
		t.Fatal(err)
	}
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	// A directory where a staged file must go makes the last write fail.
	blocker := filepath.Join(dir, files[len(files)-1].Path+".v2-tmp")
	if err := os.Mkdir(blocker, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, files); err == nil {
		t.Fatal("expected the write to fail")
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if _, _, err := V1ToV2(dir); err != nil {
		t.Fatalf("world should still be v1 and convertible: %v", err)
	}
	if err := Write(dir, files); err != nil {
		t.Fatal(err)
	}
	if _, _, err := V1ToV2(dir); err == nil || !strings.Contains(err.Error(), "already a v2 world") {
		t.Fatalf("second run: %v", err)
	}
}
