package editor

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const scriptedRun = `# proto-message: bellweather.playtest.v1.Run

name: "scripted"
world: "."
groups: 1
group_mix: { size: 1 }
personas: {
  id: "scripted"
  name: "Bot"
  script: "look"
  script: "inventory"
  models: { provider: "script" }
}
clock_speed: 60
brief: "A test."
limits: { budget_usd: 0.01 max_turns_per_bot: 10 }
`

// TestBotsPlayUnsavedEdits runs a scripted bot against the working copy
// through the API and reads its rows, feed and report.
func TestBotsPlayUnsavedEdits(t *testing.T) {
	dir := hotel(t)
	if err := os.MkdirAll(filepath.Join(dir, "playtest", "runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "playtest", "runs", "scripted.textproto"), []byte(scriptedRun), 0o644); err != nil {
		t.Fatal(err)
	}
	w := open(t, dir)
	e := entity(t, w, "car")
	e.GetDescription().GetText().Value = "A car that only exists in the editor."
	if err := w.Update(e); err != nil {
		t.Fatal(err)
	}
	h := Handler(w)
	call := func(method, path string, body any) (int, botStatus) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, "http://localhost:4000"+path, &buf)
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		var out botStatus
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		if rw.Code != 200 {
			t.Logf("%s %s: %d %s", method, path, rw.Code, rw.Body.String())
		}
		return rw.Code, out
	}
	_, s := call("GET", "/api/bots", nil)
	if s.Setup.Folder == "" || len(s.Setup.Runs) != 1 || s.Setup.Runs[0].Name != "scripted" || !s.Setup.Runs[0].Ready {
		t.Fatalf("setup = %+v", s.Setup)
	}
	if code, _ := call("POST", "/api/bots/start", map[string]any{"file": "../world.textproto"}); code != 422 {
		t.Errorf("a file outside runs/: %d, want 422", code)
	}
	if code, _ := call("POST", "/api/bots/start", map[string]any{"file": "runs/scripted.textproto"}); code != 200 {
		t.Fatalf("start: %d", code)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, s = call("GET", "/api/bots", nil)
		if s.Run != nil && !s.Run.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the run didn't finish")
		}
		time.Sleep(50 * time.Millisecond)
	}
	r := s.Run
	if r.Error != "" || len(r.Bots) != 1 || r.Bots[0].Commands != 2 || r.Bots[0].Stopped != "chose to stop playing" {
		t.Fatalf("run = %+v, bots %+v", r, r.Bots)
	}
	if !strings.Contains(r.Report, "| 1 | [Bot](group-01/bot.md) |") || r.Dir == "" {
		t.Errorf("report %q in %s", r.Report, r.Dir)
	}
	var feed strings.Builder
	for _, f := range r.Feed {
		feed.WriteString(f.Line + "\n")
	}
	if !strings.Contains(feed.String(), "> inventory") || !strings.Contains(feed.String(), "stopped: chose to stop playing") {
		t.Errorf("feed:\n%s", feed.String())
	}
	transcript, err := os.ReadFile(filepath.Join(r.Dir, "group-01", "bot.md"))
	if err != nil || !strings.Contains(string(transcript), "only exists in the editor") {
		t.Errorf("the transcript should show the unsaved edit (%v):\n%s", err, transcript)
	}
}
