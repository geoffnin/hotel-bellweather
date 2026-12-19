package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hotel-bellweather/internal/admission"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/transport/websocket"
	"hotel-bellweather/internal/world"

	"github.com/mattn/go-shellwords"
)

// A playtest is one game of the world being edited, unsaved edits included,
// played from the editor's Playtest workspace with a debugger beside it. It
// runs in this process with its own admission manager and a clock the
// debugger owns: pausing stops the clock and holds commands, stepping moves
// the clock to the next thing it has to do. After every change the game
// makes, the debugger pictures its state, lists what changed, and pauses if
// a breakpoint watches what changed.
type playtest struct {
	mu sync.Mutex
	// run is the game being played, or nil.
	run *playRun
	// generation counts starts, so the page can tell a new game's log from
	// the old one's.
	generation int
}

type playRun struct {
	manager  *admission.Manager
	peer     *playPeer
	clock    *debugClock
	stop     context.CancelFunc
	ticking  sync.WaitGroup
	world    string
	revision int // The workspace revision the game was started from.
	code     string
	// listen serves the game on loopback for the Godot client, at url.
	listen *http.Server
	url    string

	mu      sync.Mutex // Guards the fields below.
	view    *protocol.GameView
	latest  game.Snapshot
	have    bool // Whether latest has been set.
	history []historyEntry
	nextSeq int
	watch   []string
	// hit is the history entry a breakpoint paused on, or -1.
	hit int
	// spectate is set once the Godot client is opened: the editor's own
	// player leaves the lobby when another player joins, and the debugger
	// watches the game without playing in it. watching is set from then.
	spectate, watching bool
	// The world's beats, its names, and when each beat was first seen.
	beats map[string]world.Beat
	names map[string]string
	seen  []beatSeen
}

// historyEntry is one change the game made: what caused it, what the
// clock said, and what it changed.
type historyEntry struct {
	Seq       int      `json:"seq"`
	Label     string   `json:"label"`
	Now       int64    `json:"now"`
	ElapsedMS int64    `json:"elapsedMs"`
	Changes   []change `json:"changes"`
	// Hit are the breakpoints this entry hit.
	Hit []string `json:"hit,omitempty"`
}

// maxLog caps the log entries and history kept for one game.
const maxLog = 5000

// debugClock is a game clock that can stop and jump. While running it
// follows real time; paused, it stands still.
type debugClock struct {
	mu      sync.Mutex
	virtual time.Time
	real    time.Time // Real time when virtual was last brought up to date.
	paused  bool
}

func newDebugClock() *debugClock {
	now := time.Now()
	return &debugClock{virtual: now, real: now}
}

func (c *debugClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sync()
	return c.virtual
}

func (c *debugClock) sync() {
	now := time.Now()
	if !c.paused {
		c.virtual = c.virtual.Add(now.Sub(c.real))
	}
	c.real = now
}

func (c *debugClock) setPaused(p bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sync()
	c.paused = p
}

func (c *debugClock) isPaused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

// jump moves the clock forward to t; it never goes back.
func (c *debugClock) jump(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sync()
	if t.After(c.virtual) {
		c.virtual = t
	}
}

// playEntry is one line of a playtest's log: a message the server sent the
// player, or a command the player typed.
type playEntry struct {
	Seq int   `json:"seq"`
	At  int64 `json:"at"` // Milliseconds since the game started.
	// Typed is the command the player sent; Message is what the server sent.
	Typed   string          `json:"typed,omitempty"`
	Message json.RawMessage `json:"message,omitempty"`
	// Error is why the server refused the command typed just before.
	Error *protocol.Error `json:"error,omitempty"`
	// To names the players a message went to, when the debugger only
	// watches the game.
	To []string `json:"to,omitempty"`
	// Note is the editor's own line, such as how "try from here" started.
	Note string `json:"note,omitempty"`
}

// playPeer is the playtester's connection: it keeps what the game sends.
type playPeer struct {
	id    string
	start time.Time
	mu    sync.Mutex
	log   []playEntry
	next  int
}

