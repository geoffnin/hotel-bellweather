package editor

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// hotel copies the shipping world into a temporary folder.
func hotel(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join("..", "..", "worlds", "hotel")
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func open(t *testing.T, dir string) *Workspace {
	t.Helper()
	w, err := Open(dir, "Geoff")
	if err != nil {
		t.Fatal(err)
	}
	w.now = func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { w.Close() })
	return w
}

func entity(t *testing.T, w *Workspace, id string) *worldpb.Entity {
	t.Helper()
	i := w.find(id)
	if i < 0 {
		t.Fatalf("no entity %s", id)
	}
	return proto.Clone(w.table.Entities[i]).(*worldpb.Entity)
}

func TestShippingWorldOpensClean(t *testing.T) {
	w := open(t, hotel(t))
	s, err := w.State()
	if err != nil {
		t.Fatal(err)
	}
	if s.Problem != "" {
		t.Fatalf("problem: %s", s.Problem)
	}
	templates := map[string]string{}
	for _, e := range s.Entities {
		templates[e.ID] = e.Template
		if e.Issue != "" {
			t.Errorf("%s: %s", e.ID, e.Issue)
		}
	}
	for id, want := range map[string]string{"world": "world", "hotel": "zone", "foyer": "room", "foyer-north": "exit", "key": "item", "clerk": "npc"} {
		if templates[id] != want {
			t.Errorf("%s: template %q, want %q", id, templates[id], want)
		}
	}
}

// Saving a table the editor didn't change in meaning must not change a byte.
func TestSaveRewritesTheFileByteForByte(t *testing.T) {
	dir := hotel(t)
	file := filepath.Join(dir, "world.textproto")
	before, _ := os.ReadFile(file)
	w := open(t, dir)
	w.dirty = true
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Error("world.textproto changed on a no-op save")
	}
}

func TestEditStampsChangedTextAndSaves(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	foyer := entity(t, w, "foyer")
	foyer.Description.Text.Value = "A taller clock now."
	if err := w.Update(foyer); err != nil {
		t.Fatal(err)
	}
	got := entity(t, w, "foyer")
	if p := got.GetDescription().GetText().GetProvenance(); p.GetOrigin() != worldpb.Origin_ORIGIN_HUMAN || p.GetAuthor() != "Geoff" || p.GetChangedAt() != "2026-12-14T12:00:00Z" {
		t.Errorf("changed text provenance = %v", p)
	}
	if got.GetName().GetProvenance() != nil || got.GetClock().GetNear().GetProvenance() != nil {
		t.Error("unchanged text was stamped")
	}
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := world.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Descriptions["foyer"].Text != "A taller clock now." {
		t.Errorf("saved description = %q", loaded.Descriptions["foyer"].Text)
	}
}

func TestBrokenWorldIsNotSaved(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	disk, _ := os.ReadFile(filepath.Join(dir, "world.textproto"))
	key := entity(t, w, "key")
	key.Location.In = "nowhere"
	if err := w.Update(key); err != nil {
		t.Fatal(err)
	}
	if w.problem == "" || !strings.Contains(w.problem, "nowhere") {
		t.Fatalf("problem = %q", w.problem)
	}
	if err := w.Save(); err == nil {
		t.Fatal("saved a world that doesn't load")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "world.textproto")); !bytes.Equal(disk, after) {
		t.Fatal("file changed")
	}
	if err := w.Revert(); err != nil || w.problem != "" || entity(t, w, "key").GetLocation().GetIn() != "lounge" {
		t.Fatalf("revert: %v, problem %q", err, w.problem)
	}
}

func TestSaveRefusesFilesChangedOnDisk(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	foyer := entity(t, w, "foyer")
	foyer.Name.Value = "Lobby"
	if err := w.Update(foyer); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "world.textproto")
	data, _ := os.ReadFile(file)
	if err := os.WriteFile(file, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Save(); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("save = %v", err)
	}
}

