package editor

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// TestPlaytestPlaysUnsavedEdits starts a game from the working copy, so an
// edit shows in play before it is saved.
func TestPlaytestPlaysUnsavedEdits(t *testing.T) {
	w := open(t, hotel(t))
	e := entity(t, w, "car")
	e.GetDescription().GetText().Value = "A car that only exists in the editor."
	if err := w.Update(e); err != nil {
		t.Fatal(err)
	}
	h := Handler(w)
	call := func(method, path string, body any) (int, playStatus) {
		t.Helper()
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
		var out playStatus
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return rw.Code, out
	}
	if code, _ := call("POST", "/api/playtest/command", map[string]string{"text": "look"}); code != 409 {
		t.Fatalf("command before start: %d", code)
	}
	code, s := call("POST", "/api/playtest/start", map[string]string{"name": "Ada"})
	if code != 200 || !s.Running || s.Game == nil || s.Game.Self.Name != "Ada" || s.Game.Phase == "lobby" {
		t.Fatalf("start: %d %+v", code, s)
	}
	if s.Revision != w.Revision() {
		t.Fatalf("revision %d, want %d", s.Revision, w.Revision())
	}
	t.Cleanup(func() { call("POST", "/api/playtest/stop", nil) })
	last := s.Entries[len(s.Entries)-1].Seq
	if code, _ := call("POST", "/api/playtest/command", map[string]string{"text": "look"}); code != 200 {
		t.Fatalf("look: %d", code)
	}
	_, s = call("GET", "/api/playtest?after="+strconv.Itoa(last), nil)
	if len(s.Entries) == 0 || s.Entries[0].Typed != "look" {
		t.Fatalf("log after look: %+v", s.Entries)
	}
	var text strings.Builder
	for _, e := range s.Entries {
		text.Write(e.Message)
	}
	if !strings.Contains(text.String(), "only exists in the editor") {
		t.Fatalf("look didn't show the unsaved description: %s", text.String())
	}
	// A refused command is logged with its error.
	if code, _ := call("POST", "/api/playtest/command", map[string]string{"text": "take the moon"}); code != 422 {
		t.Fatalf("refused command: %d", code)
	}
	_, s = call("GET", "/api/playtest", nil)
	if s.Entries[len(s.Entries)-1].Error == nil {
		t.Fatalf("refusal not logged: %+v", s.Entries[len(s.Entries)-1])
	}
	gen := s.Generation
	_, s = call("POST", "/api/playtest/stop", nil)
	if s.Running || s.Generation != gen {
		t.Fatalf("stop: %+v", s)
	}
}

func TestPlaytestRefusesABrokenWorld(t *testing.T) {
	w := open(t, hotel(t))
	e := entity(t, w, "car")
	e.GetLocation().In = "nowhere"
	if err := w.Update(e); err != nil {
		t.Fatal(err)
	}
	pt := &playtest{}
	if err := pt.start(t.Context(), w, "Ada"); err == nil || !strings.Contains(err.Error(), "doesn't load") {
		t.Fatalf("broken world started: %v", err)
	}
}