func (p *playPeer) ID() string { return p.id }
func (p *playPeer) Close()     {}
func (p *playPeer) Send(m protocol.Message) {
	data, err := json.Marshal(m)
	if err != nil {
		data, _ = json.Marshal(map[string]string{"type": "error", "text": err.Error()})
	}
	p.add(playEntry{Message: data})
}
func (p *playPeer) add(e playEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e.Seq, e.At = p.next, time.Since(p.start).Milliseconds()
	p.next++
	p.log = append(p.log, e)
	if len(p.log) > maxLog {
		p.log = p.log[len(p.log)-maxLog:]
	}
}
func (p *playPeer) since(after int) []playEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []playEntry{}
	for _, e := range p.log {
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out
}

// playStatus is what GET /api/playtest returns.
type playStatus struct {
	Running    bool               `json:"running"`
	Paused     bool               `json:"paused"`
	Generation int                `json:"generation"`
	World      string             `json:"world,omitempty"`
	Revision   int                `json:"revision,omitempty"`
	Game       *protocol.GameView `json:"game,omitempty"`
	// State is the game as the last change left it.
	State *game.Snapshot `json:"state,omitempty"`
	// Clock is the game clock now, in Unix milliseconds.
	Clock   int64          `json:"clock,omitempty"`
	Entries []playEntry    `json:"entries"`
	History []historyEntry `json:"history"`
	// Breakpoints are what pauses the game when it changes: entity ids,
	// "flag:<name>" or "player:<id>".
	Breakpoints []string `json:"breakpoints"`
	// Hit is the history entry the last breakpoint paused on, or -1.
	Hit int `json:"hit"`
	// Seen are the story beats this game has reached, in the order it
	// reached them, each with what did it.
	Seen []beatSeen `json:"seen"`
	// Code is the game's invite code, and Server the loopback address the
	// Godot client joins it at.
	Code   string `json:"code,omitempty"`
	Server string `json:"server,omitempty"`
	// Client is the command that opens the Godot client
	// (BELLWEATHER_CLIENT), or "" if none is set.
	Client string `json:"client"`
	// Spectate is whether the game is played in the Godot client, and
	// Watching whether the editor's own player has left it to them: the
	// entries are then every message the game sends, with who it's for.
	Spectate bool `json:"spectate"`
	Watching bool `json:"watching"`
}

// startOptions say how a game starts: in the lobby, so others (the Godot
// client) can join before anyone types start, and with the clock stopped.
type startOptions struct {
	lobby, paused bool
	from          *tryFrom
}

// tryFrom is where "try from here" starts a game: the player is put in a
// room, carrying things, with facts already set, right after start.
type tryFrom struct {
	Room string `json:"room"`
	// Facts are fact ids from the fact index: flag:NAME or
	// state:ENTITY.KEY. Carrying a thing is given in Carry.
	Facts []string `json:"facts"`
	Carry []string `json:"carry"`
}

// setUp applies a tryFrom to a game that has started.
func (run *playRun) setUp(ctx context.Context, from *tryFrom, names map[string]string) error {
	for _, f := range from.Facts {
		kind, rest, _ := strings.Cut(f, ":")
		var op game.Operation
		switch kind {
		case "flag":
			op = func(s *game.State, _ int64) (any, []game.Delivery, error) {
				s.DebugFlag(rest, true)
				return nil, nil, nil
			}
		case "state":
			entity, key, ok := strings.Cut(rest, ".")
			if !ok {
				return fmt.Errorf("fact %s names no state", f)
			}
			op = func(s *game.State, _ int64) (any, []game.Delivery, error) {
				out, err := s.DebugChange(world.Change{Entity: entity, Set: key})
				return nil, out, err
			}
		case "item":
			from.Carry = append(from.Carry, rest)
			continue
		default:
			return fmt.Errorf("unknown fact %s", f)
		}
		if _, err := run.manager.Debug(ctx, run.code, "try from here sets "+rest, op); err != nil {
			return err
		}
	}
	err := run.manager.DebugPlayer(ctx, run.peer, "try from here places the player", func(s *game.State, player string) ([]game.Delivery, error) {
		return nil, s.DebugSetup(player, from.Room, from.Carry)
	})
	if err != nil {
		return err
	}
	name := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
	note := "Started"
	if from.Room != "" {
		note += " in " + name(from.Room)
	}
	if n := len(from.Facts); n > 0 {
		note += fmt.Sprintf(" with %d fact%s set", n, map[bool]string{true: "", false: "s"}[n == 1])
	}
	if len(from.Carry) > 0 {
		carried := make([]string, len(from.Carry))
		for i, c := range from.Carry {
			carried[i] = name(c)
		}
		note += ", carrying " + strings.Join(carried, ", ")
	}
	run.peer.add(playEntry{Note: note})
	run.peer.add(playEntry{Typed: "look"})
	_, err = handle(ctx, run, protocol.Request{Op: "command", Text: "look"})
	return err
}

