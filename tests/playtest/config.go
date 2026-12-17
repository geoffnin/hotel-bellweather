// Package playtest runs LLM-driven players through a world and records what
// they read, plan, type and notice. See tests/cmd/playtest and docs/playtest.md.
package playtest

import (
	"bytes"
	"fmt"
	"hotel-bellweather/tests/playtest/playtestpb"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

// Ceilings no run config can exceed, so a typo can't run up a bill.
const (
	MaxBudgetUSD         = 20.0
	MaxGroups            = 50
	MaxGroupSize         = 4
	MaxTurnsPerBot       = 300
	MaxGameMinutes       = 120
	MaxWallMinutes       = 120
	MaxContextTokens     = 90_000
	MaxConcurrent        = 16
	MaxOutputTokens      = 16_000
	MaxClockSpeed        = 60.0
	MaxRequestsPerMinute = 10_000.0
	// MaxWeight keeps weight totals finite.
	MaxWeight         = 1e6
	defaultReadingWPM = 230
)

// Config is a loaded, checked run config.
type Config struct {
	Run      *playtestpb.Run
	Personas []*playtestpb.Persona
	Prices   *playtestpb.Prices
	// Providers are the OpenAI-compatible APIs from the providers file.
	Providers []*playtestpb.Provider
	// Dir is the directory of the run file; relative paths in it start here.
	Dir string
}

// decode parses a textproto file whose first line names its message type.
func decode(file string, into proto.Message) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	want := "# proto-message: " + string(into.ProtoReflect().Descriptor().FullName())
	first, _, _ := bytes.Cut(data, []byte("\n"))
	if got := strings.TrimSpace(string(first)); got != want {
		return fmt.Errorf("%s: first line must be %q, found %q", file, want, got)
	}
	if err := prototext.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// Load reads a run file, its persona files and its price table, fills in
// defaults and checks every limit against its ceiling.
func Load(file string) (*Config, error) {
	run := &playtestpb.Run{}
	if err := decode(file, run); err != nil {
		return nil, err
	}
	c := &Config{Run: run, Dir: filepath.Dir(file), Personas: append([]*playtestpb.Persona(nil), run.GetPersonas()...)}
	for _, f := range run.GetPersonaFiles() {
		p := &playtestpb.Persona{}
		if err := decode(filepath.Join(c.Dir, f), p); err != nil {
			return nil, err
		}
		c.Personas = append(c.Personas, p)
	}
	c.Prices = &playtestpb.Prices{}
	if run.GetPricesFile() != "" {
		if err := decode(filepath.Join(c.Dir, run.GetPricesFile()), c.Prices); err != nil {
			return nil, err
		}
	}
	if run.GetProvidersFile() != "" {
		ps := &playtestpb.Providers{}
		if err := decode(filepath.Join(c.Dir, run.GetProvidersFile()), ps); err != nil {
			return nil, err
		}
		c.Providers = ps.GetProviders()
	}
	if err := c.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return c, nil
}

// Check fills in defaults and checks limits against their ceilings. Load calls
// it; call it again after changing the config.
func (c *Config) Check() error {
	r := c.Run
	if r.GetWorld() == "" {
		return fmt.Errorf("world is required")
	}
	if r.Groups == 0 {
		r.Groups = 1
	}
	if r.Groups < 0 || r.Groups > MaxGroups {
		return fmt.Errorf("groups must be 1 to %d", MaxGroups)
	}
	if len(r.GroupMix) == 0 {
		r.GroupMix = []*playtestpb.GroupSize{{Size: 2, Weight: 1}}
	}
	for _, g := range r.GroupMix {
		if g.Size < 1 || g.Size > MaxGroupSize {
			return fmt.Errorf("group sizes must be 1 to %d, found %d", MaxGroupSize, g.Size)
		}
		if g.Weight == 0 {
			g.Weight = 1
		}
		if !(g.Weight > 0 && g.Weight <= MaxWeight) {
			return fmt.Errorf("group weights must be above 0 and at most %g", MaxWeight)
		}
	}
	if r.ClockSpeed == 0 {
		r.ClockSpeed = 1
	}
	if !(r.ClockSpeed > 0 && r.ClockSpeed <= MaxClockSpeed) {
		return fmt.Errorf("clock_speed must be above 0 and at most %g", MaxClockSpeed)
	}
	names := map[string]bool{ProviderAnthropic: true, ProviderScript: true}
	for _, p := range c.Providers {
		if p.Name == "" || names[p.Name] {
			return fmt.Errorf("provider names must be set and unique, and can't be %q or %q", ProviderAnthropic, ProviderScript)
		}
		names[p.Name] = true
		if !secureBaseURL(p.BaseUrl) {
			return fmt.Errorf("provider %s: base_url must be https (or http on localhost)", p.Name)
		}
		switch p.ResponseFormat {
		case "", formatJSONSchema, formatJSONObject:
		default:
			return fmt.Errorf("provider %s: response_format must be %q or %q", p.Name, formatJSONSchema, formatJSONObject)
		}
		if !(p.RequestsPerMinute >= 0 && p.RequestsPerMinute <= MaxRequestsPerMinute) {
			return fmt.Errorf("provider %s: requests_per_minute must be 0 to %g", p.Name, MaxRequestsPerMinute)
		}
	}
	if len(c.Personas) == 0 {
		return fmt.Errorf("at least one persona is required")
	}
	seen := map[string]bool{}
	for _, p := range c.Personas {
		if p.Id == "" || p.Name == "" {
			return fmt.Errorf("every persona needs an id and a name")
		}
		if seen[p.Id] {
			return fmt.Errorf("duplicate persona %s", p.Id)
		}
		seen[p.Id] = true
		if p.ReadingWpm == 0 {
			p.ReadingWpm = defaultReadingWPM
		}
		if p.ReadingWpm < 30 || p.ReadingWpm > 2000 {
			return fmt.Errorf("persona %s: reading_wpm must be 30 to 2000", p.Id)
		}
		if !(p.Patience >= 0 && p.Patience <= 1 && p.Talkativeness >= 0 && p.Talkativeness <= 1) {
			return fmt.Errorf("persona %s: patience and talkativeness are 0 to 1", p.Id)
		}
		if len(p.Models) == 0 {
			return fmt.Errorf("persona %s: at least one model is required", p.Id)
		}
		for _, m := range p.Models {
			if m.Weight == 0 {
				m.Weight = 1
			}
			if !(m.Weight > 0 && m.Weight <= MaxWeight) {
				return fmt.Errorf("persona %s: model weights must be above 0 and at most %g", p.Id, MaxWeight)
			}
			switch m.Provider {
			case ProviderScript:
				if len(p.Script) == 0 {
					return fmt.Errorf("persona %s: the script provider needs script commands", p.Id)
				}
			default:
				if m.Provider != ProviderAnthropic && c.provider(m.Provider) == nil {
					return fmt.Errorf("persona %s: unknown provider %q (add it to the providers file)", p.Id, m.Provider)
				}
				if m.Model == "" {
					return fmt.Errorf("persona %s: model is required", p.Id)
				}
				price := c.price(m.Provider, m.Model)
				if price == nil {
					return fmt.Errorf("persona %s: no price for %s/%s in the price table", p.Id, m.Provider, m.Model)
				}
				if err := checkPrice(price); err != nil {
					return err
				}
			}
		}
	}
	if r.Limits == nil {
		r.Limits = &playtestpb.Limits{}
	}
	l := r.Limits
	defaults := []struct {
		name       string
		value      *int32
		def, limit int32
	}{
		{"max_turns_per_bot", &l.MaxTurnsPerBot, 60, MaxTurnsPerBot},
		{"max_game_minutes", &l.MaxGameMinutes, 30, MaxGameMinutes},
		{"max_wall_minutes", &l.MaxWallMinutes, 30, MaxWallMinutes},
		{"max_context_tokens", &l.MaxContextTokens, 30_000, MaxContextTokens},
		{"max_concurrent_calls", &l.MaxConcurrentCalls, 4, MaxConcurrent},
		{"max_output_tokens", &l.MaxOutputTokens, 4_000, MaxOutputTokens},
	}
	for _, d := range defaults {
		if *d.value == 0 {
			*d.value = d.def
		}
		if *d.value < 0 || *d.value > d.limit {
			return fmt.Errorf("%s must be 1 to %d", d.name, d.limit)
		}
	}
	if l.BudgetUsd == 0 {
		l.BudgetUsd = 2
	}
	// Written so NaN fails too: a NaN limit would let every reservation through.
	if !(l.BudgetUsd > 0 && l.BudgetUsd <= MaxBudgetUSD) {
		return fmt.Errorf("budget_usd must be above 0 and at most %g", MaxBudgetUSD)
	}
	if strings.TrimSpace(r.Brief) == "" {
		return fmt.Errorf("brief is required")
	}
	return nil
}

// checkPrice rejects rates that would let the budget under-count: negative,
// NaN or infinite. A model must have an input and an output rate unless it is
// marked free, and then it must have no rates at all.
func checkPrice(p *playtestpb.ModelPrice) error {
	if p.GetFree() {
		if p.GetRates() != nil || p.GetLongRates() != nil || p.GetLongPromptTokens() != 0 {
			return fmt.Errorf("price %s/%s: a free model can't have rates", p.Provider, p.Model)
		}
		return nil
	}
	check := func(name string, r *playtestpb.Rates) error {
		if r.GetInput() <= 0 || r.GetOutput() <= 0 {
			return fmt.Errorf("price %s/%s: %s.input and %s.output must be above zero", p.Provider, p.Model, name, name)
		}
		for field, v := range map[string]float64{"input": r.GetInput(), "cache_write": r.GetCacheWrite(), "cache_read": r.GetCacheRead(), "output": r.GetOutput()} {
			if !(v >= 0) || math.IsInf(v, 0) {
				return fmt.Errorf("price %s/%s: %s.%s must be zero or more", p.Provider, p.Model, name, field)
			}
		}
		return nil
	}
	if err := check("rates", p.GetRates()); err != nil {
		return err
	}
	if p.GetLongPromptTokens() < 0 {
		return fmt.Errorf("price %s/%s: long_prompt_tokens can't be negative", p.Provider, p.Model)
	}
	if p.GetLongRates() != nil {
		return check("long_rates", p.GetLongRates())
	}
	return nil
}

func (c *Config) provider(name string) *playtestpb.Provider {
	for _, p := range c.Providers {
		if p.Name == name {
			return p
		}
	}
	return nil
}

func (c *Config) price(provider, model string) *playtestpb.ModelPrice {
	for _, m := range c.Prices.GetModels() {
		if m.Provider == provider && m.Model == model {
			return m
		}
	}
	return nil
}

// DropUnavailable removes model choices whose API key isn't set, and personas
// left with none, so one run file works with whichever keys you have. It
// returns what it dropped, and an error when no persona is left.
func (c *Config) DropUnavailable() ([]string, error) {
	keyFor := func(provider string) string {
		if provider == ProviderAnthropic {
			return "ANTHROPIC_API_KEY"
		}
		return c.provider(provider).GetApiKeyEnv()
	}
	var dropped []string
	var personas []*playtestpb.Persona
	for _, p := range c.Personas {
		var models []*playtestpb.ModelChoice
		for _, m := range p.Models {
			if env := keyFor(m.Provider); m.Provider != ProviderScript && env != "" && os.Getenv(env) == "" {
				dropped = append(dropped, fmt.Sprintf("%s: %s/%s (%s not set)", p.Id, m.Provider, m.Model, env))
				continue
			}
			models = append(models, m)
		}
		if len(models) > 0 {
			p.Models = models
			personas = append(personas, p)
		}
	}
	if len(personas) == 0 {
		return dropped, fmt.Errorf("no persona has a model whose API key is set")
	}
	c.Personas = personas
	return dropped, nil
}

// secureBaseURL says whether a provider's key may be sent to base: over
// https, or over http only to this machine. The URL is parsed, so tricks
// like http://localhost@example.com don't pass.
func secureBaseURL(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		host := u.Hostname()
		ip := net.ParseIP(host)
		return host == "localhost" || ip != nil && ip.IsLoopback()
	}
	return false
}
