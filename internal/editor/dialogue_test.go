package editor

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

const clerkFile = "dialogue/clerk.textproto"

func TestDialogueEditIsStampedCheckedAndSaved(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	world0, _ := os.ReadFile(filepath.Join(dir, "world.textproto"))
	d, err := w.Dialogue(clerkFile)
	if err != nil {
		t.Fatal(err)
	}
	d.Lines[0].Text.Value = "Evening. Ask away."
	if err := w.UpdateDialogue(clerkFile, d); err != nil {
		t.Fatal(err)
	}
	got, _ := w.Dialogue(clerkFile)
	if p := got.GetLines()[0].GetText().GetProvenance(); p.GetAuthor() != "Geoff" || p.GetOrigin() != worldpb.Origin_ORIGIN_HUMAN {
		t.Fatalf("line provenance = %v", p)
	}
	if p := got.GetLines()[1].GetText().GetProvenance(); p.GetAuthor() == "Geoff" {
		t.Fatal("unchanged line was stamped")
	}
	if s, _ := w.State(); !s.Dirty || s.Problem != "" {
		t.Fatalf("dirty %v, problem %q", s.Dirty, s.Problem)
	}
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, clerkFile))
	saved := &worldpb.Dialogue{}
	if err := world.DecodeFile(clerkFile, data, saved); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(saved, got) {
		t.Fatal("saved file differs from the working copy")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "world.textproto")); !bytes.Equal(world0, after) {
		t.Fatal("a dialogue edit rewrote world.textproto")
	}
	if s, _ := w.State(); s.Dirty {
		t.Fatal("still dirty after save")
	}
}

// The loader checks dialogue edits like entity edits.
func TestBrokenDialogueIsNotSaved(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	before, _ := os.ReadFile(filepath.Join(dir, clerkFile))
	d, _ := w.Dialogue(clerkFile)
	d.Lines = append(d.Lines, &worldpb.Line{Topic: "nobody", Text: &worldpb.Text{Value: "Who?"}})
	if err := w.UpdateDialogue(clerkFile, d); err != nil {
		t.Fatal(err)
	}
	s, _ := w.State()
	if s.Problem == "" {
		t.Fatal("a line about a missing entity loaded")
	}
	if err := w.Save(); err == nil {
		t.Fatal("saved a world that doesn't load")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, clerkFile)); !bytes.Equal(before, after) {
		t.Fatal("the dialogue file changed")
	}
	if err := w.Revert(); err != nil {
		t.Fatal(err)
	}
	if s, _ := w.State(); s.Dirty || s.Problem != "" {
		t.Fatalf("after revert: dirty %v, problem %q", s.Dirty, s.Problem)
	}
}