// start ends any game being played and starts a new one of the working
// copy, with one player who types start unless the game should wait in
// the lobby.
func (pt *playtest) start(ctx context.Context, w *Workspace, name string, watch []string, o startOptions) error {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Tester"
	}
	pw, revision, err := w.Playable()
	if err != nil {
		return fmt.Errorf("the world doesn't load, so it can't be played: %w", err)
	}
	pt.mu.Lock()
	defer pt.mu.Unlock()
	pt.stopLocked()
	clock := newDebugClock()
	run := &playRun{
		manager:  admission.New(clock, pw),
		peer:     &playPeer{id: "playtest", start: time.Now()},
		clock:    clock,
		world:    pw.Name,
		revision: revision,
		watch:    clean(watch),
		hit:      -1,
		beats:    pw.Beats,
		names:    pw.Names,
	}
	run.manager.Observe = run.observe
	run.manager.Overhear = run.overhear
	run.manager.Hold = func(string) error {
		if clock.isPaused() {
			return protocol.Fail("PAUSED", "The game is paused in the editor. Resume or step it there.")
		}
		return nil
	}
	steps := []protocol.Request{{Op: "login", Name: name}, {Op: "create"}}
	if !o.lobby && !o.paused {
		steps = append(steps, protocol.Request{Op: "command", Text: "start"})
	}
	for _, r := range steps {
		if r.Op == "command" {
			run.peer.add(playEntry{Typed: r.Text})
		}
		v, err := handle(ctx, run, r)
		if err != nil {
			run.manager.Close()
			return err
		}
		run.setView(v.Game)
		if v.Game != nil && run.code == "" {
			run.mu.Lock()
			run.code = v.Game.Code
			run.mu.Unlock()
		}
	}
	if o.from != nil && !o.lobby && !o.paused {
		if err := run.setUp(ctx, o.from, pw.Names); err != nil {
			run.manager.Close()
			return fmt.Errorf("try from here: %w", err)
		}
	}
	if o.paused {
		clock.setPaused(true)
	}
	// The Godot client joins through a WebSocket on loopback; the
	// transport refuses pages from other sites.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		run.manager.Close()
		return err
	}
	transport := websocket.New(run.manager)
	mux := http.NewServeMux()
	mux.Handle("/ws", transport)
	run.listen = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	run.url = "ws://" + listener.Addr().String() + "/ws"
	go func() { _ = run.listen.Serve(listener) }()
	tick, stop := context.WithCancel(context.Background())
	run.stop = stop
	run.ticking.Add(1)
	go func() {
		defer run.ticking.Done()
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-tick.Done():
				return
			case <-t.C:
				if !clock.isPaused() {
					_ = run.manager.Tick(tick)
				}
			}
		}
	}()
	pt.run = run
	pt.generation++
	return nil
}

