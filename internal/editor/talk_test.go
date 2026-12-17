package editor

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestTalkReplaysTheChatOnTheWorkingCopy chats with the clerk from a chosen
// setup: unsaved line edits answer, refused commands are reported and
// change nothing, and the state after the chat comes back.
func TestTalkReplaysTheChatOnTheWorkingCopy(t *testing.T) {
	w := open(t, hotel(t))
	d, err := w.Dialogue(clerkFile)
	if err != nil {
		t.Fatal(err)
	}
	d.Lines[0].Text.Value = "Evening. The {key} is the only thing anyone asks about."
	if err := w.UpdateDialogue(clerkFile, d); err != nil {
		t.Fatal(err)
	}
	h := Handler(w)
	call := func(req talkRequest) (int, talkResponse, string) {
		t.Helper()
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(req); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "http://localhost:4000/api/talk", &buf)
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		var out talkResponse
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return rw.Code, out, rw.Body.String()
	}
	code, res, body := call(talkRequest{NPC: "clerk", Carrying: []string{"key"}, Typed: []string{"talk clerk", "fly to the moon", "charm clerk about key", "show key to clerk"}})
	if code != 200 || len(res.Turns) != 4 {
		t.Fatalf("talk: %d %s", code, body)
	}
	said := func(i int) string {
		var text []string
		for _, e := range res.Turns[i].Said {
			text = append(text, e.Text)
		}
		return strings.Join(text, "\n")
	}
	if !strings.Contains(said(0), "the only thing anyone asks about") {
		t.Fatalf("unsaved greeting: %q", said(0))
	}
	if res.Turns[1].Error == nil {
		t.Fatalf("unknown command: %+v", res.Turns[1])
	}
	if !strings.Contains(said(2), "Between us") || !strings.Contains(said(3), "That's the one") {
		t.Fatalf("charm %q, show %q", said(2), said(3))
	}
	if res.State.Rapport != 1 || !slices.Contains(res.State.Topics, "key") || !slices.Equal(res.State.Carrying, []string{"key"}) {
		t.Fatalf("state: %+v", res.State)
	}
	if code, _, _ := call(talkRequest{NPC: "bell"}); code != 422 {
		t.Fatalf("a thing that can't talk: %d", code)
	}
}
