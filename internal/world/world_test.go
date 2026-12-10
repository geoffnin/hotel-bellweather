package world

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentWorldDirectories(t *testing.T) {
	w, err := Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	hotel, err := Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	if w.Entry != "atrium" || hotel.Entry != "foyer" || w.Fingerprint == hotel.Fingerprint {
		t.Fatal("content not isolated")
	}
	again, err := Load("../../tests/worlds/observatory")
	if err != nil || again.Fingerprint != w.Fingerprint {
		t.Fatal("unstable fingerprint", err)
	}
}
func TestInvalidWorldsFailBeforeListening(t *testing.T) {
	for _, variant := range []string{"missing-exit", "unknown-flag", "escape"} {
		t.Run(variant, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{"world.json", "car.json", "observatory.json"} {
				data, err := os.ReadFile(filepath.Join("../../tests/worlds/observatory", name))
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if variant == "escape" {
				outside := filepath.Join(t.TempDir(), "external.json")
				_ = os.WriteFile(outside, []byte(`{}`), 0600)
				_ = os.Remove(filepath.Join(dir, "observatory.json"))
				if err := os.Symlink(outside, filepath.Join(dir, "observatory.json")); err != nil {
					t.Fatal(err)
				}
			} else {
				path := filepath.Join(dir, "observatory.json")
				data, _ := os.ReadFile(path)
				var area Area
				_ = json.Unmarshal(data, &area)
				r := area.Rooms["atrium"]
				e := r.Exits["north"]
				if variant == "missing-exit" {
					e.To = "missing"
				} else {
					e.Requires = "missing"
				}
				r.Exits["north"] = e
				data, _ = json.Marshal(area)
				_ = os.WriteFile(path, data, 0600)
			}
			if _, err := Load(dir); err == nil {
				t.Fatal("invalid content accepted")
			} else if variant == "escape" && !strings.Contains(err.Error(), "escapes") {
				t.Fatal(err)
			}
		})
	}
}
