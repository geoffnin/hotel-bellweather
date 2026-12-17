package worldmigrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hotel-bellweather/internal/world"
	v2 "hotel-bellweather/internal/world/worldpbv2"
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
		if f.Data == nil {
			if !os.IsNotExist(err) {
				t.Errorf("%s should be gone from the v2 world", f.Path)
			}
			continue
		}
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

func v1Copy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/v1-observatory")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func editFile(t *testing.T, path string, edit func(string) string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := edit(string(data))
	if changed == string(data) {
		t.Fatalf("edit changed nothing in %s", path)
	}
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSharedDialogueConvertsOnce(t *testing.T) {
	dir := v1Copy(t)
	editFile(t, filepath.Join(dir, "observatory.textproto"), func(s string) string {
		return strings.Replace(s, `dialogue: "dialogue/keeper.textproto"`, `dialogue: "dialogue/attendant.textproto"`, 1)
	})
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range files {
		if seen[f.Path] {
			t.Fatalf("%s converted twice", f.Path)
		}
		seen[f.Path] = true
	}
	if err := Write(dir, files); err != nil {
		t.Fatal(err)
	}
}

func TestPathsStayInsideTheWorld(t *testing.T) {
	dir := v1Copy(t)
	editFile(t, filepath.Join(dir, "world.textproto"), func(s string) string {
		return strings.Replace(s, `hotel: "observatory.textproto"`, `hotel: "../observatory.textproto"`, 1)
	})
	if _, _, err := V1ToV2(dir); err == nil || !strings.Contains(err.Error(), "relative paths within the world") {
		t.Fatalf("parent path: %v", err)
	}

	dir = v1Copy(t)
	outside := filepath.Join(t.TempDir(), "keeper.textproto")
	if err := os.Rename(filepath.Join(dir, "dialogue", "keeper.textproto"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "dialogue", "keeper.textproto")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := V1ToV2(dir); err == nil || !strings.Contains(err.Error(), "escapes the world directory") {
		t.Fatalf("symlink: %v", err)
	}
}

func TestStagingRefusesExistingFiles(t *testing.T) {
	dir := v1Copy(t)
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, "world.textproto.v2-tmp")); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, files); err == nil {
		t.Fatal("expected staging to refuse the existing symlink")
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Fatal("staging wrote through a symlink")
	}
}