func TestDialogueOnlyOpensDialogueFiles(t *testing.T) {
	w := open(t, hotel(t))
	for _, file := range []string{"world.textproto", "../clerk.textproto", "dialogue/nobody.textproto"} {
		if _, err := w.Dialogue(file); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestSaveRefusesDialogueChangedOnDisk(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	d, _ := w.Dialogue(clerkFile)
	d.Lines[0].Text.Value = "Hello."
	if err := w.UpdateDialogue(clerkFile, d); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, clerkFile)
	theirs, _ := os.ReadFile(file)
	theirs = append(theirs, '\n')
	if err := os.WriteFile(file, theirs, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Save(); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("save = %v", err)
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, theirs) {
		t.Fatal("the other change was overwritten")
	}
}

func TestRestoreDialogueKeepsProvenance(t *testing.T) {
	w := open(t, hotel(t))
	before, _ := w.Dialogue(clerkFile)
	d := proto.Clone(before).(*worldpb.Dialogue)
	d.Lines[0].Text.Value = "Hi."
	if err := w.UpdateDialogue(clerkFile, d); err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreDialogue(clerkFile, before); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.Dialogue(clerkFile); !proto.Equal(got, before) {
		t.Fatal("undo didn't put the file back exactly")
	}
}

func TestAPIDialogueRoundTrip(t *testing.T) {
	w := open(t, hotel(t))
	h := Handler(w)
	call := func(method, path string, body any) (int, []byte) {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, "http://localhost:4000"+path, &buf)
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		return rw.Code, rw.Body.Bytes()
	}
	code, body := call("GET", "/api/dialogue?file="+clerkFile, nil)
	if code != 200 {
		t.Fatalf("get: %d %s", code, body)
	}
	var got struct {
		Dialogue map[string]any `json:"dialogue"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	lines := got.Dialogue["lines"].([]any)
	lines[0].(map[string]any)["text"] = map[string]any{"value": "Ask me about the key."}
	if code, body = call("PUT", "/api/dialogue", map[string]any{"file": clerkFile, "dialogue": got.Dialogue}); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, body = call("GET", "/api/dialogue/text?file="+clerkFile, nil); code != 200 || !bytes.Contains(body, []byte("Ask me about the key.")) {
		t.Fatalf("text: %d %s", code, body)
	}
	if code, _ = call("GET", "/api/dialogue?file=world.textproto", nil); code != 404 {
		t.Fatalf("world.textproto as dialogue: %d", code)
	}
	if code, _ = call("PUT", "/api/dialogue", map[string]any{"file": clerkFile, "dialogue": map[string]any{"bogus": 1}}); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
}

func TestSchemaDescribesDialogue(t *testing.T) {
	s := BuildSchema()
	if len(s.Messages["bellweather.world.v2.Dialogue"].Fields) == 0 || len(s.Messages["bellweather.world.v2.Question"].Fields) == 0 {
		t.Fatal("schema lacks the dialogue messages")
	}
}

func TestNewDialogueIsListedAndSavedOnce(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	for _, bad := range []string{"", "../x.textproto", "/abs.textproto", "dialogue/a.txt", "world.textproto", clerkFile, "dialogue/./b.textproto"} {
		if err := w.NewDialogue(bad); err == nil {
			t.Errorf("NewDialogue(%q) was accepted", bad)
		}
	}
	const file = "dialogue/porter/porter.textproto"
	if err := w.NewDialogue(file); err != nil {
		t.Fatal(err)
	}
	if err := w.NewDialogue(file); err == nil {
		t.Fatal("made the same file twice")
	}
	s, _ := w.State()
	if !s.Dirty || s.Problem != "" || !slices.Contains(s.Dialogues, file) {
		t.Fatalf("dirty %v, problem %q, dialogues %v", s.Dirty, s.Problem, s.Dialogues)
	}
	// Speaking it from an NPC loads.
	e, err := w.Create(NewEntity{Template: "npc", ID: "porter", Name: "a porter", In: "foyer"})
	if err != nil {
		t.Fatal(err)
	}
	if e.Speech == nil {
		e.Speech = &worldpb.Speech{}
	}
	e.Speech.Dialogue = file
	if err := w.Update(e); err != nil {
		t.Fatal(err)
	}
	if s, _ := w.State(); s.Problem != "" {
		t.Fatal(s.Problem)
	}
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	if err := world.DecodeFile(file, data, &worldpb.Dialogue{}); err != nil {
		t.Fatal(err)
	}
	if s, _ := w.State(); s.Dirty || !slices.Contains(s.Dialogues, file) {
		t.Fatalf("dirty %v, dialogues %v", s.Dirty, s.Dialogues)
	}
}

func TestNewDialogueIsNotSavedOverAFileThatAppeared(t *testing.T) {
	dir := hotel(t)
	w := open(t, dir)
	const file = "dialogue/porter.textproto"
	if err := w.NewDialogue(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte("# someone else's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Save(); err == nil || !strings.Contains(err.Error(), "appeared") {
		t.Fatalf("Save = %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, file)); string(data) != "# someone else's\n" {
		t.Fatal("the other file was overwritten")
	}
}

func TestHearUsesTheGamesMatching(t *testing.T) {
	w := open(t, hotel(t))
	h, err := w.Hear(clerkFile, "Where's the key?", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if h.Speaker != "clerk" || h.Topic == "key" || h.Unknown == nil || h.Unknown.Topic != "key" || h.Unknown.Word != "key" {
		t.Fatalf("not knowing the key: %+v unknown %+v", h, h.Unknown)
	}
	if h, _ = w.Hear(clerkFile, "Where's the key?", []string{"key"}, false); h.Topic != "key" || h.Rule != "in phrase" {
		t.Fatalf("knowing the key: %+v", h)
	}
	if _, err := w.Hear("dialogue/nobody.textproto", "hello", nil, true); err == nil {
		t.Fatal("heard a file no one speaks")
	}
}
