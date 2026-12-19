package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hotel-bellweather/tests/playtest/playtestpb"

	botrun "hotel-bellweather/tests/playtest"
)

// A decider answers bounded questions about a piece of text with
// probabilities, without writing anything: which of these topics, how far
// along this scale. Gemini's Decisions API does this natively
// (aistudio.google.com/docs/decisions-api); any chat model can stand in by
// answering the same questions in JSON.

// Choice is a question with one answer from a set of options.
type Choice struct {
	Instructions string
	// Options maps an id to what it means.
	Options map[string]string
}

// Scale is a question answered on ordered levels, lowest first.
type Scale struct {
	Instructions string
	Levels       []string
}

// Questions are asked of one input together; they don't see each other.
type Questions struct {
	Choices map[string]Choice
	Scales  map[string]Scale
}

// ChoiceAnswer is the winning option, every option's probability, and how
// sure the model is: the winner's probability.
type ChoiceAnswer struct {
	Choice        string             `json:"choice"`
	Probabilities map[string]float64 `json:"probabilities"`
	Confidence    float64            `json:"confidence"`
}

// ScaleAnswer is the probability of each level and their weighted mean
// index, which can fall between levels.
type ScaleAnswer struct {
	Score         float64   `json:"score"`
	Probabilities []float64 `json:"probabilities"`
	Confidence    float64   `json:"confidence"`
}

type Answers struct {
	Choices map[string]ChoiceAnswer
	Scales  map[string]ScaleAnswer
}

type decider struct {
	// Name is the provider and model, which a calibration is tied to.
	name   string
	decide func(ctx context.Context, input string, q Questions) (Answers, error)
}

// pickDecider finds the first decider in the providers file whose provider
// has a key, or else stands the first writer in. Tests replace it.
var pickDecider = func(worldDir string) (decider, error) {
	folder, ok := findPlaytest(worldDir)
	if !ok {
		return decider{}, errors.New("AI help needs the playtest folder (its providers file names the models it can use); open a world inside the repository checkout")
	}
	ps, err := botrun.LoadProviders(filepath.Join(folder, "providers.textproto"))
	if err != nil {
		return decider{}, err
	}
	names := map[string]bool{}
	for _, p := range ps.GetProviders() {
		names[p.GetApiKeyEnv()] = true
	}
	loadDotEnv(filepath.Join(filepath.Dir(folder), ".env"), names)
	for _, m := range ps.GetDeciders() {
		for _, p := range ps.GetProviders() {
			if p.GetName() != m.GetProvider() || p.GetDecisionsUrl() == "" || (p.GetApiKeyEnv() != "" && os.Getenv(p.GetApiKeyEnv()) == "") {
				continue
			}
			p, model := p, m.GetModel()
			client := &http.Client{Timeout: time.Minute}
			return decider{name: p.GetName() + "/" + model, decide: func(ctx context.Context, input string, q Questions) (Answers, error) {
				return decisionsCall(ctx, client, p, model, input, q)
			}}, nil
		}
	}
	wr, err := pickWriter(worldDir)
	if err != nil {
		return decider{}, err
	}
	return chatDecider(wr), nil
}

