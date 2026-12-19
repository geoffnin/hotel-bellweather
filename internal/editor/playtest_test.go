package editor

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/world"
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
	if err := pt.start(t.Context(), w, "Ada", nil, startOptions{}); err == nil || !strings.Contains(err.Error(), "doesn't load") {
		t.Fatalf("broken world started: %v", err)
	}
}

// playAPI drives a Handler's playtest API and decodes its answers.
func playAPI(t *testing.T, w *Workspace) func(method, path string, body any) (int, playStatus) {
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
	t.Cleanup(func() { call("POST", "/api/playtest/stop", nil) })
	return call
}

func TestPausedGameHoldsCommandsAndSteps(t *testing.T) {
	call := playAPI(t, open(t, hotel(t)))
	if code, s := call("POST", "/api/playtest/start", map[string]any{"name": "Ada"}); code != 200 || s.State == nil {
		t.Fatalf("start: %d %+v", code, s)
	}
	_, s := call("POST", "/api/playtest/pause", map[string]bool{"paused": true})
	if !s.Paused {
		t.Fatal("not paused")
	}
	frozen := s.Clock
	if code, _ := call("POST", "/api/playtest/command", map[string]string{"text": "look"}); code != 422 {
		t.Fatalf("command while paused: %d", code)
	}
	_, s = call("GET", "/api/playtest", nil)
	if last := s.Entries[len(s.Entries)-1]; last.Error == nil || last.Error.Code != "PAUSED" {
		t.Fatalf("hold not logged: %+v", last)
	}
	if s.State.Next == 0 {
		t.Fatal("the opening has lines to come, but nothing is due")
	}
	before := len(s.Entries)
	_, s = call("POST", "/api/playtest/step", nil)
	if !s.Paused || s.Clock < s.State.Now || s.Clock <= frozen || len(s.Entries) <= before {
		t.Fatalf("step: paused %v clock %d (was %d) entries %d (were %d)", s.Paused, s.Clock, frozen, len(s.Entries), before)
	}
	_, s = call("POST", "/api/playtest/pause", map[string]bool{"paused": false})
	if s.Paused {
		t.Fatal("still paused")
	}
}

func TestBreakpointPausesOnChange(t *testing.T) {
	call := playAPI(t, open(t, hotel(t)))
	call("POST", "/api/playtest/start", map[string]any{"name": "Ada", "breakpoints": []string{"flag:debugged", "car"}})
	code, s := call("POST", "/api/playtest/edit", map[string]any{"flag": "debugged", "on": true})
	if code != 200 || !s.Paused || s.Hit < 0 {
		t.Fatalf("flag breakpoint: %d paused %v hit %d", code, s.Paused, s.Hit)
	}
	last := s.History[len(s.History)-1]
	if last.Seq != s.Hit || last.Label != "editor sets flag debugged" || len(last.Changes) != 1 || last.Changes[0].Text != "flag debugged is set" {
		t.Fatalf("history: %+v", last)
	}
	if !slices.Contains(s.State.Flags, "debugged") {
		t.Fatalf("flags: %v", s.State.Flags)
	}
	call("POST", "/api/playtest/pause", map[string]bool{"paused": false})
	_, s = call("POST", "/api/playtest/edit", map[string]any{"entity": "car", "set": "inspected"})
	if !s.Paused || !slices.Contains(s.State.States, "car.inspected") {
		t.Fatalf("entity breakpoint: paused %v states %v", s.Paused, s.State.States)
	}
	if code, _ := call("POST", "/api/playtest/edit", map[string]any{"entity": "nobody", "set": "x"}); code != 422 {
		t.Fatalf("edit of a missing entity: %d", code)
	}
	_, s = call("PUT", "/api/playtest/breakpoints", map[string]any{"breakpoints": []string{" ", "car", "car"}})
	if !slices.Equal(s.Breakpoints, []string{"car"}) {
		t.Fatalf("breakpoints: %v", s.Breakpoints)
	}
}