func TestCreateDeleteAndRestore(t *testing.T) {
	w := open(t, hotel(t))
	e, err := w.Create(NewEntity{Template: "item", ID: "umbrella", Name: "umbrella", In: "foyer"})
	if err != nil {
		t.Fatal(err)
	}
	if e.GetLocation().GetIn() != "foyer" || e.GetPortable() == nil {
		t.Fatalf("created %v", e)
	}
	if w.problem != "" {
		t.Fatalf("a new item should load: %s", w.problem)
	}
	if _, err := w.Create(NewEntity{Template: "item", ID: "umbrella", In: "foyer"}); err == nil {
		t.Fatal("duplicate id accepted")
	}
	// A new exit needs its direction and target before the world loads.
	if _, err := w.Create(NewEntity{Template: "exit", ID: "lounge-up", In: "lounge"}); err != nil {
		t.Fatal(err)
	}
	if w.problem == "" {
		t.Fatal("an unfinished exit loaded")
	}
	if _, err := w.Delete("lounge-up"); err != nil {
		t.Fatal(err)
	}
	before := slices.Clone(w.table.Entities)
	// A batch with a missing id removes nothing.
	if _, err := w.Delete("key", "nobody"); !errors.Is(err, ErrNotFound) || w.find("key") < 0 {
		t.Fatalf("partial delete: %v", err)
	}
	rs, err := w.Delete("key", "clerk", "bell")
	if err != nil {
		t.Fatal(err)
	}
	// A batch that clashes with an existing id puts nothing back.
	if err := w.Insert(Removed{Index: 0, Entity: rs[0].Entity}, Removed{Index: 0, Entity: &worldpb.Entity{Id: "foyer"}}); err == nil || w.find("key") >= 0 {
		t.Fatalf("partial restore: %v", err)
	}
	slices.Reverse(rs)
	if err := w.Insert(rs...); err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(before, w.table.Entities, func(a, b *worldpb.Entity) bool { return a == b }) || w.problem != "" {
		t.Fatalf("restore changed the order, problem %q", w.problem)
	}
	// An empty entity loads; it just does nothing yet.
	if e, err := w.Create(NewEntity{Template: "empty", ID: "blank"}); err != nil || templateOf(nil) != "empty" || w.problem != "" || e.GetName() != nil {
		t.Fatalf("empty: %v, problem %q", err, w.problem)
	}
	if _, err := w.Delete("blank"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Create(NewEntity{Template: "world", ID: "second-world"}); err == nil {
		t.Fatal("created from an icon-only template")
	}
	// Offstage things need no place.
	if e, err := w.Create(NewEntity{Template: "npc", ID: "ghost", Name: "ghost"}); err != nil || e.GetLocation() != nil || w.problem != "" {
		t.Fatalf("offstage npc: %v %v, problem %q", e, err, w.problem)
	}
}

func TestIDsCantChange(t *testing.T) {
	w := open(t, hotel(t))
	key := entity(t, w, "key")
	key.Id = "skeleton-key"
	if err := w.Update(key); err == nil {
		t.Fatal("renamed an entity")
	}
}

func TestOptionalSoundRanges(t *testing.T) {
	schema := BuildSchema()
	for name, message := range map[string]string{"say_hops": "World", "shout_hops": "World", "sound_hops": "Clock"} {
		fields := schema.Messages["bellweather.world.v2."+message].Fields
		if !slices.ContainsFunc(fields, func(f Field) bool { return f.Name == name && f.Optional }) {
			t.Errorf("%s must distinguish zero from an empty field", name)
		}
	}
	dir := hotel(t)
	w := open(t, dir)
	settings := entity(t, w, "world")
	settings.World.ShoutHops = proto.Int32(0)
	settings.World.SayHops = proto.Int32(0)
	clock := entity(t, w, "grandfather-clock")
	clock.Clock.SoundHops = proto.Int32(0)
	for _, e := range []*worldpb.Entity{settings, clock} {
		if err := w.Update(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	reopened := open(t, dir)
	if !proto.Equal(entity(t, reopened, "world").World, settings.World) || !proto.Equal(entity(t, reopened, clock.Id).Clock, clock.Clock) {
		t.Fatal("lost explicit zero sound ranges on save")
	}
}

func TestSchemaCarriesRefs(t *testing.T) {
	s := BuildSchema()
	refs := map[string]string{}
	for _, f := range s.Messages["bellweather.world.v2.Exit"].Fields {
		refs[f.Name] = f.Ref
	}
	if refs["from"] != "room,dock" || refs["to"] != "room,dock" || refs["requires"] != "flag" {
		t.Errorf("exit refs = %v", refs)
	}
	if r := s.Rules["intro"]; len(r.Requires) != 1 || r.Requires[0] != "world" {
		t.Errorf("intro rule = %v", r)
	}
	for _, tpl := range s.Templates {
		if tpl.Create && tpl.build == nil {
			t.Errorf("template %s can't build", tpl.Name)
		}
	}
	if len(s.Components) == 0 || s.Components[0].Name != "world" {
		t.Errorf("components = %v", s.Components)
	}
}

func TestGuard(t *testing.T) {
	h := Handler(open(t, hotel(t)))
	do := func(method, host, origin string, header bool) int {
		r := httptest.NewRequest(method, "http://"+host+"/api/save", nil)
		if method == http.MethodGet {
			r = httptest.NewRequest(method, "http://"+host+"/api/state", nil)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if header {
			r.Header.Set("X-Bellweather-Editor", "1")
		}
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		return rw.Code
	}
	cases := []struct {
		name         string
		method, host string
		origin       string
		header       bool
		want         int
	}{
		{"read on localhost", "GET", "localhost:4000", "", false, 200},
		{"read on 127.0.0.1", "GET", "127.0.0.1:4000", "", false, 200},
		{"rebound host name", "GET", "evil.example:4000", "", false, 403},
		{"write without header", "POST", "localhost:4000", "", false, 403},
		{"write from another site", "POST", "localhost:4000", "https://evil.example", true, 403},
		{"write from the editor", "POST", "localhost:4000", "http://localhost:4000", true, 200},
	}
	for _, c := range cases {
		if got := do(c.method, c.host, c.origin, c.header); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestAPIEditRoundTrip(t *testing.T) {
	h := Handler(open(t, hotel(t)))
	call := func(method, path string, body any) (int, map[string]any) {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, "http://localhost:4000"+path, &buf)
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		var out map[string]any
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return rw.Code, out
	}
	key := map[string]any{"id": "key", "name": map[string]any{"value": "brass key"}, "location": map[string]any{"in": "vault"}, "description": map[string]any{"text": map[string]any{"value": "Heavy."}}, "portable": map[string]any{}}
	clerk := map[string]any{"id": "clerk", "name": map[string]any{"value": "The clerk"}, "location": map[string]any{"in": "vault"}, "speech": map[string]any{"dialogue": "dialogue/clerk.textproto"}}
	code, _ := call("PUT", "/api/entities", map[string]any{"entities": []any{key, clerk}})
	if code != 200 {
		t.Fatalf("put: %d", code)
	}
	code, out := call("PUT", "/api/entities", map[string]any{"entities": []any{key, map[string]any{"id": "nobody"}}})
	if code != 404 {
		t.Fatalf("batch with a missing entity: %d %v", code, out)
	}
	code, out = call("POST", "/api/entities", map[string]any{"template": "room", "id": "attic", "name": "Attic", "in": "first-floor"})
	if code != 200 || out["problem"] != "" {
		t.Fatalf("create: %d %v", code, out["problem"])
	}
	code, out = call("POST", "/api/entities/delete", map[string]any{"ids": []string{"key"}})
	if code != 200 || out["removed"] == nil {
		t.Fatalf("delete: %d %v", code, out)
	}
	code, out = call("POST", "/api/entities", map[string]any{"restore": out["removed"]})
	if code != 200 || out["problem"] != "" {
		t.Fatalf("restore: %d %v", code, out["problem"])
	}
	code, out = call("PUT", "/api/entities", map[string]any{"entities": []any{map[string]any{"id": "key", "bogus": 1}}})
	if code != 400 {
		t.Fatalf("unknown field: %d %v", code, out)
	}
}

func TestEmptyTextIsDropped(t *testing.T) {
	w := open(t, hotel(t))
	bell := entity(t, w, "bell")
	bell.Usable.Actions = append(bell.Usable.Actions, &worldpb.Action{Verb: worldpb.Verb_VERB_OPEN, Result: &worldpb.Text{Value: "It opens."}, Observation: &worldpb.Text{Value: "Someone opens it."}, Repeat: &worldpb.Text{}})
	if err := w.Update(bell); err != nil {
		t.Fatal(err)
	}
	if got := entity(t, w, "bell").Usable.Actions[1]; got.Repeat != nil || got.Result.GetValue() != "It opens." {
		t.Fatalf("action = %v", got)
	}
}

func TestRemovingAListEntryKeepsTheOthersProvenance(t *testing.T) {
	w := open(t, hotel(t))
	world := entity(t, w, "world")
	keep := &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_AI, Author: "model"}
	world.Intro.LinesTable = ""
	world.Intro.Lines = []*worldpb.Text{{Value: "a"}, {Value: "b", Provenance: keep}}
	if err := w.Restore(world); err != nil {
		t.Fatal(err)
	}
	world = entity(t, w, "world")
	world.Intro.Lines = world.Intro.Lines[1:]
	if err := w.Update(world); err != nil {
		t.Fatal(err)
	}
	if got := entity(t, w, "world").Intro.Lines[0].GetProvenance(); got.GetOrigin() != worldpb.Origin_ORIGIN_AI {
		t.Fatalf("moved line provenance = %v", got)
	}
}

func TestEditThatDuplicatesALineIsStamped(t *testing.T) {
	w := open(t, hotel(t))
	world := entity(t, w, "world")
	world.Intro.LinesTable = ""
	world.Intro.Lines = []*worldpb.Text{{Value: "a"}, {Value: "b"}}
	if err := w.Restore(world); err != nil {
		t.Fatal(err)
	}
	world = entity(t, w, "world")
	world.Intro.Lines[0].Value = "b"
	if err := w.Update(world); err != nil {
		t.Fatal(err)
	}
	lines := entity(t, w, "world").Intro.Lines
	if lines[0].GetProvenance().GetOrigin() != worldpb.Origin_ORIGIN_HUMAN {
		t.Fatalf("edited line provenance = %v", lines[0].GetProvenance())
	}
	if lines[1].GetProvenance() != nil {
		t.Fatalf("untouched line provenance = %v", lines[1].GetProvenance())
	}
}

func TestSaveRechecksOtherFiles(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	key := entity(t, w, "key")
	key.Name.Value = "skeleton key"
	if err := w.Update(key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dialogue", "clerk.textproto"), []byte("broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Save(); err == nil || !strings.Contains(err.Error(), "doesn't load") {
		t.Fatalf("save = %v", err)
	}
}

func TestOversizedFilesDontLoad(t *testing.T) {
	w := open(t, hotel(t))
	key := entity(t, w, "key")
	key.Description.Text.Value = strings.Repeat("x", maxFile)
	if err := w.Update(key); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.problem, "exceeds") {
		t.Fatalf("problem = %q", w.problem)
	}
	if err := w.Save(); err == nil {
		t.Fatal("saved an oversized file")
	}
}

func TestRestoreKeepsProvenance(t *testing.T) {
	w := open(t, hotel(t))
	key := entity(t, w, "key")
	key.Name.Provenance = &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_AI, Author: "model"}
	if err := w.Restore(key); err != nil {
		t.Fatal(err)
	}
	if got := entity(t, w, "key").GetName().GetProvenance(); got.GetOrigin() != worldpb.Origin_ORIGIN_AI {
		t.Fatalf("provenance = %v", got)
	}
}

func TestFailedSaveLeavesTheFile(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	file := filepath.Join(dir, "world.textproto")
	key := entity(t, w, "key")
	key.Name.Value = "skeleton key"
	if err := w.Update(key); err != nil {
		t.Fatal(err)
	}
	// A non-empty directory where the file was makes the rename fail.
	testHookStaged = func() {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(file, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { testHookStaged = nil }()
	if err := w.Save(); err == nil || !strings.Contains(err.Error(), "nothing was saved") {
		t.Fatalf("save = %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".edit-tmp") {
			t.Fatalf("left %s behind", e.Name())
		}
	}
	if !w.dirty {
		t.Fatal("a failed save dropped the edits")
	}
}

func TestBatchUpdateIsAllOrNothing(t *testing.T) {
	w := open(t, hotel(t))
	key, bell := entity(t, w, "key"), entity(t, w, "bell")
	key.Location.In, bell.Location.In = "vault", "vault"
	if err := w.Update(key, &worldpb.Entity{Id: "nobody"}); err == nil {
		t.Fatal("updated a missing entity")
	}
	if entity(t, w, "key").GetLocation().GetIn() == "vault" {
		t.Fatal("half a batch was applied")
	}
	if err := w.Update(key, bell); err != nil || w.problem != "" {
		t.Fatalf("batch: %v, problem %q", err, w.problem)
	}
	if entity(t, w, "bell").GetLocation().GetIn() != "vault" {
		t.Fatal("batch not applied")
	}
}

func TestTextShowsSelectedEntities(t *testing.T) {
	w := open(t, hotel(t))
	text, err := w.Text("key", "bell")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), `id: "key"`) || !strings.Contains(string(text), `id: "bell"`) || strings.Contains(string(text), `id: "foyer"`) {
		t.Fatalf("text:\n%s", text)
	}
}

func TestTemplatesListStartingComponents(t *testing.T) {
	for _, tp := range BuildSchema().Templates {
		if tp.Starts == nil {
			t.Errorf("%s: starts is nil, which JSON sends as null", tp.Name)
		}
	}
}

func TestDialoguePickerListsEveryDialogueFile(t *testing.T) {
	dir := hotel(t)
	clerk, err := os.ReadFile(filepath.Join(dir, "dialogue", "clerk.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "npcs", "staff"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "npcs", "staff", "porter.textproto"), clerk, 0o644); err != nil {
		t.Fatal(err)
	}
	w := open(t, dir)
	// World and dialogue test files are not dialogue, whatever their folder.
	if got, want := w.dialogues(), []string{"dialogue/clerk.textproto", "npcs/staff/porter.textproto"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// The loader accepts the nested file too.
	clerkRow := entity(t, w, "clerk")
	clerkRow.Speech.Dialogue = "npcs/staff/porter.textproto"
	if err := w.Update(clerkRow); err != nil || w.problem != "" {
		t.Fatalf("update: %v, problem %q", err, w.problem)
	}
}

func TestDialogueHeaderMatchesLoader(t *testing.T) {
	dir := hotel(t)
	clerk, err := os.ReadFile(filepath.Join(dir, "dialogue", "clerk.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	first, rest, _ := bytes.Cut(clerk, []byte("\n"))
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, "dialogue", name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("crlf.textproto", slices.Concat(first, []byte("\r\n"), rest))
	write("trailing.textproto", slices.Concat(first, []byte("  \t\n"), rest))
	write("only.textproto", first) // no newline at all
	write("other.textproto", slices.Concat(first, []byte("Extra\n"), rest))
	// Long lines: leading blanks the loader trims, and text after a long run
	// of blanks that makes the header wrong.
	write("padded.textproto", slices.Concat([]byte(strings.Repeat(" ", 1000)), first, []byte("\n"), rest))
	write("tail.textproto", slices.Concat(first, []byte(strings.Repeat(" ", 1000)+"x\n"), rest))
	w := open(t, dir)
	want := []string{"dialogue/clerk.textproto", "dialogue/crlf.textproto", "dialogue/only.textproto", "dialogue/padded.textproto", "dialogue/trailing.textproto"}
	if got := w.dialogues(); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestAPIBodyLimit(t *testing.T) {
	h := Handler(open(t, hotel(t)))
	put := func(body []byte) int {
		r := httptest.NewRequest("PUT", "http://localhost:4000/api/entities", bytes.NewReader(body))
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		return rw.Code
	}
	// A request as large as a full world file (an undo of deleting every
	// row) is read whole.
	big := []byte(`{"entities":[{"id":"key","description":{"text":{"value":"` + strings.Repeat("x", maxFile) + `"}}}]}`)
	if code := put(big); code == http.StatusRequestEntityTooLarge || code == http.StatusBadRequest {
		t.Fatalf("world-sized request: %d", code)
	}
	huge := []byte(`{"entities":[{"id":"key","description":{"text":{"value":"` + strings.Repeat("x", maxBody) + `"}}}]}`)
	if code := put(huge); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request: %d, want 413", code)
	}
}

func TestDeleteRefusedWhenUndoWouldNotFit(t *testing.T) {
	w := open(t, hotel(t))
	h := Handler(w)
	post := func(path string, body any) (int, map[string]any) {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "http://localhost:4000"+path, bytes.NewReader(data))
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		var out map[string]any
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return rw.Code, out
	}
	ids := func() []string {
		s, err := w.State()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range s.Entities {
			out = append(out, e.ID)
		}
		return out
	}
	before := ids()
	victims := []string{before[3], before[1], before[5]}
	// Find the exact size of the undo request, then set the limit a byte
	// below and at it.
	probe, err := w.DeleteIf(func(rs []Removed) error {
		body, err := undoBody(rs)
		if err != nil {
			return err
		}
		back := slices.Clone(body)
		slices.Reverse(back)
		data, _ := json.Marshal(map[string]any{"restore": back})
		limit := len(data)
		old := maxBody
		t.Cleanup(func() { maxBody = old })
		maxBody = limit - 1
		return errors.New("probe")
	}, victims...)
	if probe != nil || err == nil || err.Error() != "probe" {
		t.Fatalf("probe: %v %v", probe, err)
	}
	code, _ := post("/api/entities/delete", map[string]any{"ids": victims})
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the limit: %d, want 413", code)
	}
	if got := ids(); !slices.Equal(got, before) {
		t.Fatalf("refused delete changed the table:\n got %v\nwant %v", got, before)
	}
	if s, _ := w.State(); s.Dirty {
		t.Fatal("refused delete marked the world dirty")
	}
	maxBody++
	code, out := post("/api/entities/delete", map[string]any{"ids": victims})
	if code != http.StatusOK {
		t.Fatalf("at the limit: %d %v", code, out)
	}
	// Undo, as the client sends it, fits and restores the order.
	back := slices.Clone(out["removed"].([]any))
	slices.Reverse(back)
	if code, out := post("/api/entities", map[string]any{"restore": back}); code != http.StatusOK {
		t.Fatalf("undo: %d %v", code, out)
	}
	if got := ids(); !slices.Equal(got, before) {
		t.Fatalf("undo order:\n got %v\nwant %v", got, before)
	}
}

func TestSaveRechecksDiskBeforeReplacing(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	file := filepath.Join(dir, "world.textproto")
	key := entity(t, w, "key")
	key.Name.Value = "skeleton key"
	if err := w.Update(key); err != nil {
		t.Fatal(err)
	}
	// Another program saves while this save is loading and staging.
	theirs := []byte("# someone else's save\n")
	testHookStaged = func() {
		if err := os.WriteFile(file, theirs, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { testHookStaged = nil }()
	if err := w.Save(); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("save = %v", err)
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, theirs) {
		t.Fatal("the other save was overwritten")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".edit-tmp") {
			t.Fatalf("left %s behind", e.Name())
		}
	}
}

func TestStaleRevisionIsRefused(t *testing.T) {
	w := open(t, hotel(t))
	h := Handler(w)
	put := func(rev int, name string) int {
		key := map[string]any{"id": "key", "name": map[string]any{"value": name}, "location": map[string]any{"in": "vault"}, "description": map[string]any{"text": map[string]any{"value": "Heavy."}}, "portable": map[string]any{}}
		data, _ := json.Marshal(map[string]any{"entities": []any{key}})
		r := httptest.NewRequest("PUT", "http://localhost:4000/api/entities", bytes.NewReader(data))
		r.Header.Set("X-Bellweather-Editor", "1")
		r.Header.Set("X-Bellweather-Revision", strconv.Itoa(rev))
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		return rw.Code
	}
	seen := w.Revision()
	if code := put(seen, "brass key"); code != http.StatusOK {
		t.Fatalf("fresh edit: %d", code)
	}
	// A second tab that loaded before that edit can't overwrite it.
	if code := put(seen, "iron key"); code != http.StatusConflict {
		t.Fatalf("stale edit: %d, want 409", code)
	}
	if got := entity(t, w, "key").GetName().GetValue(); got != "brass key" {
		t.Fatalf("name = %q", got)
	}
}

func TestRestoreKeepsEntityExactly(t *testing.T) {
	w := open(t, hotel(t))
	key := entity(t, w, "key")
	// Empty text with provenance is what prune drops from form edits.
	key.Description.Text = &worldpb.Text{Provenance: &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_HUMAN, Author: "Ada"}}
	if err := w.Restore(key); err != nil {
		t.Fatal(err)
	}
	if got := entity(t, w, "key"); !proto.Equal(got, key) {
		t.Fatalf("restore changed the entity:\n got %v\nwant %v", got, key)
	}
}

func TestNewFloorsGetTheNextLabel(t *testing.T) {
	w := open(t, hotel(t))
	for _, e := range []NewEntity{{Template: "zone", ID: "annex", Name: "Annex"}, {Template: "room", ID: "shed", Name: "Shed", In: "annex"}} {
		if _, err := w.Create(e); err != nil {
			t.Fatal(err)
		}
	}
	first, err := w.Create(NewEntity{Template: "floor", ID: "annex-ground", Name: "Ground floor", In: "annex"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.Create(NewEntity{Template: "floor", ID: "upstairs", Name: "Upstairs", In: "annex"})
	if err != nil {
		t.Fatal(err)
	}
	if f, s := first.GetFloor(), second.GetFloor(); f.GetLabel() != "1" || s.GetLabel() != "2" || s.GetOrder() <= f.GetOrder() {
		t.Fatalf("floors %v and %v", f, s)
	}
	// The annex's room isn't on either floor yet.
	if !strings.Contains(w.problem, "zone annex has floors") {
		t.Fatalf("problem = %q", w.problem)
	}
}

func TestPlacementSuggestsWithoutChanging(t *testing.T) {
	w := open(t, hotel(t))
	if got := w.Placement(); len(got) != 0 {
		t.Fatalf("the hotel is all plotted, got %v", got)
	}
	if _, err := w.Create(NewEntity{Template: "room", ID: "attic", Name: "Attic", In: "first-floor"}); err != nil {
		t.Fatal(err)
	}
	got := w.Placement()
	if len(got) != 1 {
		t.Fatalf("placement %v", got)
	}
	if _, ok := got["attic"]; !ok {
		t.Fatalf("attic not placed: %v", got)
	}
	if w.table.GetEntities()[w.find("attic")].GetPlot() != nil {
		t.Fatal("Placement changed the working copy")
	}
}

func TestCreateFromTheMap(t *testing.T) {
	w := open(t, hotel(t))
	room, err := w.Create(NewEntity{Template: "room", ID: "attic", Name: "Attic", In: "ground", Plot: &Cell{X: -1, Y: -2}})
	if err != nil {
		t.Fatal(err)
	}
	if p := room.GetPlot(); p == nil || p.GetY() != -2 {
		t.Fatalf("plot %v", p)
	}
	exit, err := w.Create(NewEntity{Template: "exit", ID: "lounge-west", In: "lounge", Exit: &NewExit{To: "attic", Direction: "west", Back: "east"}})
	if err != nil {
		t.Fatal(err)
	}
	if x := exit.GetExit(); x.GetFrom() != "lounge" || x.GetTo() != "attic" || x.GetBack() != "east" {
		t.Fatalf("exit %v", x)
	}
	if w.problem != "" {
		t.Fatalf("a drawn room and exit should load: %s", w.problem)
	}
	if _, err := w.Create(NewEntity{Template: "item", ID: "rug", In: "attic", Plot: &Cell{}}); err == nil {
		t.Fatal("placed an item on the map")
	}
}

func TestTablePickerAndDialogueView(t *testing.T) {
	s, err := open(t, hotel(t)).State()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.TextTables, []string{"tables/lines.textproto", "tables/waiting.textproto"}) {
		t.Fatal(s.TextTables)
	}
	var d worldpb.Dialogue
	if err := unmarshal.Unmarshal(s.DialogueViews["dialogue/clerk.textproto"], &d); err != nil {
		t.Fatal(err)
	}
	if len(d.GetQuestions()) != 6 || len(d.GetClarifications()) != 1 {
		t.Fatal("incomplete dialogue view")
	}
}
