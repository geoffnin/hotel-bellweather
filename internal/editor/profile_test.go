package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hotel-bellweather/internal/dialogue"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
	"hotel-bellweather/tests/playtest/playtestpb"
)

// wordModel embeds a sentence as the normalised sum of its words' hashes,
// so sentences that share words are similar. It stands in for the local
// model, which tests don't download.
type wordModel struct{}

func (wordModel) Embed(s string) []float32 {
	v := make([]float32, 64)
	for _, w := range strings.Fields(s) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(w))
		v[h.Sum32()%64]++
	}
	n := float32(0)
	for _, x := range v {
		n += x * x
	}
	if n > 0 {
		for i := range v {
			v[i] /= float32(math.Sqrt(float64(n)))
		}
	}
	return v
}

func fakeLocal(t *testing.T) {
	t.Helper()
	old := localModel
	localModel = func() (dialogue.Embedder, error) { return wordModel{}, nil }
	t.Cleanup(func() { localModel = old })
}

// A judge that puts every line at the steps given, with probability p,
// and spreads the rest over the other steps.
func fixedJudge(steps map[string]int, p float64) decider {
	return decider{name: "test/judge", decide: func(_ context.Context, _ string, q Questions) (Answers, error) {
		out := Answers{Scales: map[string]ScaleAnswer{}}
		for k, s := range q.Scales {
			ps := make([]float64, len(s.Levels))
			for i := range ps {
				ps[i] = (1 - p) / float64(len(ps)-1)
			}
			ps[steps[k]+2] = p
			a, err := scaleFrom(ps)
			if err != nil {
				return Answers{}, err
			}
			out.Scales[k] = a
		}
		return out, nil
	}}
}

func TestSuggestPicksTheWidestGapWithFewestMistakes(t *testing.T) {
	th, n := suggest([]float64{0.6, 0.7, 0.8}, []float64{0.2, 0.3})
	if n != 0 || th != 0.45 {
		t.Fatalf("separable: %v %d", th, n)
	}
	th, n = suggest([]float64{0.5, 0.9}, []float64{0.6, 0.1})
	if n != 1 {
		t.Fatalf("overlapping: %v %d", th, n)
	}
	if th, n = suggest([]float64{0}, nil); th != 0 || n != 0 {
		t.Fatalf("a match at zero needs threshold zero: %v %d", th, n)
	}
}