// clean drops blank and repeated breakpoints.
func clean(watch []string) []string {
	out := []string{}
	for _, w := range watch {
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func (r *playRun) setView(v *protocol.GameView) {
	if v == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.view = v
}

// observe records a change the game made, and pauses the game if a
// breakpoint watches what changed.
func (r *playRun) observe(code, label string, snap game.Snapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.code != "" && code != r.code {
		return
	}
	changes := []change{}
	if r.have {
		changes = append(changes, diff(r.latest, snap)...)
	}
	r.latest, r.have = snap, true
	// The editor's player leaves the lobby to the game client once it
	// joins. It can't leave from here: the manager is still admitting.
	if r.spectate && !r.watching && strings.HasSuffix(label, " joins") {
		r.watching = true
		go r.withdraw()
	}
	// A command is worth listing even when it changes nothing; a clock
	// tick or a sync that changes nothing isn't.
	listed := len(changes) > 0 || strings.HasPrefix(label, "> ")
	seq := -1
	if listed {
		seq = r.nextSeq
	}
	r.see(seq, label, snap)
	if !listed {
		return
	}
	e := historyEntry{Seq: r.nextSeq, Label: label, Now: snap.Now, ElapsedMS: snap.ElapsedMS, Changes: changes}
	r.nextSeq++
	for _, c := range changes {
		if c.Subject != "" && slices.Contains(r.watch, c.Subject) && !slices.Contains(e.Hit, c.Subject) {
			e.Hit = append(e.Hit, c.Subject)
		}
	}
	if len(e.Hit) > 0 {
		r.clock.setPaused(true)
		r.hit = e.Seq
	}
	r.history = append(r.history, e)
	if len(r.history) > maxLog {
		r.history = r.history[len(r.history)-maxLog:]
	}
}

// withdraw takes the editor's player out of the lobby, so only the players
// it watches are in the game.
func (r *playRun) withdraw() {
	err := r.manager.Withdraw(context.Background(), r.peer)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.watching = false
		data, _ := json.Marshal(protocol.Message{Type: "event", Stream: "command", Kind: "error", Text: "The editor's player couldn't leave the game: " + err.Error()})
		r.peer.add(playEntry{Message: data})
		return
	}
	r.view = nil
}

// overhear keeps a copy of what the game sends the players the debugger
// watches, once the editor's own player has left.
func (r *playRun) overhear(d game.Delivery) {
	r.mu.Lock()
	watching, players := r.watching, r.latest.Players
	r.mu.Unlock()
	if !watching {
		return
	}
	data, err := json.Marshal(d.Message)
	if err != nil {
		return
	}
	var to []string
	for _, id := range d.Recipients {
		name := id
		for _, p := range players {
			if strings.TrimPrefix(p.ID, "player:") == id {
				name = p.Name
			}
		}
		to = append(to, name)
	}
	r.peer.add(playEntry{Message: data, To: to})
}

func (pt *playtest) current() (*playRun, error) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.run == nil {
		return nil, errNotPlaying
	}
	return pt.run, nil
}

// command sends one line the player typed.
func (pt *playtest) command(ctx context.Context, text string) error {
	run, err := pt.current()
	if err != nil {
		return err
	}
	run.peer.add(playEntry{Typed: text})
	v, err := handle(ctx, run, protocol.Request{Op: "command", Text: text})
	if p := (*protocol.Error)(nil); errors.As(err, &p) {
		run.peer.add(playEntry{Error: p})
	}
	if err == nil {
		run.setView(v.Game)
	}
	return err
}

// pause stops or restarts the game's clock.
func (pt *playtest) pause(paused bool) error {
	run, err := pt.current()
	if err != nil {
		return err
	}
	run.clock.setPaused(paused)
	if !paused {
		run.mu.Lock()
		run.hit = -1
		run.mu.Unlock()
	}
	return nil
}

// step pauses the game, moves its clock to the next thing it has to do
// (or one second on, if nothing is due), and lets the clock tick once.
func (pt *playtest) step(ctx context.Context) error {
	run, err := pt.current()
	if err != nil {
		return err
	}
	run.clock.setPaused(true)
	run.mu.Lock()
	next := run.latest.Next
	run.hit = -1
	run.mu.Unlock()
	to := run.clock.Now().Add(time.Second)
	if next > 0 {
		to = time.UnixMilli(next)
	}
	run.clock.jump(to)
	return run.manager.Tick(ctx)
}

// playEdit changes the running game, not the world file: it sets or
// clears a flag, or makes one change to an entity.
type playEdit struct {
	Flag   string `json:"flag,omitempty"`
	On     bool   `json:"on,omitempty"`
	Entity string `json:"entity,omitempty"`
	Set    string `json:"set,omitempty"`
	Clear  string `json:"clear,omitempty"`
	MoveTo string `json:"moveTo,omitempty"`
	Remove bool   `json:"remove,omitempty"`
}

