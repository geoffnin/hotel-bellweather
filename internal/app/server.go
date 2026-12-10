// Package app composes the loader, persistence, admission, and transport.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"hotel-bellweather/internal/admission"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/store"
	"hotel-bellweather/internal/transport/websocket"
	"hotel-bellweather/internal/world"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

type Config struct {
	WorldDirectory, Address string
	Store                   store.Config
	Clock                   game.Clock
	DisableTicker           bool
}
type Server struct {
	URL       string
	WorldName string
	http      *http.Server
	transport *websocket.Server
	manager   *admission.Manager
	store     *store.Store
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	once      sync.Once
	closeErr  error
}

// Start serves the world. Cancelling ctx abandons startup, including a wait for the lease.
func Start(ctx context.Context, config Config) (*Server, error) {
	w, err := world.Load(config.WorldDirectory)
	if err != nil {
		return nil, err
	}
	if config.Address == "" {
		config.Address = "127.0.0.1:3000"
	}
	// Bind before restoring games: a launch that cannot serve must never write snapshots.
	listener, err := net.Listen("tcp", config.Address)
	if err != nil {
		return nil, err
	}
	// Opening takes the deployment's lease, so a second server stops here.
	opening, cancelOpen := context.WithTimeout(ctx, config.Store.LeaseWait+30*time.Second)
	db, err := store.Open(opening, config.Store)
	cancelOpen()
	if err != nil {
		listener.Close()
		return nil, err
	}
	if config.Clock == nil {
		config.Clock = game.RealClock{}
	}
	manager, err := admission.New(w, db, config.Clock)
	if err != nil {
		listener.Close()
		db.Close()
		return nil, err
	}
	transport := websocket.New(manager)
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{URL: "ws://" + listener.Addr().String() + "/ws", WorldName: w.Name, transport: transport, manager: manager, store: db, cancel: cancel}
	mux := http.NewServeMux()
	mux.Handle("/ws", transport)
	mux.HandleFunc("GET /health", func(wr http.ResponseWriter, r *http.Request) {
		wr.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(wr).Encode(map[string]string{"status": "ok", "world": w.Name})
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
						log.Printf("clock checkpoint: %v", err)
					}
				}
			}
		}()
	}
	return s, nil
}

// Lost is closed if another server takes over this server's games; the server should stop.
func (s *Server) Lost() <-chan struct{} { return s.store.Lost() }

// Tick is an in-process scheduling hook, not a public network operation.
func (s *Server) Tick(ctx context.Context) error { return s.manager.Tick(ctx) }
func (s *Server) Close() error {
	s.once.Do(func() {
		s.cancel()
		_ = s.http.Close()
		s.transport.Close()
		s.wg.Wait()
		s.closeErr = errors.Join(s.manager.Close(), s.store.Close())
	})
	return s.closeErr
}
