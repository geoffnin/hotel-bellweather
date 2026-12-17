package playtest

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"hotel-bellweather/internal/app"
	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"hotel-bellweather/internal/world"
	"hotel-bellweather/tests/client"
	"hotel-bellweather/tests/playtest/playtestpb"
	"io/fs"
	"log"
	mathrand "math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Options are the parts of a run that come from the command line, not the config.
type Options struct {
	// Out is the folder the run's results go in, one subfolder per run.
	Out string
	// Root is the directory the run's world path is relative to.
	Root string
	// Embedder lets NPCs match lines by meaning. Optional.
	Embedder dialogue.Embedder
	// Commit is the harness's source commit, for the event log.
	Commit string
	// NewMind overrides how minds are made; tests use it.
	NewMind func(p *playtestpb.Persona, c *playtestpb.ModelChoice) (Mind, error)
	// World, if set, is played instead of loading the run's world folder,
	// such as the world editor's working copy with unsaved edits.
	World *world.World
	// Progress, if set, is called as bots play: after each event a bot
	// records and when it stops. Calls come from many goroutines at once.
	Progress func(Progress)
}

// Progress is one step of a bot's play, for showing a run as it happens.
type Progress struct {
	Group   int
	Bot     string
	Persona string
	Model   string // provider/model
	// Line says what happened, in a few words: a plan, a command, a note.
	Line string
	// Stats so far; they can trail Line by a step.
	Stats Stats
	// Done is set when the bot has stopped; Stats.Stopped says why.
	Done bool
}

// Result is what a finished run reports.
type Result struct {
	Dir     string
	Seed    uint64
	CostUSD float64
	Groups  [][]*Bot
}

type run struct {
	cfg         *Config
	opts        Options
	id          string
	fingerprint string
	worldDir    string
	clock       *Clock
	budget      *Budget
	wallCtx     context.Context
}

func (r *run) wallDone() bool { return r.wallCtx.Err() != nil }

type group struct {
	run     *run
	index   int
	code    string
	started time.Time
	clock   *Clock
	events  *telemetry.Writer
	bots    []*Bot
}

// Run plays every group of a run concurrently and writes its results.
func Run(ctx context.Context, cfg *Config, opts Options) (*Result, error) {
	seed := cfg.Run.Seed
	if seed == 0 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		seed = binary.LittleEndian.Uint64(b[:]) | 1
	}
	worldDir := filepath.Join(opts.Root, cfg.Run.World)
	w := opts.World
	if w == nil {
		var err error
		if w, err = world.Load(worldDir); err != nil {
			return nil, err
		}
	}
	wallCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.Run.Limits.MaxWallMinutes)*time.Minute)
	defer cancel()
	r := &run{cfg: cfg, opts: opts, fingerprint: w.Fingerprint, worldDir: worldDir,
		clock: NewClock(cfg.Run.ClockSpeed), budget: NewBudget(cfg.Run.Limits.BudgetUsd), wallCtx: wallCtx}
	if opts.NewMind == nil {
		opts.NewMind = r.newMind()
		r.opts = opts
	}
	rng := mathrand.New(mathrand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	var groups []*group
	for i := 1; i <= int(cfg.Run.Groups); i++ {
		g := &group{run: r, index: i, clock: r.clock}
		size := pickSize(rng, cfg.Run.GroupMix)
		names := map[string]int{}
		for _, p := range pickPersonas(rng, cfg.Personas, size) {
			choice := pickModel(rng, p.Models)
			mind, err := opts.NewMind(p, choice)
			if err != nil {
				return nil, err
			}
			name := p.Name
			if names[name]++; names[name] > 1 {
				name = fmt.Sprintf("%s %d", p.Name, names[p.Name])
			}
			g.bots = append(g.bots, &Bot{Name: name, Persona: p, Choice: choice, Mind: mind, group: g, Host: len(g.bots) == 0})
		}
		groups = append(groups, g)
	}
	dir, err := newRunDir(opts.Out, time.Now().UTC().Format("20060102-150405")+"-"+safeName(cfg.Run.Name))
	if err != nil {
		return nil, err
	}
	r.id = filepath.Base(dir)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failures []error
	for _, g := range groups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := g.play(wallCtx, filepath.Join(dir, fmt.Sprintf("group-%02d", g.index)), seed); err != nil {
				log.Printf("group %d: %v", g.index, err)
				mu.Lock()
				failures = append(failures, fmt.Errorf("group %d: %w", g.index, err))
				mu.Unlock()
				for _, b := range g.bots {
					if b.Stats.Stopped == "" {
						b.stop("group failed: " + err.Error())
					}
				}
			}
		}()
	}
	wg.Wait()
	res := &Result{Dir: dir, Seed: seed, CostUSD: r.budget.Spent()}
	turns := 0
	for _, g := range groups {
		res.Groups = append(res.Groups, g.bots)
		for _, b := range g.bots {
			turns += b.Stats.Turns
		}
	}
	if turns == 0 && len(failures) == 0 {
		failures = append(failures, errors.New("no bot completed a turn; see the Stopped column in the report"))
	}
	// A failed group still gets its row in the report; the run then reports the failure.
	return res, errors.Join(append(failures, writeReport(r, res))...)
}