func (pt *playtest) edit(ctx context.Context, e playEdit) error {
	run, err := pt.current()
	if err != nil {
		return err
	}
	var label string
	var op game.Operation
	switch {
	case e.Flag != "":
		label = "editor clears flag " + e.Flag
		if e.On {
			label = "editor sets flag " + e.Flag
		}
		op = func(s *game.State, _ int64) (any, []game.Delivery, error) {
			s.DebugFlag(e.Flag, e.On)
			return nil, nil, nil
		}
	case e.Entity != "":
		c := world.Change{Entity: e.Entity, Set: e.Set, Clear: e.Clear, MoveTo: e.MoveTo, Remove: e.Remove}
		switch {
		case c.Set != "":
			label = "editor sets " + e.Entity + "." + c.Set
		case c.Clear != "":
			label = "editor clears " + e.Entity + "." + c.Clear
		case c.MoveTo != "":
			label = "editor moves " + e.Entity + " to " + c.MoveTo
		default:
			label = "editor takes " + e.Entity + " out of play"
		}
		op = func(s *game.State, _ int64) (any, []game.Delivery, error) {
			out, err := s.DebugChange(c)
			return nil, out, err
		}
	default:
		return errors.New("name a flag or an entity to change")
	}
	_, err = run.manager.Debug(ctx, run.code, label, op)
	return err
}

