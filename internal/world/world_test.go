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
			if err := os.CopyFS(dir, os.DirFS("../../tests/worlds/observatory")); err != nil {
				t.Fatal(err)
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

func TestArchivedContentRestoresTheSameWorld(t *testing.T) {
	w, err := Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	content, err := w.Content()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Decode(w.Fingerprint, content)
	if err != nil {
		t.Fatal(err)
	}
	again, err := restored.Content()
	if err != nil || restored.Fingerprint != w.Fingerprint || string(again) != string(content) {
		t.Fatal("archived content changed on restore", err)
	}
	if _, err = Decode(w.Fingerprint, []byte(strings.Replace(string(content), "foyer", "lobby", 1))); err == nil {
		t.Fatal("accepted content that does not match its fingerprint")
	}
	var broken map[string]any
	if err = json.Unmarshal(content, &broken); err != nil {
		t.Fatal(err)
	}
	broken["entry"] = "nowhere"
	invalid, _ := json.Marshal(broken)
	if _, err = Decode(fingerprint(invalid), invalid); err == nil {
		t.Fatal("accepted archived content that fails validation")
	}
}

func TestInvalidDialogueBundlesFailAtLoad(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		edit func(string) string
		want string
	}{
		{"unknown topic", "input.rive", func(s string) string {
			return strings.Replace(s, "topic:key", "topic:missing", 1)
		}, "line 4: unknown or invalid routing reply"},
		{"malformed trigger", "input.rive", func(s string) string {
			return s + "\n+ [where is the key\n- topic:key\n"
		}, "invalid trigger"},
		{"redirect cycle", "input.rive", func(s string) string {
			return s + "\n+ first\n@ second\n\n+ second\n@ first\n"
		}, "redirect cycle"},
		{"unknown flag", "replies.json", func(s string) string {
			return strings.ReplaceAll(s, "door-revealed", "missing")
		}, "unknown flag"},
		{"escape", "input.rive", nil, "escapes directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.CopyFS(root, os.DirFS("../../worlds/hotel")); err != nil {
				t.Fatal(err)
			}
			rel := filepath.Join("dialogue", "clerk", tc.file)
			path := filepath.Join(root, rel)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.edit != nil {
				if err := os.WriteFile(path, []byte(tc.edit(string(data))), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				outside := filepath.Join(t.TempDir(), tc.file)
				if err := os.WriteFile(outside, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "npc clerk") ||
				!strings.Contains(err.Error(), rel) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected contextual error containing %q for %s, got %v", tc.want, rel, err)
			}
		})
	}
}

func TestWorldFingerprintIncludesDialogueFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../worlds/hotel")); err != nil {
		t.Fatal(err)
	}
	before, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "dialogue", "clerk", "input.rive")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "where can i find", "where do i find", 1)
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if before.Fingerprint == after.Fingerprint {
		t.Fatal("script changes must change the world fingerprint")
	}
}