func TestZoneIDsFromOddFileNames(t *testing.T) {
	for in, want := range map[string]string{"Main Hotel": "main-hotel", "2nd_floor": "zone-2nd_floor", "car": "car", "--": "zone"} {
		if got := identifierFrom(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestTitleKeepsUTF8(t *testing.T) {
	if got := title("étage-deux"); got != "Étage Deux" {
		t.Fatalf("got %q", got)
	}
}

func TestV2DetectionUsesHeaderOnly(t *testing.T) {
	dir := v1Copy(t)
	editFile(t, filepath.Join(dir, "world.textproto"), func(s string) string {
		return strings.Replace(s, `name: "`, `name: "bellweather.world.v2. `, 1)
	})
	if _, _, err := V1ToV2(dir); err != nil {
		t.Fatalf("a v1 name mentioning v2 must still convert: %v", err)
	}
}

func TestWriteStaysInsideThroughSymlinkedDirs(t *testing.T) {
	dir := v1Copy(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	err := Write(dir, []File{{Path: "linked/new.textproto", Data: []byte("x")}})
	if err == nil {
		t.Fatal("expected a write through a symlinked directory to be refused")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("wrote outside the world: %v", entries)
	}
}

// A rename that fails part way through puts back every file already
// replaced, so the world can be converted again.
func TestWriteRestoresOriginalsWhenARenameFails(t *testing.T) {
	dir := v1Copy(t)
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "world.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	// A backup path already taken by a directory makes the second file's
	// set-aside fail after the first file has been replaced.
	if err := os.Mkdir(filepath.Join(dir, files[1].Path+".v1-bak"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, files[1].Path+".v1-bak", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, files); err == nil {
		t.Fatal("expected the write to fail")
	}
	after, err := os.ReadFile(filepath.Join(dir, "world.textproto"))
	if err != nil || string(after) != string(before) {
		t.Fatalf("world.textproto not restored: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(dir, files[1].Path+".v1-bak")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := V1ToV2(dir); err != nil {
		t.Fatalf("world should still convert: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".v2-tmp") || strings.HasSuffix(e.Name(), ".v1-bak") {
			t.Fatalf("left behind %s", e.Name())
		}
	}
}

func TestWriteNeverReplacesAnExistingBackup(t *testing.T) {
	dir := v1Copy(t)
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	bak := filepath.Join(dir, files[1].Path+".v1-bak")
	if err := os.WriteFile(bak, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, files); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("got %v", err)
	}
	if data, _ := os.ReadFile(bak); string(data) != "precious" {
		t.Fatal("existing backup was replaced")
	}
	if _, _, err := V1ToV2(dir); err != nil {
		t.Fatalf("world should still convert: %v", err)
	}
}

// When a replacement rename fails before touching the original, rollback
// must leave no backup behind, so the next Write can run.
func TestWriteRetriesAfterAFailedReplace(t *testing.T) {
	dir := v1Copy(t)
	files, _, err := V1ToV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Break a file replaced after others, so there is something to restore.
	target := files[len(files)-1]
	testHookBeforeReplace = func(staged string) {
		if strings.HasPrefix(staged, target.Path) {
			_ = os.Remove(filepath.Join(dir, staged))
		}
	}
	err = Write(dir, files)
	testHookBeforeReplace = nil
	if err == nil || !strings.Contains(err.Error(), "the original files were restored") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, target.Path+".v1-bak")); !os.IsNotExist(err) {
		t.Fatalf("backup left behind: %v", err)
	}
	if err := Write(dir, files); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if _, _, err := V1ToV2(dir); err == nil || !strings.Contains(err.Error(), "already a v2 world") {
		t.Fatalf("after retry: %v", err)
	}
}

// A merged world the loader couldn't read is refused, so the source files
// are never removed for it.
func TestMarshalRefusesOversizedWorld(t *testing.T) {
	big := &v2.Collection{Entities: []*v2.Entity{{Id: "hall", Description: &v2.Description{Text: &v2.Text{Value: strings.Repeat("x", world.MaxFileSize)}}}}}
	if _, err := Marshal(big); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("Marshal = %v, want a size error", err)
	}
}

func TestPlacePlotsEveryRoomOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../tests/worlds/observatory")); err != nil {
		t.Fatal(err)
	}
	files, placed, err := Place(dir)
	if err != nil || len(files) != 1 || len(placed) == 0 {
		t.Fatalf("files %d, placed %v, err %v", len(files), placed, err)
	}
	if err := Write(dir, files); err != nil {
		t.Fatal(err)
	}
	w, err := world.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id := range w.Rooms {
		if w.Plots[id] == nil {
			t.Errorf("room %s has no plot", id)
		}
	}
	if files, placed, err := Place(dir); err != nil || files != nil || placed != nil {
		t.Fatalf("second run: files %d, placed %v, err %v", len(files), placed, err)
	}
	if _, _, err := Place(v1Copy(t)); err == nil || !strings.Contains(err.Error(), "not a v2 world") {
		t.Fatalf("v1 world: %v", err)
	}
}

func TestPlaceRefusesABrokenBase(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../tests/worlds/observatory")); err != nil {
		t.Fatal(err)
	}
	editFile(t, filepath.Join(dir, "world.textproto"), func(s string) string {
		return s + `entities: { id: "stray" based_on: "nowhere" }` + "\n"
	})
	if files, _, err := Place(dir); err == nil || files != nil || !strings.Contains(err.Error(), "nowhere") {
		t.Fatalf("files %d, err %v", len(files), err)
	}
}