func (pt *playtest) breakpoints(watch []string) error {
	run, err := pt.current()
	if err != nil {
		return err
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	run.watch = clean(watch)
	return nil
}

func (pt *playtest) stop() {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	pt.stopLocked()
}

func (pt *playtest) stopLocked() {
	if pt.run == nil {
		return
	}
	pt.run.stop()
	pt.run.ticking.Wait()
	_ = pt.run.listen.Close()
	pt.run.manager.Close()
	pt.run = nil
}

func (pt *playtest) status(after, historyAfter int) playStatus {
	pt.mu.Lock()
	run, gen := pt.run, pt.generation
	pt.mu.Unlock()
	s := playStatus{Generation: gen, Entries: []playEntry{}, History: []historyEntry{}, Breakpoints: []string{}, Seen: []beatSeen{}, Hit: -1, Client: os.Getenv(clientEnv)}
	if run == nil {
		return s
	}
	run.mu.Lock()
	watching := run.watching
	run.mu.Unlock()
	// sync reads where the game is now; it changes nothing.
	if !watching {
		if v, err := run.manager.Handle(context.Background(), run.peer, protocol.Request{Op: "sync"}); err == nil {
			run.setView(v.Game)
		}
	}
	run.mu.Lock()
	s.Spectate, s.Watching = run.spectate, run.watching
	s.Game = run.view
	if run.have {
		snap := run.latest
		s.State = &snap
	}
	for _, e := range run.history {
		if e.Seq > historyAfter {
			s.History = append(s.History, e)
		}
	}
	s.Breakpoints = slices.Clone(run.watch)
	s.Hit = run.hit
	s.Seen = slices.Clone(run.seen)
	run.mu.Unlock()
	s.Running, s.World, s.Revision = true, run.world, run.revision
	s.Code, s.Server = run.code, run.url
	s.Paused = run.clock.isPaused()
	s.Clock = run.clock.Now().UnixMilli()
	s.Entries = run.peer.since(after)
	return s
}

// handle checks a request as the server checks one from the network, then
// runs it.
func handle(ctx context.Context, run *playRun, r protocol.Request) (protocol.SessionView, error) {
	r.ID, r.Version = "playtest", protocol.Version
	data, err := json.Marshal(r)
	if err != nil {
		return protocol.SessionView{}, err
	}
	if r, err = protocol.Decode(data); err != nil {
		return protocol.SessionView{}, err
	}
	return run.manager.Handle(ctx, run.peer, r)
}

var errNotPlaying = errors.New("no game is being played; start one first")

// clientEnv names the command that opens the Godot client, such as
// "godot --path client" in a checkout, or an exported client's path.
const clientEnv = "BELLWEATHER_CLIENT"

// openClient starts the Godot client, joined to the game being played. It
// doesn't wait for the client to close.
func (pt *playtest) openClient(name string) error {
	run, err := pt.current()
	if err != nil {
		return err
	}
	command := os.Getenv(clientEnv)
	if command == "" {
		return fmt.Errorf("set %s to the command that opens the game client (for example \"godot --path client\"), or start a client yourself with -- --server=%s --join=%s", clientEnv, run.url, run.code)
	}
	args, err := shellwords.Parse(command)
	if err != nil || len(args) == 0 {
		return fmt.Errorf("%s: %q isn't a command", clientEnv, command)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Player"
	}
	args = append(args, "--", "--server="+run.url, "--join="+run.code, "--name="+name, "--relay=none")
	cmd := exec.Command(args[0], args[1:]...)
	// Set before the client can join, so its join is seen.
	run.mu.Lock()
	before := run.spectate
	run.spectate = true
	run.mu.Unlock()
	if err := cmd.Start(); err != nil {
		run.mu.Lock()
		run.spectate = before
		run.mu.Unlock()
		return fmt.Errorf("open the game client: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// routes adds the playtest API to mux.
func (pt *playtest) routes(mux *http.ServeMux, w *Workspace) {
	number := func(r *http.Request, name string) (int, error) {
		n := -1
		if a := r.URL.Query().Get(name); a != "" {
			var err error
			if n, err = strconv.Atoi(a); err != nil {
				return 0, fmt.Errorf("%s: %w", name, err)
			}
		}
		return n, nil
	}
	mux.HandleFunc("GET /api/playtest", func(rw http.ResponseWriter, r *http.Request) {
		after, err := number(r, "after")
		if err != nil {
			fail(rw, http.StatusBadRequest, err)
			return
		}
		history, err := number(r, "history")
		if err != nil {
			fail(rw, http.StatusBadRequest, err)
			return
		}
		writeJSON(rw, http.StatusOK, pt.status(after, history))
	})
	// answer replies to a debugger request with the whole status, or the
	// error: 409 when no game runs.
	answer := func(rw http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, errNotPlaying):
			fail(rw, http.StatusConflict, err)
		case err != nil:
			fail(rw, http.StatusUnprocessableEntity, err)
		default:
			writeJSON(rw, http.StatusOK, pt.status(-1, -1))
		}
	}
	mux.HandleFunc("POST /api/playtest/start", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Name        string   `json:"name"`
			Breakpoints []string `json:"breakpoints"`
			// Lobby starts the game without typing start, so the game client
			// can join first; Paused also stops its clock.
			Lobby  bool `json:"lobby"`
			Paused bool `json:"paused"`
			// From starts the game somewhere else, with facts set.
			From *tryFrom `json:"from"`
		}
		if !decode(rw, r, &req) {
			return
		}
		answer(rw, pt.start(r.Context(), w, req.Name, req.Breakpoints, startOptions{lobby: req.Lobby, paused: req.Paused, from: req.From}))
	})
	// POST /api/playtest/client opens the Godot client, joined to the game.
	mux.HandleFunc("POST /api/playtest/client", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if !decode(rw, r, &req) {
			return
		}
		answer(rw, pt.openClient(req.Name))
	})
	mux.HandleFunc("POST /api/playtest/command", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Text string `json:"text"`
		}
		if !decode(rw, r, &req) {
			return
		}
		// A refused command is part of play: the log shows the error, and
		// the page shows it too.
		if err := pt.command(r.Context(), req.Text); err != nil {
			answer(rw, err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/playtest/pause", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Paused bool `json:"paused"`
		}
		if !decode(rw, r, &req) {
			return
		}
		answer(rw, pt.pause(req.Paused))
	})
	mux.HandleFunc("POST /api/playtest/step", func(rw http.ResponseWriter, r *http.Request) {
		answer(rw, pt.step(r.Context()))
	})
	mux.HandleFunc("POST /api/playtest/edit", func(rw http.ResponseWriter, r *http.Request) {
		var req playEdit
		if !decode(rw, r, &req) {
			return
		}
		answer(rw, pt.edit(r.Context(), req))
	})
	mux.HandleFunc("PUT /api/playtest/breakpoints", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Breakpoints []string `json:"breakpoints"`
		}
		if !decode(rw, r, &req) {
			return
		}
		answer(rw, pt.breakpoints(req.Breakpoints))
	})
	mux.HandleFunc("POST /api/playtest/stop", func(rw http.ResponseWriter, _ *http.Request) {
		pt.stop()
		writeJSON(rw, http.StatusOK, pt.status(-1, -1))
	})
}