func TestGameClientJoinsTheLobby(t *testing.T) {
	call := playAPI(t, open(t, hotel(t)))
	_, s := call("POST", "/api/playtest/start", map[string]any{"name": "Ada", "lobby": true})
	if s.Server == "" || s.Code == "" || s.State == nil || s.State.Started {
		t.Fatalf("lobby start: %+v", s)
	}
	// Without a client command, the answer says how to start one by hand.
	t.Setenv(clientEnv, "")
	if code, _ := call("POST", "/api/playtest/client", map[string]string{"name": "Bo"}); code != 422 {
		t.Fatalf("client without a command: %d", code)
	}
	// The client is any command; this one records what it was given.
	out := filepath.Join(t.TempDir(), "args")
	script := filepath.Join(t.TempDir(), "client.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(clientEnv, script+" --path client")
	if code, _ := call("POST", "/api/playtest/client", map[string]string{"name": "Bo"}); code != 200 {
		t.Fatalf("client: %d", code)
	}
	var args []byte
	for range 50 {
		if args, _ = os.ReadFile(out); len(args) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	want := "--path client -- --server=" + s.Server + " --join=" + s.Code + " --name=Bo --relay=none\n"
	if string(args) != want {
		t.Fatalf("client args %q, want %q", args, want)
	}
	// A client joins over the loopback WebSocket like any other.
	conn, res, err := websocket.DefaultDialer.Dial(s.Server, nil)
	if res != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, r := range []map[string]any{{"id": "1", "op": "login", "version": 1, "name": "Bo"}, {"id": "2", "op": "join", "code": s.Code}} {
		if err := conn.WriteJSON(r); err != nil {
			t.Fatal(err)
		}
		for {
			var m map[string]any
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			if err := conn.ReadJSON(&m); err != nil {
				t.Fatal(err)
			}
			if m["id"] == r["id"] {
				if m["ok"] != true {
					t.Fatalf("%s: %v", r["op"], m)
				}
				break
			}
		}
	}
	// Once the client joins, the editor's player leaves the lobby to it:
	// the debugger only watches.
	for range 100 {
		if _, s = call("GET", "/api/playtest", nil); s.Watching && len(s.State.Players) == 1 && s.Game == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !s.Watching || len(s.State.Players) != 1 || s.State.Players[0].Name != "Bo" || s.Game != nil {
		t.Fatalf("after the client joined: watching %v, players %+v, game %v", s.Watching, s.State.Players, s.Game)
	}
	// The client's player is host now, so it can start the game, and the
	// debugger sees what the game tells it.
	if err := conn.WriteJSON(map[string]any{"id": "3", "op": "command", "version": 1, "text": "start"}); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if _, s = call("GET", "/api/playtest", nil); s.State.Started {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !s.State.Started {
		t.Fatal("the client's player couldn't start the game")
	}
	heard := false
	for _, e := range s.Entries {
		heard = heard || slices.Contains(e.To, "Bo")
	}
	if !heard {
		t.Fatalf("the debugger heard nothing sent to Bo: %+v", s.Entries)
	}
}

// TestTryFromHere starts a game in a chosen room, with facts set and a
// thing carried, so a late beat can be tried without playing up to it.
func TestTryFromHere(t *testing.T) {
	w := open(t, hotel(t))
	h := Handler(w)
	call := func(method, path string, body any) (int, playStatus, string) {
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
		return rw.Code, out, rw.Body.String()
	}
	t.Cleanup(func() { call("POST", "/api/playtest/stop", nil) })
	from := map[string]any{"room": "hallway", "facts": []string{"flag:door-revealed", "state:panel.powered"}, "carry": []string{"key"}}
	code, s, body := call("POST", "/api/playtest/start", map[string]any{"name": "Ada", "from": from})
	if code != 200 {
		t.Fatalf("start: %d %s", code, body)
	}
	var notes, text strings.Builder
	for _, e := range s.Entries {
		notes.WriteString(e.Note)
		text.Write(e.Message)
	}
	if !strings.Contains(notes.String(), "Started in Hallway with 2 facts set, carrying brass key") {
		t.Fatalf("note: %q", notes.String())
	}
	if !strings.Contains(text.String(), "unnumbered door") {
		t.Fatalf("hallway text without the door-revealed addition: %s", text.String())
	}
	if code, _, body := call("POST", "/api/playtest/command", map[string]string{"text": "east"}); code != 200 {
		t.Fatalf("east through the revealed door: %d %s", code, body)
	}
	if code, _, body := call("POST", "/api/playtest/command", map[string]string{"text": "inventory"}); code != 200 {
		t.Fatalf("inventory: %d %s", code, body)
	}
	_, s, _ = call("GET", "/api/playtest", nil)
	text.Reset()
	for _, e := range s.Entries {
		text.Write(e.Message)
	}
	if !strings.Contains(text.String(), "brass key") || !strings.Contains(text.String(), "Unnumbered") {
		t.Fatalf("after east and inventory: %s", text.String())
	}
	if code, _, body := call("POST", "/api/playtest/start", map[string]any{"from": map[string]any{"facts": []string{"state:nobody.nothing"}}}); code == 200 {
		t.Fatalf("unknown state accepted: %s", body)
	}
}

// The game itself records each beat the first time it holds, with the
// command that did it, so a beat that holds only for a moment is still
// seen.
func TestPlaytestSeesBeats(t *testing.T) {
	w := open(t, hotel(t))
	h := Handler(w)
	call := func(method, path string, body any) playStatus {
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
		if rw.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, rw.Code, rw.Body.String())
		}
		var out playStatus
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return out
	}
	from := map[string]any{"room": "foyer", "facts": []string{}, "carry": []string{}}
	call("POST", "/api/playtest/start", map[string]any{"name": "Ada", "from": from})
	t.Cleanup(func() { call("POST", "/api/playtest/stop", nil) })
	seen := func(s playStatus) map[string]beatSeen {
		out := map[string]beatSeen{}
		for _, b := range s.Seen {
			out[b.Beat] = b
		}
		return out
	}
	s := seen(call("GET", "/api/playtest", nil))
	if _, ok := s["beat-ride"]; !ok {
		t.Errorf("the lobby beat wasn't seen: %+v", s)
	}
	if b, ok := s["beat-arrival"]; !ok || b.Why != "the game started" {
		t.Errorf("the start beat: %+v", b)
	}
	if _, ok := s["beat-door"]; ok {
		t.Fatal("the door beat was seen before anyone rang the bell")
	}
	call("POST", "/api/playtest/command", map[string]string{"text": "use bell"})
	b, ok := seen(call("GET", "/api/playtest", nil))["beat-door"]
	if !ok || b.Label != "> use bell" || b.Why != "door-revealed was set" || b.Seq < 0 {
		t.Fatalf("the door beat: %+v", b)
	}
}

func TestBeatHoldsSaysWhy(t *testing.T) {
	snap := game.Snapshot{
		Started:   true,
		Flags:     []string{"door-revealed"},
		States:    []string{"phone.answered"},
		Locations: map[string]string{"player:a": "hidden-room", "key": "foyer"},
		Players:   []game.SnapPlayer{{ID: "player:a", Name: "Ada"}},
	}
	names := map[string]string{"hidden-room": "Unnumbered room", "phone": "wall telephone"}
	for _, c := range []struct {
		o    world.Observed
		ok   bool
		says string
	}{
		{world.Observed{Enters: "hidden-room"}, true, "Ada walked into Unnumbered room"},
		{world.Observed{Enters: "foyer"}, false, ""},
		{world.Observed{Conditions: []world.Condition{{Entity: "phone", State: "answered"}}}, true, "wall telephone is answered"},
		{world.Observed{Conditions: []world.Condition{{Entity: "phone", State: "answered", Unset: true}}}, false, ""},
		{world.Observed{Conditions: []world.Condition{{Entity: "key", In: "foyer"}, {Entity: "phone", State: "lit", Unset: true}}}, true, "key is in foyer and not: wall telephone is lit"},
		{world.Observed{}, false, ""},
	} {
		ok, says := beatHolds(c.o, snap, names)
		if ok != c.ok || (ok && says != c.says) {
			t.Errorf("%+v: %v %q, want %v %q", c.o, ok, says, c.ok, c.says)
		}
	}
}
