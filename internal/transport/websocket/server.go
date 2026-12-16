// Package websocket adapts network connections to the application's typed protocol.
package websocket

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hotel-bellweather/internal/admission"
	"hotel-bellweather/internal/protocol"
	"log"
	"net/http"
	"sync"
	"time"

	ws "github.com/gorilla/websocket"
)

type Server struct {
	manager *admission.Manager
	mu      sync.Mutex
	peers   map[*peer]bool
	closed  bool
	drain   bool
	wg      sync.WaitGroup
}
type peer struct {
	id     string
	remote bool
	conn   *ws.Conn
	out    chan protocol.Message
	done   chan struct{}
	once   sync.Once
}

func (p *peer) ID() string   { return p.id }
func (p *peer) Remote() bool { return p.remote }
func (p *peer) Close()       { p.once.Do(func() { close(p.done); _ = p.conn.Close() }) }
func (p *peer) Send(message protocol.Message) {
	select {
	case <-p.done:
		return
	default:
	}
	select {
	case <-p.done:
	case p.out <- message:
	default:
		p.Close()
	}
}

// ResumeWindow is how long a connection opened while draining has to resume a seated player.
const ResumeWindow = 10 * time.Second

func New(manager *admission.Manager) *Server {
	return &Server{manager: manager, peers: map[*peer]bool{}}
}

// MaxConnections caps open connections, local and remote together.
const MaxConnections = 256

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	full := s.closed || len(s.peers) >= MaxConnections
	s.mu.Unlock()
	if full {
		http.Error(w, "Server unavailable", http.StatusServiceUnavailable)
		return
	}
	upgrader := ws.Upgrader{HandshakeTimeout: 5 * time.Second, ReadBufferSize: 4096, WriteBufferSize: 4096}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.ServeConn(r.Context(), conn, false)
}

// ServeConn serves one player's open WebSocket until it closes. A remote
// connection came through the relay from another computer, and the manager
// limits what it may do. It closes conn when it returns.
func (s *Server) ServeConn(parent context.Context, conn *ws.Conn, remote bool) {
	s.mu.Lock()
	if s.closed || len(s.peers) >= MaxConnections {
		s.mu.Unlock()
		_ = conn.Close()
		return
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	p := &peer{id: hex.EncodeToString(id), remote: remote, conn: conn, out: make(chan protocol.Message, 128), done: make(chan struct{})}
	s.peers[p] = true
	s.wg.Add(1)
	if s.drain {
		// While draining, a new connection may only reclaim a seat in a running game (the
		// manager refuses everything else), and must do so promptly.
		time.AfterFunc(ResumeWindow, func() {
			if !s.manager.Playing(p.id) {
				p.Close()
			}
		})
	}
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	writerDone := make(chan struct{})
	go func() { defer close(writerDone); p.write() }()
	defer func() {
		cancel()
		p.Close()
		<-writerDone
		if err := s.manager.Disconnect(p); err != nil {
			log.Printf("disconnect: %v", err)
		}
		s.mu.Lock()
		delete(s.peers, p)
		s.mu.Unlock()
		s.wg.Done()
	}()
	conn.SetReadLimit(8192)
	_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(45 * time.Second)) })
	type cached struct {
		raw     string
		message protocol.Message
	}
	cache := map[string]cached{}
	order := []string{}
	budget := 60.0
	refill := time.Now()
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		now := time.Now()
		budget = min(60, budget+now.Sub(refill).Seconds()*10)
		refill = now
		r, err := protocol.Decode(data)
		if kind != ws.TextMessage {
			err = protocol.Fail("BAD_REQUEST", "Use JSON text messages.")
		}
		if budget < 1 {
			err = protocol.Fail("RATE_LIMIT", "Too many requests. Slow down.")
		} else {
			budget--
		}
		if err == nil {
			if old, ok := cache[r.ID]; ok {
				if old.raw == string(data) {
					p.Send(old.message)
					continue
				}
				err = protocol.Fail("ID_REUSED", "Request IDs must be unique.")
			}
		}
		message := protocol.Message{Type: "result", ID: r.ID}
		if err == nil {
			var result protocol.SessionView
			result, err = s.manager.Handle(ctx, p, r)
			if err == nil {
				message.OK = true
				message.Data = result
			}
		}
		if err != nil {
			var known *protocol.Error
			if errors.As(err, &known) {
				message.Error = known
			} else {
				log.Printf("request failed: %v", err)
				message.Error = &protocol.Error{Code: "INTERNAL_ERROR", Message: "The server could not complete this request."}
			}
		}
		if message.OK {
			cache[r.ID] = cached{string(data), message}
			order = append(order, r.ID)
			if len(order) > 128 {
				delete(cache, order[0])
				order = order[1:]
			}
		}
		p.Send(message)
	}
}
func (p *peer) write() {
	defer p.Close()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-p.done:
			return
		case message := <-p.out:
			_ = p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if p.conn.WriteJSON(message) != nil {
				return
			}
		case <-ping.C:
			if p.conn.WriteControl(ws.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		}
	}
}

// Drain closes the open connections that have no game to finish. From then on, new
// connections get ResumeWindow to reclaim a seat in a running game, or are closed.
func (s *Server) Drain() {
	s.mu.Lock()
	s.drain = true
	idle := []*peer{}
	for p := range s.peers {
		if !s.manager.Playing(p.id) {
			idle = append(idle, p)
		}
	}
	s.mu.Unlock()
	for _, p := range idle {
		p.Close()
	}
}

// Connections counts open connections.
func (s *Server) Connections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.peers)
}

func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	for p := range s.peers {
		p.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}