// newRunDir makes a results folder no other run is using, adding a number
// when two runs start in the same second.
func newRunDir(out, name string) (string, error) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	for i := 1; ; i++ {
		dir := filepath.Join(out, name)
		if i > 1 {
			dir = fmt.Sprintf("%s-%d", dir, i)
		}
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) || i == 100 {
			return "", err
		}
	}
}

// play starts the group's own server, seats every bot and runs them.
func (g *group) play(ctx context.Context, dir string, seed uint64) error {
	r := g.run
	var err error
	if g.events, err = telemetry.Open(filepath.Join(dir, "events")); err != nil {
		return err
	}
	defer g.events.Close()
	config := app.Config{WorldDirectory: r.worldDir, Address: "127.0.0.1:0", Clock: g.clock,
		Embedder: r.opts.Embedder, TelemetryDir: filepath.Join(dir, "events")}
	if r.opts.World != nil {
		config.WorldDirectory, config.World = "", r.opts.World
	}
	server, err := app.Start(config)
	if err != nil {
		return err
	}
	defer server.Close()
	defer func() {
		for _, b := range g.bots {
			if b.conn != nil {
				_ = b.conn.Close()
			}
		}
	}()
	if err := g.seat(ctx, server.URL); err != nil {
		return err
	}
	g.started = g.clock.Now()
	others := func(self *Bot) []string {
		var out []string
		for _, b := range g.bots {
			if b != self {
				out = append(out, b.Name)
			}
		}
		return out
	}
	gameCtx, cancel := context.WithTimeout(ctx, g.clock.Real(time.Duration(r.cfg.Run.Limits.MaxGameMinutes)*time.Minute))
	defer cancel()
	var wg sync.WaitGroup
	for _, b := range g.bots {
		b.system = systemPrompt(r.cfg.Run.Brief, b.Persona, b.Name, b.Host, others(b))
		b.record(func(e *telemetrypb.Event) {
			e.Payload = &telemetrypb.Event_BotRun{BotRun: &telemetrypb.BotRun{
				Group: int32(g.index), GroupSize: int32(len(g.bots)), Persona: b.Persona.Id, Name: b.Name,
				Provider: b.Choice.Provider, Model: b.Choice.Model, Effort: b.Choice.Effort,
				PromptVersion: PromptVersion, HarnessCommit: r.opts.Commit, Seed: seed, ClockSpeed: r.cfg.Run.ClockSpeed,
			}}
		})
		fmt.Fprintf(&b.transcript, "# %s\n\nPersona `%s` on %s/%s, group %d of %d players (game %s).\n",
			b.Name, b.Persona.Id, b.Choice.Provider, b.Choice.Model, g.index, len(g.bots), g.code)
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.play(gameCtx)
		}()
	}
	wg.Wait()
	return writeTranscripts(dir, g.bots)
}

