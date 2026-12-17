package editor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	botrun "hotel-bellweather/tests/playtest"
)

// bots runs LLM playtests (tests/playtest) against the world being edited,
// unsaved edits included, from the Playtest workspace's Bots tab. Run files,
// personas and providers come from the repository's playtest/ folder, found
// by walking up from the world folder; results go to playtest-results/ beside
// it, as `make playtest` writes them.
type bots struct {
	mu   sync.Mutex
	run  *botRun
	next int // Run counter, so the page can tell runs apart.
	conn connector
}

type botRun struct {
	ID       int       `json:"id"`
	File     string    `json:"file"`
	Started  time.Time `json:"started"`
	Revision int       `json:"revision"`
	Running  bool      `json:"running"`
	// Budget is the run's spend limit and Spent what finished calls cost.
	Budget float64 `json:"budget"`
	Spent  float64 `json:"spent"`
	// Skipped lists models left out because their key isn't set.
	Skipped []string  `json:"skipped,omitempty"`
	Bots    []*botRow `json:"bots"`
	// Feed is the newest lines from every bot, oldest first.
	Feed   []feedLine `json:"feed"`
	Dir    string     `json:"dir,omitempty"`
	Report string     `json:"report,omitempty"`
	Error  string     `json:"error,omitempty"`

	cancel context.CancelFunc
	done   chan struct{}
	seq    int
}

type botRow struct {
	Group      int     `json:"group"`
	Name       string  `json:"name"`
	Persona    string  `json:"persona"`
	Model      string  `json:"model"`
	Turns      int     `json:"turns"`
	Commands   int     `json:"commands"`
	Refused    int     `json:"refused"`
	Interrupts int     `json:"interrupts"`
	Notes      int     `json:"notes"`
	CostUSD    float64 `json:"cost"`
	Stopped    string  `json:"stopped,omitempty"`
	Last       string  `json:"last,omitempty"`
}

type feedLine struct {
	Seq   int    `json:"seq"`
	At    int64  `json:"at"` // Milliseconds since the run started.
	Group int    `json:"group"`
	Bot   string `json:"bot"`
	Line  string `json:"line"`
}

// maxFeed caps the feed kept for one run.
const maxFeed = 2000

// botSetup is what the Bots tab needs to offer a run.
type botSetup struct {
	// Folder is the playtest/ folder found, or empty when there is none.
	Folder    string        `json:"folder,omitempty"`
	Runs      []botRunFile  `json:"runs"`
	Providers []botProvider `json:"providers"`
	Problem   string        `json:"problem,omitempty"`
}

type botRunFile struct {
	File     string   `json:"file"` // Relative to the playtest folder.
	Name     string   `json:"name"`
	Groups   int32    `json:"groups"`
	Budget   float64  `json:"budget"`
	Speed    float64  `json:"speed"`
	Personas []string `json:"personas"`
	Problem  string   `json:"problem,omitempty"`
	// Ready says whether some persona has a model to play with: a script,
	// or a provider whose key is set.
	Ready bool `json:"ready"`
}

// botProvider says whether a provider's key is set. Keys never leave the
// process.
type botProvider struct {
	Name   string `json:"name"`
	KeyEnv string `json:"keyEnv"`
	HasKey bool   `json:"hasKey"`
	// Connect says the key can come from a Connect button (OAuth) instead
	// of .env, and Connecting that the user is approving it now.
	Connect    bool `json:"connect,omitempty"`
	Connecting bool `json:"connecting,omitempty"`
}