// decisionsCall asks Gemini's Decisions API.
func decisionsCall(ctx context.Context, client *http.Client, p *playtestpb.Provider, model, input string, q Questions) (Answers, error) {
	type question struct {
		Type         string `json:"type"`
		Instructions string `json:"instructions"`
		Criteria     any    `json:"criteria"`
	}
	qs := map[string]question{}
	for k, c := range q.Choices {
		qs[k] = question{"choice", c.Instructions, c.Options}
	}
	for k, s := range q.Scales {
		qs[k] = question{"score", s.Instructions, s.Levels}
	}
	body, err := json.Marshal(map[string]any{"model": model, "input": input, "questions": qs})
	if err != nil {
		return Answers{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.GetDecisionsUrl(), bytes.NewReader(body))
	if err != nil {
		return Answers{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if env := p.GetApiKeyEnv(); env != "" {
		req.Header.Set("x-goog-api-key", os.Getenv(env))
	}
	res, err := client.Do(req)
	if err != nil {
		return Answers{}, err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	_ = res.Body.Close()
	if err != nil {
		return Answers{}, err
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return Answers{}, fmt.Errorf("%s: HTTP %d: %s", p.GetName(), res.StatusCode, cmpStr(e.Error.Message, string(data)))
	}
	var got struct {
		Answers map[string]struct {
			Type          string          `json:"type"`
			Choice        string          `json:"choice"`
			Score         float64         `json:"score"`
			Probabilities json.RawMessage `json:"probabilities"`
			Confidence    float64         `json:"confidence"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		return Answers{}, fmt.Errorf("%s: unreadable reply: %w", p.GetName(), err)
	}
	out := Answers{Choices: map[string]ChoiceAnswer{}, Scales: map[string]ScaleAnswer{}}
	for k := range q.Choices {
		a, ok := got.Answers[k]
		if !ok {
			return Answers{}, fmt.Errorf("%s: no answer to %s", p.GetName(), k)
		}
		ca := ChoiceAnswer{Choice: a.Choice, Confidence: a.Confidence}
		if err := json.Unmarshal(a.Probabilities, &ca.Probabilities); err != nil {
			return Answers{}, fmt.Errorf("%s: %s probabilities: %w", p.GetName(), k, err)
		}
		out.Choices[k] = ca
	}
	for k, s := range q.Scales {
		a, ok := got.Answers[k]
		if !ok {
			return Answers{}, fmt.Errorf("%s: no answer to %s", p.GetName(), k)
		}
		// Probabilities are keyed by level index.
		var byLevel map[string]float64
		if err := json.Unmarshal(a.Probabilities, &byLevel); err != nil {
			return Answers{}, fmt.Errorf("%s: %s probabilities: %w", p.GetName(), k, err)
		}
		ps := make([]float64, len(s.Levels))
		for i := range ps {
			ps[i] = byLevel[fmt.Sprint(i)]
		}
		out.Scales[k] = ScaleAnswer{Score: a.Score, Probabilities: ps, Confidence: a.Confidence}
	}
	return out, nil
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return strings.TrimSpace(b)
}

// chatDecider answers decision questions with a chat model asked for
// probabilities in JSON. Its confidences are the model's own guesses,
// coarser than a decision model's.
func chatDecider(wr writer) decider {
	return decider{name: wr.provider + "/" + wr.model, decide: func(ctx context.Context, input string, q Questions) (Answers, error) {
		var b strings.Builder
		b.WriteString("Questions:\n")
		for _, k := range sortedKeys(q.Choices) {
			c := q.Choices[k]
			fmt.Fprintf(&b, "- %s (pick one option): %s\n", k, c.Instructions)
			for _, o := range sortedKeys(c.Options) {
				fmt.Fprintf(&b, "    %s: %s\n", o, c.Options[o])
			}
		}
		for _, k := range sortedKeys(q.Scales) {
			s := q.Scales[k]
			fmt.Fprintf(&b, "- %s (a scale; levels lowest first): %s\n", k, s.Instructions)
			for i, l := range s.Levels {
				fmt.Fprintf(&b, "    %d: %s\n", i, l)
			}
		}
		b.WriteString("\nInput:\n" + input)
		system := "You answer questions about an input with probabilities, never with prose. For a pick-one question, give every option a probability; for a scale, give each level a probability, in order. Each question's probabilities sum to 1. Questions are independent. " +
			`Reply with JSON only: {"<question>": {"<option>": p, ...} for pick-one questions, "<question>": [p0, p1, ...] for scales}.`
		reply, err := wr.call(ctx, system, b.String())
		if err != nil {
			return Answers{}, err
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal([]byte(reply), &got); err != nil {
			return Answers{}, fmt.Errorf("the model's reply isn't the JSON asked for: %w", err)
		}
		out := Answers{Choices: map[string]ChoiceAnswer{}, Scales: map[string]ScaleAnswer{}}
		for k, c := range q.Choices {
			var ps map[string]float64
			if err := json.Unmarshal(got[k], &ps); err != nil {
				return Answers{}, fmt.Errorf("the model's answer to %s isn't options with probabilities", k)
			}
			out.Choices[k] = choiceFrom(c.Options, ps)
		}
		for k, s := range q.Scales {
			var ps []float64
			if err := json.Unmarshal(got[k], &ps); err != nil || len(ps) != len(s.Levels) {
				return Answers{}, fmt.Errorf("the model's answer to %s isn't %d probabilities", k, len(s.Levels))
			}
			a, err := scaleFrom(ps)
			if err != nil {
				return Answers{}, fmt.Errorf("%s: %w", k, err)
			}
			out.Scales[k] = a
		}
		return out, nil
	}}
}

// choiceFrom normalises a choice's probabilities over its options; ties go
// to the alphabetically first option, as in the Decisions API.
func choiceFrom(options map[string]string, ps map[string]float64) ChoiceAnswer {
	sum := 0.0
	clean := map[string]float64{}
	for o := range options {
		v := ps[o]
		if math.IsNaN(v) || v < 0 {
			v = 0
		}
		clean[o] = v
		sum += v
	}
	a := ChoiceAnswer{Probabilities: clean}
	for _, o := range sortedKeys(options) {
		if sum > 0 {
			clean[o] /= sum
		} else {
			clean[o] = 1 / float64(len(options))
		}
		if clean[o] > a.Confidence {
			a.Choice, a.Confidence = o, clean[o]
		}
	}
	return a
}

// scaleFrom normalises a scale's probabilities and takes their mean.
func scaleFrom(ps []float64) (ScaleAnswer, error) {
	sum := 0.0
	for i, v := range ps {
		if math.IsNaN(v) || v < 0 {
			ps[i] = 0
		}
		sum += ps[i]
	}
	if sum == 0 {
		return ScaleAnswer{}, errors.New("no level has any probability")
	}
	a := ScaleAnswer{Probabilities: ps}
	for i := range ps {
		ps[i] /= sum
		a.Score += ps[i] * float64(i)
		a.Confidence = max(a.Confidence, ps[i])
	}
	return a, nil
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
