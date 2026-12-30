package editor

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hotel-bellweather/components"
)

// serve runs the editor on a copy of the hotel, so nothing here changes
// worlds/.
func serve(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../worlds/hotel")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer((&Server{Dir: dir, Std: components.Std()}).Handler())
	t.Cleanup(ts.Close)
	return ts, dir
}

func call(t *testing.T, ts *httptest.Server, method, path, body string) (*World, int, string) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", ts.URL)
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		return nil, res.StatusCode, string(b)
	}
	w := &World{}
	if err := json.NewDecoder(res.Body).Decode(w); err != nil {
		t.Fatal(err)
	}
	return w, res.StatusCode, ""
}

func find(w *World, id string) *Entity {
	for i := range w.Entities {
		if w.Entities[i].ID == id {
			return &w.Entities[i]
		}
	}
	return nil
}

func TestEditorReadsTheWorld(t *testing.T) {
	ts, _ := serve(t)
	w, code, msg := call(t, ts, "GET", "/api/world", "")
	if code != 200 {
		t.Fatalf("GET: %d %s", code, msg)
	}
	if len(w.Problems) > 0 {
		t.Fatalf("problems in the hotel: %v", w.Problems)
	}
	if find(w, "foyer") == nil || w.Schema == nil || len(w.Schema.Components) == 0 {
		t.Fatal("no foyer or no schema")
	}
}

func TestEditorWritesOneEntity(t *testing.T) {
	ts, dir := serve(t)
	before, err := os.ReadFile(filepath.Join(dir, "world.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	w, _, _ := call(t, ts, "GET", "/api/world", "")
	foyer := find(w, "foyer")
	for i, c := range foyer.Components {
		if c.Type == "std.names.Names" {
			foyer.Components[i].Value = json.RawMessage(`{"name":"the Lobby","aliases":["foyer"]}`)
		}
	}
	body, _ := json.Marshal(Edit{Components: foyer.Components})
	w, code, msg := call(t, ts, "PUT", "/api/entities/foyer", string(body))
	if code != 200 {
		t.Fatalf("PUT: %d %s", code, msg)
	}
	if got := string(find(w, "foyer").Components[0].Value); !strings.Contains(got, "the Lobby") {
		t.Fatalf("foyer reads back as %s", got)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "world.textproto"))
	// The foyer's other components keep their text, long lines included.
	if !strings.Contains(string(after), `component { [std.room.Room] { first_entry: "$self.description.text" entry: "The clock ticks beside the reception desk." } }`) {
		t.Fatal("the foyer's Room was rewritten though it didn't change")
	}
	// Only the foyer's block changed: every line outside it is kept.
	if !strings.HasPrefix(string(after), string(before[:strings.Index(string(before), `id: "foyer"`)-len("entity { ")])) {
		t.Fatal("the text before the foyer changed")
	}

	_, code, _ = call(t, ts, "POST", "/api/entities", `{"id":"lamp","after":"foyer","components":[{"type":"std.names.Names","value":{"name":"a lamp"}},{"type":"std.placed.Placed","value":{"in":"foyer"}}]}`)
	if code != 200 {
		t.Fatalf("POST: %d", code)
	}
	_, code, _ = call(t, ts, "POST", "/api/entities", `{"id":"lamp","components":[]}`)
	if code != http.StatusBadRequest {
		t.Fatalf("a second lamp: %d, want 400", code)
	}
	_, code, _ = call(t, ts, "PUT", "/api/entities/lamp", `{"components":[{"type":"std.placed.Placed","value":{"in":"nowhere-at-all"}}]}`)
	if code != 200 {
		t.Fatalf("PUT a bad reference: %d", code)
	}
	w, _, _ = call(t, ts, "GET", "/api/world", "")
	if len(w.Problems) == 0 {
		t.Fatal("a Placed in a missing entity isn't a problem")
	}
	w, code, _ = call(t, ts, "DELETE", "/api/entities/lamp", "")
	if code != 200 || find(w, "lamp") != nil || len(w.Problems) > 0 {
		t.Fatalf("DELETE: %d, problems %v", code, w.Problems)
	}
	_, code, _ = call(t, ts, "PUT", "/api/entities/foyer", `{"components":[{"type":"no.such.Thing","value":{}}]}`)
	if code != http.StatusBadRequest {
		t.Fatalf("an unknown component: %d, want 400", code)
	}
}

func TestEditorRefusesWritesFromOtherPages(t *testing.T) {
	ts, _ := serve(t)
	req, _ := http.NewRequest("DELETE", ts.URL+"/api/entities/foyer", nil)
	req.Header.Set("Origin", "https://example.com")
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("got %d, want 403", res.StatusCode)
	}
}
