package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"hotel-bellweather/internal/admission"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
)

// A playtest is one game of the world being edited, unsaved edits included,
// played from the editor's Playtest workspace. It runs in this process with
// its own admission manager and no network listener: the editor's page sends
// commands through the API and polls for what the player was sent.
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
	stop     context.CancelFunc
	ticking  sync.WaitGroup
	world    string
	revision int // The workspace revision the game was started from.
	view     *protocol.GameView
}

// maxLog caps the entries kept for one game; older ones are dropped.
const maxLog = 5000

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
	Generation int                `json:"generation"`
	World      string             `json:"world,omitempty"`
	Revision   int                `json:"revision,omitempty"`
	Game       *protocol.GameView `json:"game,omitempty"`
	Entries    []playEntry        `json:"entries"`
}

// start ends any game being played and starts a new one of the working
// copy, with one player who has already typed start.
func (pt *playtest) start(ctx context.Context, w *Workspace, name string) error {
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
	run := &playRun{
		manager:  admission.New(game.RealClock{}, pw),
		peer:     &playPeer{id: "playtest", start: time.Now()},
		world:    pw.Name,
		revision: revision,
	}
	for _, r := range []protocol.Request{{Op: "login", Name: name}, {Op: "create"}, {Op: "command", Text: "start"}} {
		if r.Op == "command" {
			run.peer.add(playEntry{Typed: r.Text})
		}
		v, err := handle(ctx, run, r)
		if err != nil {
			run.manager.Close()
			return err
		}
		run.view = v.Game
	}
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
				_ = run.manager.Tick(tick)
			}
		}
	}()
	pt.run = run
	pt.generation++
	return nil
}

// command sends one line the player typed.
func (pt *playtest) command(ctx context.Context, text string) error {
	pt.mu.Lock()
	run := pt.run
	pt.mu.Unlock()
	if run == nil {
		return errNotPlaying
	}
	run.peer.add(playEntry{Typed: text})
	v, err := handle(ctx, run, protocol.Request{Op: "command", Text: text})
	if p := (*protocol.Error)(nil); errors.As(err, &p) {
		run.peer.add(playEntry{Error: p})
	}
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.run == run && err == nil {
		run.view = v.Game
	}
	return err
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
	pt.run.manager.Close()
	pt.run = nil
}

func (pt *playtest) status(after int) playStatus {
	pt.mu.Lock()
	run, gen := pt.run, pt.generation
	pt.mu.Unlock()
	s := playStatus{Generation: gen, Entries: []playEntry{}}
	if run == nil {
		return s
	}
	// The clock moves the game on between commands; sync reads where it is now.
	if v, err := run.manager.Handle(context.Background(), run.peer, protocol.Request{Op: "sync"}); err == nil && v.Game != nil {
		pt.mu.Lock()
		run.view = v.Game
		pt.mu.Unlock()
	}
	pt.mu.Lock()
	s.Game = run.view
	pt.mu.Unlock()
	s.Running, s.World, s.Revision = true, run.world, run.revision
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

// routes adds the playtest API to mux.
func (pt *playtest) routes(mux *http.ServeMux, w *Workspace) {
	mux.HandleFunc("GET /api/playtest", func(rw http.ResponseWriter, r *http.Request) {
		after := -1
		if a := r.URL.Query().Get("after"); a != "" {
			n, err := strconv.Atoi(a)
			if err != nil {
				fail(rw, http.StatusBadRequest, fmt.Errorf("after: %w", err))
				return
			}
			after = n
		}
		writeJSON(rw, http.StatusOK, pt.status(after))
	})
	mux.HandleFunc("POST /api/playtest/start", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if !decode(rw, r, &req) {
			return
		}
		if err := pt.start(r.Context(), w, req.Name); err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(rw, http.StatusOK, pt.status(-1))
	})
	mux.HandleFunc("POST /api/playtest/command", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Text string `json:"text"`
		}
		if !decode(rw, r, &req) {
			return
		}
		err := pt.command(r.Context(), req.Text)
		if errors.Is(err, errNotPlaying) {
			fail(rw, http.StatusConflict, err)
			return
		}
		// A refused command is part of play: the log shows the error, and
		// the page shows it too.
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/playtest/stop", func(rw http.ResponseWriter, _ *http.Request) {
		pt.stop()
		writeJSON(rw, http.StatusOK, pt.status(-1))
	})
}
