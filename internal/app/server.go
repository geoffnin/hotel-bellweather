// Package app composes the loader, admission, and transport. Nothing is stored: games and
// identities live in memory, so a restart ends them. Drain lets players finish first.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"hotel-bellweather/internal/admission"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/relay"
	"hotel-bellweather/internal/transport/websocket"
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	ws "github.com/gorilla/websocket"
)

type Config struct {
	// WorldDirectory is the world new games play by default. Worlds adds
	// more, each a directory whose name is its id; players pick one when
	// they start a game.
	WorldDirectory string
	Worlds         []string
	Address        string
	Clock          game.Clock
	DisableTicker  bool
	// Relay, if set, is the relay's base URL (https://…); the share
	// operation puts a game online through it.
	Relay string
	// LogDirectory, if set, is where each game writes a log of everything
	// that happens in it, one file per game.
	LogDirectory string
}
type Server struct {
	URL string
	// WorldName is the default world's name.
	WorldName string
	http      *http.Server
	transport *websocket.Server
	manager   *admission.Manager
	draining  atomic.Bool
	cancel    context.CancelFunc
	life      context.Context // Ends when Close starts.
	wg        sync.WaitGroup
	once      sync.Once
	hostedMu  sync.Mutex
	hosted    map[string]*relay.Hosted // By game code.
}

func Start(config Config) (*Server, error) {
	var worlds []*game.Definitions
	seen := map[string]bool{}
	for _, dir := range append([]string{config.WorldDirectory}, config.Worlds...) {
		if dir == "" {
			continue
		}
		d, warnings, err := game.Compile(dir)
		if err != nil {
			return nil, fmt.Errorf("world %s: %w", dir, err)
		}
		for _, w := range warnings {
			log.Printf("world %s: %s", dir, w)
		}
		id := d.World().ID
		if seen[id] {
			return nil, fmt.Errorf("two worlds are named %s; each world's directory needs its own name", id)
		}
		seen[id] = true
		d.LogDir = config.LogDirectory
		worlds = append(worlds, d)
	}
	if len(worlds) == 0 {
		return nil, fmt.Errorf("no world to serve")
	}
	w := worlds[0].World()
	if config.Address == "" {
		config.Address = "127.0.0.1:3000"
	}
	listener, err := net.Listen("tcp", config.Address)
	if err != nil {
		return nil, err
	}
	if config.Clock == nil {
		config.Clock = game.RealClock{}
	}
	manager := admission.New(config.Clock, worlds...)
	transport := websocket.New(manager)
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{URL: "ws://" + listener.Addr().String() + "/ws", WorldName: w.Name, transport: transport, manager: manager, cancel: cancel, life: ctx, hosted: map[string]*relay.Hosted{}}
	if config.Relay != "" {
		client := &relay.Client{URL: config.Relay, Serve: func(ctx context.Context, conn *ws.Conn) {
			transport.ServeConn(ctx, conn, true)
		}}
		client.Gone = func(h *relay.Hosted) {
			// The relay forgot the game: stop advertising its code.
			s.hostedMu.Lock()
			for game, x := range s.hosted {
				if x == h {
					delete(s.hosted, game)
				}
			}
			s.hostedMu.Unlock()
			manager.Offline(h.Code)
		}
		manager.Share = func(ctx context.Context, game string) (string, error) {
			// Registration gives up after a while, or when the server closes;
			// the hosted game then lives on its own until Close or Unshare.
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			defer context.AfterFunc(s.life, cancel)()
			h, err := client.Host(ctx)
			if err != nil {
				return "", err
			}
			s.hostedMu.Lock()
			defer s.hostedMu.Unlock()
			if s.hosted == nil {
				go h.Close() // The server closed meanwhile.
				return "", fmt.Errorf("the server is closing")
			}
			if old := s.hosted[game]; old != nil {
				go old.Close()
			}
			s.hosted[game] = h
			return h.Code, nil
		}
		manager.Unshare = func(game string) {
			s.hostedMu.Lock()
			h := s.hosted[game]
			delete(s.hosted, game)
			s.hostedMu.Unlock()
			if h != nil {
				go h.Close()
			}
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/ws", transport)
	mux.HandleFunc("GET /health", func(wr http.ResponseWriter, r *http.Request) {
		wr.Header().Set("Content-Type", "application/json")
		status := "ok"
		if s.draining.Load() {
			// A load balancer or deploy script can stop routing new players here.
			status = "draining"
			wr.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(wr).Encode(map[string]any{"status": status, "world": w.Name, "worlds": manager.Worlds()})
	})
	s.http = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := s.http.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP listener: %v", err)
		}
	}()
	if !config.DisableTicker {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := manager.Tick(ctx); err != nil && ctx.Err() == nil {
						log.Printf("clock tick: %v", err)
					}
				}
			}
		}()
	}
	return s, nil
}

// Drain refuses new players and new games, then waits until every connected player has
// left or ctx ends, whichever comes first. Players are told ctx's deadline. Call Close
// afterwards.
func (s *Server) Drain(ctx context.Context) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(24 * time.Hour)
	}
	s.BeginDrain(deadline)
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	for s.transport.Connections() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-poll.C:
		}
	}
	return nil
}

// BeginDrain refuses new players and games without waiting, telling seated players the
// server stops at deadline. Drain calls it; later calls change nothing.
func (s *Server) BeginDrain(deadline time.Time) {
	s.draining.Store(true)
	s.manager.Drain(deadline)
	s.transport.Drain()
}

// Connections counts open player connections.
func (s *Server) Connections() int { return s.transport.Connections() }

// Tick is an in-process scheduling hook, not a public network operation.
func (s *Server) Tick(ctx context.Context) error { return s.manager.Tick(ctx) }

// Close disconnects everyone at once and ends every game.
func (s *Server) Close() {
	s.once.Do(func() {
		s.cancel()
		s.hostedMu.Lock()
		hosted := s.hosted
		s.hosted = nil
		s.hostedMu.Unlock()
		for _, h := range hosted {
			h.Close()
		}
		_ = s.http.Close()
		s.transport.Close()
		s.wg.Wait()
		s.manager.Close()
	})
}