// seat logs every bot in; the first starts the game and the rest join it.
func (g *group) seat(ctx context.Context, url string) error {
	for _, b := range g.bots {
		c, err := client.Dial(ctx, url)
		if err != nil {
			return err
		}
		b.conn = c
		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		v, err := c.Login(reqCtx, b.Name)
		if err == nil {
			b.playerID = v.PlayerID
			if b.Host {
				v, err = c.Create(reqCtx)
				if err == nil {
					g.code = v.Game.Code
				}
			} else {
				_, err = c.Join(reqCtx, g.code)
			}
		}
		cancel()
		if err != nil {
			return fmt.Errorf("seating %s: %w", b.Name, err)
		}
	}
	return nil
}

func (r *run) newMind() func(*playtestpb.Persona, *playtestpb.ModelChoice) (Mind, error) {
	var once sync.Once
	var anthropicSlots chan struct{}
	var mu sync.Mutex
	slots := map[string]chan struct{}{}
	pacers := map[string]*Pacer{}
	httpClient := &http.Client{Timeout: 5 * time.Minute}
	return func(p *playtestpb.Persona, c *playtestpb.ModelChoice) (Mind, error) {
		if prov := r.cfg.provider(c.Provider); prov != nil {
			if env := prov.ApiKeyEnv; env != "" && os.Getenv(env) == "" {
				return nil, fmt.Errorf("%s is not set for provider %s (put it in .env for make playtest)", env, prov.Name)
			}
			mu.Lock()
			defer mu.Unlock()
			if slots[prov.Name] == nil {
				slots[prov.Name] = make(chan struct{}, r.cfg.Run.Limits.MaxConcurrentCalls)
				pacers[prov.Name] = NewPacer(prov.RequestsPerMinute)
			}
			return &OpenAI{Provider: prov, Model: c.Model, Effort: c.Effort, MaxOutput: int64(r.cfg.Run.Limits.MaxOutputTokens),
				Price: r.cfg.price(c.Provider, c.Model), HTTP: httpClient, Slots: slots[prov.Name], Pace: pacers[prov.Name]}, nil
		}
		switch c.Provider {
		case ProviderScript:
			return &Scripted{Commands: p.Script}, nil
		case ProviderAnthropic:
			once.Do(func() { anthropicSlots = make(chan struct{}, r.cfg.Run.Limits.MaxConcurrentCalls) })
			if os.Getenv("ANTHROPIC_API_KEY") == "" {
				return nil, fmt.Errorf("ANTHROPIC_API_KEY is not set (put it in .env for make playtest)")
			}
			return &Anthropic{Client: sharedAnthropic(), Model: c.Model, Effort: c.Effort,
				MaxOutput: int64(r.cfg.Run.Limits.MaxOutputTokens), Price: r.cfg.price(c.Provider, c.Model), Slots: anthropicSlots}, nil
		}
		return nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

var sharedAnthropic = sync.OnceValue(NewAnthropicClient)

func pickSize(rng *mathrand.Rand, mix []*playtestpb.GroupSize) int {
	total := 0.0
	for _, g := range mix {
		total += g.Weight
	}
	x := rng.Float64() * total
	for _, g := range mix {
		if x -= g.Weight; x < 0 {
			return int(g.Size)
		}
	}
	return int(mix[len(mix)-1].Size)
}

// pickPersonas draws distinct personas while there are enough, then repeats.
func pickPersonas(rng *mathrand.Rand, all []*playtestpb.Persona, n int) []*playtestpb.Persona {
	var out []*playtestpb.Persona
	for len(out) < n {
		for _, i := range rng.Perm(len(all)) {
			if len(out) == n {
				break
			}
			out = append(out, all[i])
		}
	}
	return out
}

func pickModel(rng *mathrand.Rand, models []*playtestpb.ModelChoice) *playtestpb.ModelChoice {
	total := 0.0
	for _, m := range models {
		total += m.Weight
	}
	x := rng.Float64() * total
	for _, m := range models {
		if x -= m.Weight; x < 0 {
			return m
		}
	}
	return models[len(models)-1]
}

func safeName(s string) string {
	out := []rune{}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			out = append(out, r)
		case r >= 'A' && r <= 'Z':
			out = append(out, r+'a'-'A')
		case r == ' ' || r == '_':
			out = append(out, '-')
		}
	}
	if len(out) == 0 {
		return "run"
	}
	return string(out)
}
