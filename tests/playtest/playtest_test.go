package playtest

import (
	"context"
	"errors"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"hotel-bellweather/tests/playtest/playtestpb"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

func TestSampleRunLoads(t *testing.T) {
	c, err := Load(filepath.Join(root, "playtest/runs/quick.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Personas) < 4 || c.Prices.GetChecked() == "" || c.Run.Limits.MaxContextTokens == 0 {
		t.Fatalf("sample run loaded incompletely: %d personas, prices %q", len(c.Personas), c.Prices.GetChecked())
	}
	for _, p := range c.Personas {
		for _, m := range p.Models {
			if c.price(m.Provider, m.Model) == nil {
				t.Errorf("no price for %s/%s", m.Provider, m.Model)
			}
		}
	}
}

// scriptedConfig is a run of one group of size bots, all on one scripted persona.
func scriptedConfig(size int, script ...string) *Config {
	return &Config{
		Run: &playtestpb.Run{Name: "test", World: "tests/worlds/observatory", Groups: 1, ClockSpeed: MaxClockSpeed,
			Brief:    "A test world.",
			GroupMix: []*playtestpb.GroupSize{{Size: int32(size)}},
			Limits:   &playtestpb.Limits{MaxTurnsPerBot: 20, BudgetUsd: 0.01}},
		Prices: &playtestpb.Prices{},
		Personas: []*playtestpb.Persona{{Id: "scripted", Name: "Bot", Script: script,
			Models: []*playtestpb.ModelChoice{{Provider: ProviderScript}}}},
	}
}

func TestLimitsAreCapped(t *testing.T) {
	for name, edit := range map[string]func(*Config){
		"budget":       func(c *Config) { c.Run.Limits.BudgetUsd = MaxBudgetUSD + 1 },
		"group size":   func(c *Config) { c.Run.GroupMix[0].Size = 5 },
		"turns":        func(c *Config) { c.Run.Limits.MaxTurnsPerBot = MaxTurnsPerBot + 1 },
		"speed":        func(c *Config) { c.Run.ClockSpeed = MaxClockSpeed * 2 },
		"provider":     func(c *Config) { c.Personas[0].Models[0].Provider = "mystery" },
		"NaN budget":   func(c *Config) { c.Run.Limits.BudgetUsd = math.NaN() },
		"NaN speed":    func(c *Config) { c.Run.ClockSpeed = math.NaN() },
		"group weight": func(c *Config) { c.Run.GroupMix[0].Weight = -1 },
		"huge weight":  func(c *Config) { c.Personas[0].Models[0].Weight = 1e308 },
		"model weight": func(c *Config) { c.Personas[0].Models[0].Weight = -1 },
		"negative price": func(c *Config) {
			c.Personas[0].Models[0] = &playtestpb.ModelChoice{Provider: ProviderAnthropic, Model: "m"}
			c.Prices = &playtestpb.Prices{Models: []*playtestpb.ModelPrice{{Provider: ProviderAnthropic, Model: "m",
				Rates: &playtestpb.Rates{Input: 1, Output: -1}}}}
		},
		"zero long rates": func(c *Config) {
			c.Personas[0].Models[0] = &playtestpb.ModelChoice{Provider: ProviderAnthropic, Model: "m"}
			c.Prices = &playtestpb.Prices{Models: []*playtestpb.ModelPrice{{Provider: ProviderAnthropic, Model: "m",
				Rates: &playtestpb.Rates{Input: 1, Output: 1}, LongPromptTokens: 1, LongRates: &playtestpb.Rates{}}}}
		},
		"free with rates": func(c *Config) {
			c.Personas[0].Models[0] = &playtestpb.ModelChoice{Provider: ProviderAnthropic, Model: "m"}
			c.Prices = &playtestpb.Prices{Models: []*playtestpb.ModelPrice{{Provider: ProviderAnthropic, Model: "m",
				Free: true, Rates: &playtestpb.Rates{Input: 1, Output: 1}}}}
		},
		"plain http": func(c *Config) {
			c.Providers = []*playtestpb.Provider{{Name: "p", BaseUrl: "http://example.com"}}
		},
		"http to another host behind localhost@": func(c *Config) {
			c.Providers = []*playtestpb.Provider{{Name: "p", BaseUrl: "http://localhost@example.com/v1"}}
		},
		"http to a host that starts with 127.0.0.1": func(c *Config) {
			c.Providers = []*playtestpb.Provider{{Name: "p", BaseUrl: "http://127.0.0.1.example.com/v1"}}
		},
		"bad format": func(c *Config) {
			c.Providers = []*playtestpb.Provider{{Name: "p", BaseUrl: "https://example.com", ResponseFormat: "xml"}}
		},
		"unknown provider": func(c *Config) {
			c.Personas[0].Models[0] = &playtestpb.ModelChoice{Provider: "nobody", Model: "m"}
		},
		"no price": func(c *Config) {
			c.Personas[0].Models[0] = &playtestpb.ModelChoice{Provider: ProviderAnthropic, Model: "claude-haiku-5-5"}
		},
	} {
		c := scriptedConfig(1, "look")
		edit(c)
		if err := c.Check(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if err := scriptedConfig(1, "look").Check(); err != nil {
		t.Fatal(err)
	}
}

func TestRunDirsAreUnique(t *testing.T) {
	out := t.TempDir()
	a, err := newRunDir(out, "same")
	if err != nil {
		t.Fatal(err)
	}
	b, err := newRunDir(out, "same")
	if err != nil || a == b {
		t.Fatalf("two runs share %s (%v)", a, err)
	}
}

func TestParsePlanEnforcesLimits(t *testing.T) {
	p, err := parsePlan(`{"goal":"g","want":"w","commands":["look","","north","a","b","c","d"],"interrupt_on":["speech","bogus"],"wait_seconds":9999,"note_kind":"weird","note":"hm","done":false}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Commands) != maxCommandsPerTurn || p.Commands[1] != "north" {
		t.Errorf("commands = %q", p.Commands)
	}
	if len(p.InterruptOn) != 1 || p.WaitSeconds != maxWaitSeconds || p.NoteKind != "other" {
		t.Errorf("plan = %+v", p)
	}
	if _, err := parsePlan("not json"); err == nil {
		t.Error("want an error for a reply that isn't a plan")
	}
	if _, err := parsePlan(`{"command":"look"}`); err == nil {
		t.Error("want an error for JSON that isn't a whole plan")
	}
	for base, ok := range map[string]bool{"https://api.example.com/v1": true, "http://localhost:8080/v1": true, "http://127.0.0.1:9/v1": true, "http://[::1]:9": true, "http://example.com": false, "https://u:p@example.com": false} {
		if secureBaseURL(base) != ok {
			t.Errorf("secureBaseURL(%q) = %v", base, !ok)
		}
	}
}

func TestCostAndBudget(t *testing.T) {
	price := &playtestpb.ModelPrice{Rates: &playtestpb.Rates{Input: 1, CacheWrite: 2, CacheRead: 0.1, Output: 10},
		LongPromptTokens: 1000, LongRates: &playtestpb.Rates{Input: 5, CacheWrite: 5, CacheRead: 5, Output: 50}}
	got := Cost(price, Usage{Input: 100, CacheWrite: 200, CacheRead: 500, Output: 50})
	if want := (100*1 + 200*2 + 500*0.1 + 50*10) / 1e6; math.Abs(got-want) > 1e-12 {
		t.Errorf("cost = %g, want %g", got, want)
	}
	if long := Cost(price, Usage{Input: 1001, Output: 1}); math.Abs(long-(1001*5+50)/1e6) > 1e-12 {
		t.Errorf("long prompt cost = %g", long)
	}
	b := NewBudget(1)
	if !b.Reserve(0.6) || b.Reserve(0.6) {
		t.Fatal("a second reservation should not fit")
	}
	b.Settle(0.6, 0.1)
	if !b.Reserve(0.6) || b.Spent() != 0.1 {
		t.Fatalf("after settling, spent %g", b.Spent())
	}
}

func TestTriggers(t *testing.T) {
	b := &Bot{Name: "Mara", playerID: "me"}
	cases := []struct {
		m       protocol.Message
		trigger string
		want    bool
	}{
		{protocol.Message{Kind: "speech", Text: "Dev says: hi", Data: map[string]any{"speaker": "other"}}, "speech", true},
		{protocol.Message{Kind: "speech", Text: "Mara says: hi", Data: map[string]any{"speaker": "me"}}, "speech", false},
		{protocol.Message{Kind: "speech", Text: "Dev says: mara, come here", Data: map[string]any{"speaker": "other"}}, "name", true},
		{protocol.Message{Kind: "movement", Text: "Dev enters."}, "movement", true},
		{protocol.Message{Kind: "talk", Text: "The clerk nods.", Data: map[string]any{"npc": "clerk"}}, "npc", true},
		{protocol.Message{Kind: "chime", Text: "A chime."}, "world", true},
		{protocol.Message{Kind: "chime", Text: "A chime."}, "speech", false},
	}
	for _, c := range cases {
		if _, got := b.fired(c.m, []string{c.trigger}); got != c.want {
			t.Errorf("%s on %q = %v, want %v", c.trigger, c.m.Text, got, c.want)
		}
	}
}

func TestTrimHistoryKeepsTheNewest(t *testing.T) {
	var h []Exchange
	for i := 0; i < 40; i++ {
		h = append(h, Exchange{Read: strings.Repeat("x", 300), Reply: string(rune('A' + i%26))})
	}
	got := trimHistory("system", h, "now", 2000)
	if len(got) == 0 || len(got) >= len(h) || got[len(got)-1] != h[len(h)-1] {
		t.Fatalf("kept %d of %d", len(got), len(h))
	}
}

// TestScriptedGroup plays a real group on the test world with scripted minds
// and checks the transcripts, report and event log.
func TestScriptedGroup(t *testing.T) {
	// Both bots run the same script; only the host may start the game.
	c := scriptedConfig(2, "look", "start", "examine switch", "say hello")
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	res, err := Run(context.Background(), c, Options{Out: out, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Groups) != 1 || len(res.Groups[0]) != 2 {
		t.Fatalf("groups = %v", res.Groups)
	}
	host, guest := res.Groups[0][0], res.Groups[0][1]
	if guest.Name != "Bot 2" || !host.Host || guest.Host {
		t.Errorf("names %q, %q", host.Name, guest.Name)
	}
	for _, b := range res.Groups[0] {
		if b.Stats.Stopped != "chose to stop playing" || b.Stats.Commands != 4 {
			t.Errorf("%s: stopped %q after %d commands", b.Name, b.Stats.Stopped, b.Stats.Commands)
		}
	}
	if host.Stats.Failed != 0 || guest.Stats.Failed == 0 {
		t.Errorf("refused: host %d, guest %d; only the guest's start should be refused", host.Stats.Failed, guest.Stats.Failed)
	}
	group := filepath.Join(res.Dir, "group-01")
	transcript, err := os.ReadFile(filepath.Join(group, "bot.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(transcript), "TEST ATRIUM") || !strings.Contains(string(transcript), "`examine switch`") {
		t.Errorf("host transcript is missing the arrival:\n%s", transcript)
	}
	for _, f := range []string{"report.md", "run.textproto", "group-01/bot-2.md"} {
		if _, err := os.Stat(filepath.Join(res.Dir, f)); err != nil {
			t.Error(err)
		}
	}
	counts := map[string]int{}
	files, _ := filepath.Glob(filepath.Join(group, "events", "*.binpb"))
	for _, f := range files {
		err := telemetry.ReadFile(f, func(e *telemetrypb.Event) error {
			if e.Run != "" && e.Run != filepath.Base(res.Dir) {
				t.Errorf("event run %q", e.Run)
			}
			switch e.Payload.(type) {
			case *telemetrypb.Event_BotRun:
				counts["run"]++
			case *telemetrypb.Event_BotTurn:
				counts["turn"]++
			case *telemetrypb.Event_BotCommand:
				counts["command"]++
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if counts["run"] != 2 || counts["command"] != 8 || counts["turn"] < 8 {
		t.Errorf("event counts %v", counts)
	}
}

type failingMind struct{}

func (failingMind) Think(context.Context, Prompt) (Plan, string, Usage, error) {
	return Plan{}, "", Usage{}, errors.New("401 invalid x-api-key")
}
func (failingMind) WorstCase(Prompt) float64 { return 0 }

func TestModelErrorsFailTheRun(t *testing.T) {
	c := scriptedConfig(1, "look")
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), c, Options{Out: t.TempDir(), Root: root,
		NewMind: func(*playtestpb.Persona, *playtestpb.ModelChoice) (Mind, error) { return failingMind{}, nil }})
	if err == nil {
		t.Fatal("want an error when no bot completes a turn")
	}
	if got := res.Groups[0][0].Stats.Stopped; !strings.Contains(got, "invalid x-api-key") {
		t.Errorf("stopped %q; want the model's error in it", got)
	}
}