// findPlaytest walks up from the world folder to the folder holding
// playtest/runs.
func findPlaytest(worldDir string) (string, bool) {
	dir, err := filepath.Abs(worldDir)
	if err != nil {
		return "", false
	}
	for {
		p := filepath.Join(dir, "playtest")
		if st, err := os.Stat(filepath.Join(p, "runs")); err == nil && st.IsDir() {
			return p, true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// loadDotEnv sets variables from a KEY=value .env file that aren't set
// already, as `make playtest` reads .env. Only the names asked for are read.
func loadDotEnv(file string, names map[string]bool) {
	envMu.Lock() // A key saved or removed meanwhile must not come back.
	defer envMu.Unlock()
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		key = strings.TrimSpace(key)
		if !ok || !names[key] || os.Getenv(key) != "" {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if value != "" {
			_ = os.Setenv(key, value)
		}
	}
}

func (b *bots) setup(worldDir string) botSetup {
	s := botSetup{Runs: []botRunFile{}, Providers: []botProvider{}}
	folder, ok := findPlaytest(worldDir)
	if !ok {
		s.Problem = "No playtest/runs folder above this world, so there is nothing to run. Open a world inside the repository checkout."
		return s
	}
	s.Folder = folder
	files, _ := filepath.Glob(filepath.Join(folder, "runs", "*.textproto"))
	sort.Strings(files)
	keys := map[string]bool{"ANTHROPIC_API_KEY": true}
	seen := map[string]bool{}
	cfgs := map[int]*botrun.Config{}
	for _, f := range files {
		rel, _ := filepath.Rel(folder, f)
		row := botRunFile{File: filepath.ToSlash(rel), Name: strings.TrimSuffix(filepath.Base(f), ".textproto"), Personas: []string{}}
		cfg, err := botrun.Load(f)
		if err != nil {
			row.Problem = err.Error()
			s.Runs = append(s.Runs, row)
			continue
		}
		row.Name, row.Groups, row.Budget, row.Speed = cfg.Run.Name, cfg.Run.Groups, cfg.Run.Limits.BudgetUsd, cfg.Run.ClockSpeed
		for _, p := range cfg.Personas {
			row.Personas = append(row.Personas, p.Name)
		}
		for _, p := range cfg.Providers {
			keys[p.ApiKeyEnv] = true
			if !seen[p.Name] {
				seen[p.Name] = true
				s.Providers = append(s.Providers, botProvider{Name: p.Name, KeyEnv: p.ApiKeyEnv})
			}
		}
		cfgs[len(s.Runs)] = cfg
		s.Runs = append(s.Runs, row)
	}
	s.Providers = append(s.Providers, botProvider{Name: botrun.ProviderAnthropic, KeyEnv: "ANTHROPIC_API_KEY"})
	loadDotEnv(filepath.Join(filepath.Dir(folder), ".env"), keys)
	for i := range s.Providers {
		s.Providers[i].HasKey = s.Providers[i].KeyEnv == "" || os.Getenv(s.Providers[i].KeyEnv) != ""
		_, s.Providers[i].Connect = b.conn.endpointsFor(s.Providers[i].Name)
		s.Providers[i].Connecting = s.Providers[i].Connect && b.conn.connecting() == s.Providers[i].Name
	}
	for i, cfg := range cfgs {
		_, err := cfg.DropUnavailable()
		s.Runs[i].Ready = err == nil
	}
	return s
}

// botStart is what POST /api/bots/start takes. Zero values keep the run
// file's own.
type botStart struct {
	File   string  `json:"file"`
	Groups int32   `json:"groups"`
	Budget float64 `json:"budget"`
	Speed  float64 `json:"speed"`
}

var errBotsRunning = errors.New("a bot run is already going; stop it first")

func (b *bots) start(w *Workspace, worldDir string, req botStart) error {
	setup := b.setup(worldDir) // Also reads .env.
	if setup.Folder == "" {
		return errors.New(setup.Problem)
	}
	file := filepath.Join(setup.Folder, filepath.FromSlash(req.File))
	if rel, err := filepath.Rel(filepath.Join(setup.Folder, "runs"), file); err != nil || strings.HasPrefix(rel, "..") || filepath.Ext(file) != ".textproto" {
		return fmt.Errorf("%q isn't a run file in %s", req.File, filepath.Join(setup.Folder, "runs"))
	}
	cfg, err := botrun.Load(file)
	if err != nil {
		return err
	}
	if req.Groups != 0 {
		cfg.Run.Groups = req.Groups
	}
	if req.Budget != 0 {
		cfg.Run.Limits.BudgetUsd = req.Budget
	}
	if req.Speed != 0 {
		cfg.Run.ClockSpeed = req.Speed
	}
	if err := cfg.Check(); err != nil {
		return err
	}
	// The report names the world played: this one, as the editor holds it.
	if abs, err := filepath.Abs(worldDir); err == nil {
		if rel, err := filepath.Rel(filepath.Dir(setup.Folder), abs); err == nil {
			cfg.Run.World = filepath.ToSlash(rel) + " (editor, unsaved edits included)"
		}
	}
	skipped, err := cfg.DropUnavailable()
	if err != nil {
		return fmt.Errorf("%w: set a provider's key in your environment or in .env beside the playtest folder", err)
	}
	pw, revision, err := w.Playable()
	if err != nil {
		return fmt.Errorf("the world doesn't load, so it can't be played: %w", err)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run != nil && b.run.Running {
		return errBotsRunning
	}
	b.next++
	ctx, cancel := context.WithCancel(context.Background())
	run := &botRun{ID: b.next, File: req.File, Started: time.Now(), Revision: revision, Running: true,
		Budget: cfg.Run.Limits.BudgetUsd, Skipped: skipped, Bots: []*botRow{}, Feed: []feedLine{},
		cancel: cancel, done: make(chan struct{})}
	b.run = run
	opts := botrun.Options{
		Out:      filepath.Join(filepath.Dir(setup.Folder), "playtest-results"),
		Root:     filepath.Dir(setup.Folder),
		World:    pw,
		Progress: func(p botrun.Progress) { b.progress(run, p) },
	}
	go func() {
		defer close(run.done)
		defer cancel()
		res, err := botrun.Run(ctx, cfg, opts)
		b.mu.Lock()
		defer b.mu.Unlock()
		run.Running = false
		if err != nil {
			run.Error = err.Error()
		}
		if res != nil {
			run.Dir, run.Spent = res.Dir, res.CostUSD
			if data, err := os.ReadFile(filepath.Join(res.Dir, "report.md")); err == nil {
				run.Report = string(data)
			}
			for i, group := range res.Groups {
				for _, bot := range group {
					row := run.row(bot.Name, i+1) // Groups are numbered from 1, in order.
					if row == nil {
						continue
					}
					fill(row, bot.Stats)
				}
			}
		}
	}()
	return nil
}

func fill(row *botRow, s botrun.Stats) {
	row.Turns, row.Commands, row.Refused, row.Interrupts, row.Notes = s.Turns, s.Commands, s.Failed, s.Interrupts, s.Notes
	row.CostUSD, row.Stopped = s.CostUSD, s.Stopped
}

// row finds a bot's row; group 0 matches any group.
func (r *botRun) row(name string, group int) *botRow {
	for _, row := range r.Bots {
		if row.Name == name && (group == 0 || row.Group == group) {
			return row
		}
	}
	return nil
}

func (b *bots) progress(run *botRun, p botrun.Progress) {
	b.mu.Lock()
	defer b.mu.Unlock()
	row := run.row(p.Bot, p.Group)
	if row == nil {
		row = &botRow{Group: p.Group, Name: p.Bot, Persona: p.Persona, Model: p.Model}
		run.Bots = append(run.Bots, row)
		sort.SliceStable(run.Bots, func(i, j int) bool { return run.Bots[i].Group < run.Bots[j].Group })
	}
	fill(row, p.Stats)
	row.Last = p.Line
	run.Spent = 0
	for _, r := range run.Bots {
		run.Spent += r.CostUSD
	}
	run.seq++
	run.Feed = append(run.Feed, feedLine{Seq: run.seq, At: time.Since(run.Started).Milliseconds(), Group: p.Group, Bot: p.Bot, Line: p.Line})
	if len(run.Feed) > maxFeed {
		run.Feed = run.Feed[len(run.Feed)-maxFeed:]
	}
}

// botStatus is what GET /api/bots returns.
type botStatus struct {
	Setup botSetup `json:"setup"`
	Run   *botRun  `json:"run,omitempty"`
}

// status copies the current run, with feed lines after the given one.
func (b *bots) status(worldDir string, after int) botStatus {
	s := botStatus{Setup: b.setup(worldDir)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run == nil {
		return s
	}
	r := *b.run
	r.Bots = make([]*botRow, len(b.run.Bots))
	for i, row := range b.run.Bots {
		c := *row
		r.Bots[i] = &c
	}
	r.Feed = []feedLine{}
	for _, f := range b.run.Feed {
		if f.Seq > after {
			r.Feed = append(r.Feed, f)
		}
	}
	r.Skipped = append([]string(nil), b.run.Skipped...)
	s.Run = &r
	return s
}

// stop cancels the run and waits for it to write its report.
func (b *bots) stop() {
	b.mu.Lock()
	run := b.run
	running := run != nil && run.Running
	b.mu.Unlock()
	if !running {
		return
	}
	run.cancel()
	<-run.done
}

func (b *bots) routes(mux *http.ServeMux, w *Workspace) {
	// The world folder is read per request, so a Handler built before a
	// world is opened (as the desktop app does) still works.
	worldDir := func() string { return w.root.Name() }
	after := func(r *http.Request) int {
		n := -1
		_, _ = fmt.Sscan(r.URL.Query().Get("after"), &n)
		return n
	}
	mux.HandleFunc("GET /api/bots", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, http.StatusOK, b.status(worldDir(), after(r)))
	})
	mux.HandleFunc("POST /api/bots/start", func(rw http.ResponseWriter, r *http.Request) {
		var req botStart
		if !decode(rw, r, &req) {
			return
		}
		if err := b.start(w, worldDir(), req); err != nil {
			code := http.StatusUnprocessableEntity
			if errors.Is(err, errBotsRunning) {
				code = http.StatusConflict
			}
			fail(rw, code, err)
			return
		}
		writeJSON(rw, http.StatusOK, b.status(worldDir(), -1))
	})
	// Connect: the page asks for the approval URL (opened in the system
	// browser by the desktop app), the provider sends the browser back to
	// the callback, and the editor swaps the code for a key.
	provider := func(rw http.ResponseWriter, r *http.Request) (botProvider, string, bool) {
		var req struct {
			Provider string `json:"provider"`
		}
		if !decode(rw, r, &req) {
			return botProvider{}, "", false
		}
		setup := b.setup(worldDir())
		for _, p := range setup.Providers {
			if p.Name == req.Provider && setup.Folder != "" {
				return p, filepath.Join(filepath.Dir(setup.Folder), ".env"), true
			}
		}
		fail(rw, http.StatusNotFound, fmt.Errorf("no provider named %q in the playtest folder", req.Provider))
		return botProvider{}, "", false
	}
	mux.HandleFunc("POST /api/bots/connect", func(rw http.ResponseWriter, r *http.Request) {
		p, envFile, ok := provider(rw, r)
		if !ok {
			return
		}
		u, err := b.conn.begin(r.Host, p.Name, p.KeyEnv, envFile)
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		opened := OpenBrowser != nil && OpenBrowser(u) == nil
		writeJSON(rw, http.StatusOK, map[string]any{"url": u, "opened": opened})
	})
	mux.HandleFunc("GET /api/bots/connect/callback", func(rw http.ResponseWriter, r *http.Request) {
		name, err := b.conn.finish(r.URL.Query().Get("state"), r.URL.Query().Get("code"))
		connectPage(rw, name, err)
	})
	// POST /api/bots/key sets a provider's key in .env, or removes it when
	// empty. The key goes one way: the page only ever learns hasKey.
	mux.HandleFunc("POST /api/bots/key", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Provider string `json:"provider"`
			Key      string `json:"key"`
		}
		if !decode(rw, r, &req) {
			return
		}
		setup := b.setup(worldDir())
		for _, p := range setup.Providers {
			if p.Name != req.Provider || setup.Folder == "" {
				continue
			}
			if err := saveKey(filepath.Join(filepath.Dir(setup.Folder), ".env"), p.KeyEnv, req.Key); err != nil {
				fail(rw, http.StatusUnprocessableEntity, err)
				return
			}
			writeJSON(rw, http.StatusOK, b.status(worldDir(), -1))
			return
		}
		fail(rw, http.StatusNotFound, fmt.Errorf("no provider named %q in the playtest folder", req.Provider))
	})
	mux.HandleFunc("POST /api/bots/stop", func(rw http.ResponseWriter, _ *http.Request) {
		b.stop()
		writeJSON(rw, http.StatusOK, b.status(worldDir(), -1))
	})
}
