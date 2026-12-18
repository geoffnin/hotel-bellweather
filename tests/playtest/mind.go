package playtest

import (
	"context"
	"encoding/json"
	"fmt"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"maps"
	"slices"
	"strings"
	"time"
)

// Providers a persona can name.
const (
	ProviderAnthropic = "anthropic"
	ProviderScript    = "script"
)

// PromptVersion changes whenever the bot prompt or turn shape changes, so
// runs with different prompts can be told apart in the event log.
const PromptVersion = "2026-12-14.1"

// Exchange is one past turn: what the bot was shown and what it answered.
type Exchange struct {
	Read  string
	Reply string
}

// Prompt is everything a mind sees for one turn. System is the same for every
// turn of a bot, and History only grows at the end, so providers can cache it.
type Prompt struct {
	System  string
	History []Exchange
	Read    string
	Turn    int
}

// Plan is a mind's decision for one turn.
type Plan struct {
	Goal        string   `json:"goal"`
	Want        string   `json:"want"`
	Commands    []string `json:"commands"`
	InterruptOn []string `json:"interrupt_on"`
	WaitSeconds int      `json:"wait_seconds"`
	NoteKind    string   `json:"note_kind"`
	Note        string   `json:"note"`
	Done        bool     `json:"done"`
}

// Usage is one call's token counts and cost.
type Usage struct {
	Input, CacheWrite, CacheRead, Output int64
	CostUSD                              float64
	Latency                              time.Duration
	StopReason                           string
}

// Mind decides what a bot does next. One adapter per provider implements it.
type Mind interface {
	// Think returns the plan and the reply text to keep in history.
	Think(ctx context.Context, p Prompt) (Plan, string, Usage, error)
	// WorstCase is the most one call with this prompt could cost, for the budget.
	WorstCase(p Prompt) float64
}

const maxCommandsPerTurn = 5
const maxWaitSeconds = 300

// triggerNames maps the names a mind uses to triggers.
var triggerNames = map[string]telemetrypb.Trigger{
	"speech":   telemetrypb.Trigger_TRIGGER_SPEECH,
	"name":     telemetrypb.Trigger_TRIGGER_NAME,
	"movement": telemetrypb.Trigger_TRIGGER_MOVEMENT,
	"npc":      telemetrypb.Trigger_TRIGGER_NPC,
	"room":     telemetrypb.Trigger_TRIGGER_ROOM,
	"action":   telemetrypb.Trigger_TRIGGER_ACTION,
	"world":    telemetrypb.Trigger_TRIGGER_WORLD,
	"failure":  telemetrypb.Trigger_TRIGGER_FAILURE,
}

var noteKinds = map[string]telemetrypb.NoteKind{
	"none":       telemetrypb.NoteKind_NOTE_KIND_UNSPECIFIED,
	"confusing":  telemetrypb.NoteKind_NOTE_KIND_CONFUSING,
	"broken":     telemetrypb.NoteKind_NOTE_KIND_BROKEN,
	"delightful": telemetrypb.NoteKind_NOTE_KIND_DELIGHTFUL,
	"boring":     telemetrypb.NoteKind_NOTE_KIND_BORING,
	"other":      telemetrypb.NoteKind_NOTE_KIND_OTHER,
}

// keys returns a map's keys in a stable order, so the schema, and with it the
// cached prompt, stays identical.
func keys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// planSchema is the JSON schema every mind's reply must match.
func planSchema() map[string]any {
	str := map[string]any{"type": "string"}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             planFields,
		"properties": map[string]any{
			"goal":         str,
			"want":         str,
			"commands":     map[string]any{"type": "array", "items": str},
			"interrupt_on": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": keys(triggerNames)}},
			"wait_seconds": map[string]any{"type": "integer"},
			"note_kind":    map[string]any{"type": "string", "enum": keys(noteKinds)},
			"note":         str,
			"done":         map[string]any{"type": "boolean"},
		},
	}
}

// parsePlan decodes and tidies a reply. Limits are enforced here, whatever the
// model was told.
// planFields are the fields every plan must have. APIs in json_object mode
// don't enforce the schema, so parsePlan checks them itself.
var planFields = []string{"goal", "want", "commands", "interrupt_on", "wait_seconds", "note_kind", "note", "done"}

func parsePlan(text string) (Plan, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &fields); err != nil {
		return Plan{}, fmt.Errorf("reply is not a plan: %w", err)
	}
	for _, f := range planFields {
		if _, ok := fields[f]; !ok {
			return Plan{}, fmt.Errorf("reply is not a plan: it has no %q", f)
		}
	}
	var p Plan
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &p); err != nil {
		return Plan{}, fmt.Errorf("reply is not a plan: %w", err)
	}
	var commands []string
	for _, c := range p.Commands {
		c = strings.TrimSpace(strings.ReplaceAll(c, "\n", " "))
		if c != "" && len(commands) < maxCommandsPerTurn {
			if len(c) > 400 {
				c = c[:400]
			}
			commands = append(commands, c)
		}
	}
	p.Commands = commands
	var triggers []string
	for _, t := range p.InterruptOn {
		if _, ok := triggerNames[t]; ok {
			triggers = append(triggers, t)
		}
	}
	p.InterruptOn = triggers
	p.WaitSeconds = max(0, min(p.WaitSeconds, maxWaitSeconds))
	if _, ok := noteKinds[p.NoteKind]; !ok {
		p.NoteKind = "other"
	}
	if p.NoteKind == "none" {
		p.Note = ""
	}
	return p, nil
}