func TestScalesAndChoicesNormalise(t *testing.T) {
	a, err := scaleFrom([]float64{0, 0, 1, 1, 2})
	if err != nil || math.Abs(a.Score-3.25) > 1e-9 || a.Confidence != 0.5 {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := scaleFrom([]float64{0, -1, 0}); err == nil {
		t.Fatal("a scale with no probability passed")
	}
	c := choiceFrom(map[string]string{"b": "", "a": ""}, map[string]float64{"a": 1, "b": 1})
	if c.Choice != "a" || c.Confidence != 0.5 {
		t.Fatalf("a tie goes to the first option: %+v", c)
	}
}

// The Decisions API is asked score questions in its own format, and its
// answers are read back by level index.
func TestDecisionsCallSpeaksTheDecisionsAPI(t *testing.T) {
	t.Setenv("TEST_DECIDE_KEY", "k")
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Model     string `json:"model"`
			Input     string `json:"input"`
			Questions map[string]struct {
				Type     string   `json:"type"`
				Criteria []string `json:"criteria"`
			} `json:"questions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		q := req.Questions["tone_mood"]
		if r.Header.Get("x-goog-api-key") != "k" || req.Model != "gemini-decision-2" || req.Input != "Hm." || q.Type != "score" || len(q.Criteria) != 5 {
			http.Error(rw, `{"error":{"code":400,"message":"bad request"}}`, http.StatusBadRequest)
			return
		}
		_, _ = rw.Write([]byte(`{"answers":{"tone_mood":{"type":"score","score":1.2,"legend":{"0":"a"},"probabilities":{"0":0.1,"1":0.6,"2":0.3,"3":0,"4":0},"confidence":0.6}},"usage":{"total_output_tokens":0}}`))
	}))
	defer srv.Close()
	p := &playtestpb.Provider{Name: "gemini", DecisionsUrl: srv.URL, ApiKeyEnv: "TEST_DECIDE_KEY"}
	q := Questions{Scales: map[string]Scale{"tone_mood": {Instructions: "How?", Levels: []string{"a", "b", "c", "d", "e"}}}}
	a, err := decisionsCall(context.Background(), srv.Client(), p, "gemini-decision-2", "Hm.", q)
	if err != nil {
		t.Fatal(err)
	}
	if s := a.Scales["tone_mood"]; s.Score != 1.2 || s.Probabilities[1] != 0.6 || s.Confidence != 0.6 {
		t.Fatalf("%+v", s)
	}
	if _, err := decisionsCall(context.Background(), srv.Client(), p, "gemini-decision-2", "other", q); err == nil || !strings.Contains(err.Error(), "bad request") {
		t.Fatalf("an API error reads as %v", err)
	}
}

// A chat model can stand in for the Decisions API.
func TestChatDeciderReadsProbabilities(t *testing.T) {
	d := chatDecider(writer{provider: "p", model: "m", call: func(_ context.Context, _, user string) (string, error) {
		if !strings.Contains(user, "tone_mood (a scale") {
			return "", errors.New("the scale wasn't asked")
		}
		return `{"tone_mood": [0, 0, 0, 2, 2], "topic": {"a": 3, "b": 1}}`, nil
	}})
	a, err := d.decide(context.Background(), "x", Questions{
		Choices: map[string]Choice{"topic": {Options: map[string]string{"a": "", "b": ""}}},
		Scales:  map[string]Scale{"tone_mood": {Levels: make([]string, 5)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Scales["tone_mood"].Score != 3.5 || a.Choices["topic"].Choice != "a" || a.Choices["topic"].Confidence != 0.75 {
		t.Fatalf("%+v", a)
	}
}

func TestJudgeReadsToneOnTheProfilesAxes(t *testing.T) {
	w := open(t, hotel(t))
	j, err := w.Judge(context.Background(), fixedJudge(map[string]int{"tone_politeness": -2, "tone_formality": 1, "tone_warmth": 0}, 0.8), "clerk", "Get out.", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Axes) != 3 || j.Axes[0].Axis != "politeness" || j.Axes[0].At > -1.5 || j.Axes[1].At < 0.5 {
		t.Fatalf("%+v", j.Axes)
	}
	if _, err := w.Judge(context.Background(), fixedJudge(nil, 1), "bell", "x", false); err == nil {
		t.Fatal("judged for an entity without a profile")
	}
}

// Topic matching runs locally, against the profile's asks only; the test
// sentences calibrate its threshold without being matched against.
func TestCalibrationReportsScoresByGroup(t *testing.T) {
	fakeLocal(t)
	w := open(t, hotel(t))
	cases, err := w.TopicCases("clerk")
	if err != nil || len(cases) < 10 {
		t.Fatalf("the clerk's test sentences: %d %v", len(cases), err)
	}
	m, err := w.Match("clerk", "where is the key")
	if err != nil || m.Topic != "key" || m.Score < 0.99 || !m.Matched {
		t.Fatalf("an ask matches itself: %+v %v", m, err)
	}
	c, err := w.Calibrate("clerk", []TestCase{
		{Says: "where is the key please", Topic: "key"},
		{Says: "where is the lounge now", Topic: "lounge"},
		{Says: "blorp", Topic: ""},
		{Says: "who is the manager", Topic: "bell"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Match) != 2 || len(c.Reject) != 1 || c.Wrong != 1 || c.Mistakes != 1 || c.Suggested <= c.Reject[0] || c.Suggested > min(c.Match[0], c.Match[1]) {
		t.Fatalf("%+v", c)
	}
	if c.Results[0].Expects != "match" || c.Results[2].Expects != "nothing" || c.Results[3].Pass {
		t.Fatalf("expectations: %+v", c.Results)
	}
}

// A counter-example beats a topic: the line closest to it matches nothing,
// and the report says which counter-example blocked it.
func TestCounterExamplesBlockATopic(t *testing.T) {
	fakeLocal(t)
	w := open(t, hotel(t))
	_, p, err := w.profileOf("clerk")
	if err != nil {
		t.Fatal(err)
	}
	p.Asks[0].Not = []*worldpb.Text{{Value: "my grandfather collected keys"}}
	ix, err := matcher(p)
	if err != nil {
		t.Fatal(err)
	}
	m := match(ix, "my grandfather collected keys")
	if m.Outcome != "none" || m.Blocked != "my grandfather collected keys" || m.Topic == "" {
		t.Fatalf("%+v", m)
	}
	if m := match(ix, "where is the key"); m.Outcome != "answer" || m.Margin <= 0 {
		t.Fatalf("%+v", m)
	}
}

func TestTopicCasesSaveAndLoad(t *testing.T) {
	w := open(t, hotel(t))
	if err := w.SaveTopicCases("clerk", []TestCase{{Says: " key? ", Topic: "key"}, {Says: "  "}, {Says: "gibberish"}}); err != nil {
		t.Fatal(err)
	}
	got, err := w.TopicCases("clerk")
	if err != nil || len(got) != 2 || got[0].Says != "key?" || got[0].Topic != "key" || got[1].Topic != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := w.SaveTopicCases("clerk", []TestCase{{Says: "x", Topic: "spoon"}}); err == nil {
		t.Fatal("saved a case about a topic that isn't an entity")
	}
	if err := w.SaveTopicCases("clerk", []TestCase{{Says: "key or lounge", Between: []string{"key", "lounge"}}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.TopicCases("clerk"); len(got) != 1 || len(got[0].Between) != 2 {
		t.Fatalf("a clarify case: %+v", got)
	}
	if err := w.SaveTopicCases("clerk", []TestCase{{Says: "x", Topic: "key", Between: []string{"key", "lounge"}}}); err == nil {
		t.Fatal("saved a case that must both match and clarify")
	}
}

func TestWriteAsksForVariantsInTheCharactersVoice(t *testing.T) {
	w := open(t, hotel(t))
	var asked string
	wr := writer{provider: "p", model: "m", call: func(_ context.Context, _, user string) (string, error) {
		asked = user
		return `{"lines": ["One.", " ", "Two.", "Three."]}`, nil
	}}
	d, err := w.Write(context.Background(), wr, WriteRequest{Entity: "clerk", Topic: "key", At: []int32{0, 0, -2}, Do: "annoyed, refuses", Count: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Quiet, proper and brief", "warmth -2 (very annoyed)", "annoyed, refuses", "Write 2 lines", "beside the cold tea", "[in the game today]"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if len(d.Drafts) != 2 || !bytes.Contains(d.Drafts[0], []byte(`"ORIGIN_AI"`)) || !bytes.Contains(d.Drafts[1], []byte("Two.")) {
		t.Fatalf("%s", d.Drafts)
	}
	if _, err := w.Write(context.Background(), wr, WriteRequest{Entity: "clerk", Topic: "key", At: []int32{0, 0}, Line: "x", Count: 1}); err == nil {
		t.Fatal("wrote for a point with too few steps")
	}
}

// Filling writes the points between anchors from the anchors near them,
// and each line's fit is the judge's lowest probability for its steps.
func TestFillWritesBetweenAnchorsAndScoresFit(t *testing.T) {
	w := open(t, hotel(t))
	var asked string
	wr := writer{provider: "p", model: "m", call: func(_ context.Context, _, user string) (string, error) {
		asked = user
		return `{"lines": ["Mm. The lounge.", "Do find it yourself."]}`, nil
	}}
	judge := fixedJudge(map[string]int{"tone_politeness": 0, "tone_formality": 0, "tone_warmth": 0}, 0.7)
	got, err := w.Fill(context.Background(), wr, judge, FillRequest{Entity: "clerk", Topic: "key", Points: [][]int32{{0, 0, 0}, {-2, 0, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, "Of course. You'll find the brass key") || !strings.Contains(asked, "2. politeness -2 (very rude)") {
		t.Fatalf("prompt: %s", asked)
	}
	if got[0].Fit != 0.7 || got[1].Fit != 0.075 {
		t.Fatalf("fits %v %v", got[0].Fit, got[1].Fit)
	}
	if _, err := w.Fill(context.Background(), wr, judge, FillRequest{Entity: "clerk", Topic: "bell", Points: [][]int32{{0, 0, 0}}}); err == nil {
		t.Fatal("filled a topic with no anchors")
	}
	if _, err := w.Fill(context.Background(), wr, judge, FillRequest{Entity: "clerk", Topic: "key", Points: [][]int32{{3, 0, 0}}}); err == nil || !strings.Contains(err.Error(), "steps run from") {
		t.Fatalf("filled a point off the matrix: %v", err)
	}
}

func TestProfileRoutes(t *testing.T) {
	fakeLocal(t)
	old := pickDecider
	pickDecider = func(string) (decider, error) { return fixedJudge(map[string]int{}, 0.6), nil }
	t.Cleanup(func() { pickDecider = old })
	h := Handler(open(t, hotel(t)))
	call := func(path string, body any) (int, map[string]any) {
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(body)
		r := httptest.NewRequest("POST", "http://localhost:4000"+path, &buf)
		r.Header.Set("X-Bellweather-Editor", "1")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		var out map[string]any
		_ = json.Unmarshal(rw.Body.Bytes(), &out)
		return rw.Code, out
	}
	if code, out := call("/api/profile/judge", map[string]any{"entity": "clerk", "text": "Hello."}); code != 200 || len(out["axes"].([]any)) != 3 {
		t.Fatalf("judge: %d %v", code, out)
	}
	if code, out := call("/api/profile/match", map[string]any{"entity": "clerk", "text": "where is the lounge"}); code != 200 || out["topic"] != "lounge" {
		t.Fatalf("match: %d %v", code, out)
	}
	if code, out := call("/api/profile/calibrate", map[string]any{"entity": "clerk", "cases": []any{map[string]any{"says": "the bell", "topic": "bell"}}}); code != 200 || out["model"] != modelName {
		t.Fatalf("calibrate: %d %v", code, out)
	}
	if code, _ := call("/api/profile/judge", map[string]any{"entity": "nobody", "text": "x"}); code != 404 {
		t.Fatalf("judge for nobody: %d", code)
	}
}

// Writers read the sheet without the template's comments or the sections
// left empty.
func TestSheetTextDropsCommentsAndEmptySections(t *testing.T) {
	md := ProfileSheet
	md = strings.Replace(md, "<!-- Who they are in the story, in a line or two. -->", "<!-- Who they are in the story, in a line or two. -->\nThe night clerk.", 1)
	got := sheetText(md)
	if got != "## Who they are\n\nThe night clerk." {
		t.Fatalf("%q", got)
	}
	if sheetText(ProfileSheet) != "" {
		t.Fatal("an untouched template reads as something")
	}
}
