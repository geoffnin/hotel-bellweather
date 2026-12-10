// Package admission handles login, Start Game, and Join Game by invite; each game still owns its own state.
package admission

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/store"
	"hotel-bellweather/internal/world"
	"strings"
	"sync"
)

type Peer interface {
	ID() string
	Send(protocol.Message)
	Close()
}
type Repository interface {
	CreateIdentity(store.Identity) error
	Lookup(string) (store.Identity, error)
	Load() ([]*game.State, error)
	Save(*game.State) error
	Delete(string) error
	Prune([]string) error
	SaveWorld(fingerprint string, content []byte) error
	LoadWorld(fingerprint string) ([]byte, error)
	PruneWorlds(keep []string) error
}
type connection struct {
	identity store.Identity
	peer     Peer
}
type Manager struct {
	world       *world.World
	store       Repository
	clock       game.Clock
	lifecycle   sync.Mutex // Serializes admission/replacement/expiration, never ordinary game commands.
	mu          sync.RWMutex
	games       map[string]*game.Session
	connections map[string]connection
	online      map[string]Peer
	closed      bool
	prunedAt    *int64 // Clock time of the last identity prune; nil before the first.
}

// PruneMS is how often Tick prunes stale identities. Each prune is a database query, so
// running it every tick would spend most of a hosted database's daily read quota.
const PruneMS int64 = 3_600_000

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func hash(token string) string {
	b := sha256.Sum256([]byte(strings.ToLower(token)))
	return hex.EncodeToString(b[:])
}

func New(w *world.World, repo Repository, clock game.Clock) (*Manager, error) {
	m := &Manager{world: w, store: repo, clock: clock, games: map[string]*game.Session{}, connections: map[string]connection{}, online: map[string]Peer{}}
	content, err := w.Content()
	if err != nil {
		return nil, err
	}
	if err = repo.SaveWorld(w.Fingerprint, content); err != nil {
		return nil, err
	}
	states, err := repo.Load()
	if err != nil {
		return nil, err
	}
	// Each saved game finishes on the content it started with; new games use the current world.
	worlds := map[string]*world.World{w.Fingerprint: w}
	for _, s := range states {
		if worlds[s.World] == nil {
			archived, err := repo.LoadWorld(s.World)
			if errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("saved game %s belongs to world content that this database has no copy of; use the original world or a new database", s.Code)
			}
			if err != nil {
				return nil, err
			}
			if worlds[s.World], err = world.Decode(s.World, archived); err != nil {
				return nil, err
			}
		}
		if err = game.ValidateSnapshot(worlds[s.World], s); err != nil {
			return nil, err
		}
	}
	keep := []string{w.Fingerprint}
	kept := map[string]bool{w.Fingerprint: true}
	for _, s := range states {
		now := clock.Now().UnixMilli()
		s.LastTime = now
		s.Paused = true
		for i := range s.Players {
			s.Players[i].Connected = false
		}
		if s.EmptySince == nil {
			// The server stopped while the game was occupied. Checkpoint the first known empty
			// time so another restart does not grant a fresh retention period.
			s.EmptySince = &now
			if err = repo.Save(s); err != nil {
				m.Close()
				return nil, err
			}
		}
		if now-*s.EmptySince >= game.RetentionMS {
			if err = repo.Delete(s.Code); err != nil {
				m.Close()
				return nil, err
			}
			continue
		}
		if !kept[s.World] {
			kept[s.World] = true
			keep = append(keep, s.World)
		}
		m.games[s.Code] = game.NewSession(worlds[s.World], s, clock, repo.Save, m.publish)
	}
	// Expired games no longer need their content. Games deleted later are pruned on the next start.
	if err = repo.PruneWorlds(keep); err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}
func (m *Manager) publish(out []game.Delivery) {
	for _, d := range out {
		for _, id := range d.Recipients {
			m.mu.RLock()
			peer := m.online[id]
			m.mu.RUnlock()
			if peer != nil {
				peer.Send(d.Message)
			}
		}
	}
}
func (m *Manager) lookup(peer Peer) (connection, *game.Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return connection{}, nil, protocol.Fail("SHUTDOWN", "Server is shutting down.")
	}
	c, ok := m.connections[peer.ID()]
	if !ok {
		return c, nil, protocol.Fail("LOGIN_REQUIRED", "Log in with a temporary name first.")
	}
	return c, m.games[c.identity.GameCode], nil
}
func sessionView(i store.Identity, v *protocol.GameView) protocol.SessionView {
	return protocol.SessionView{Version: protocol.Version, PlayerID: i.ID, Name: i.Name, Game: v}
}
func (m *Manager) Handle(ctx context.Context, peer Peer, r protocol.Request) (protocol.SessionView, error) {
	if r.Op == "login" || r.Op == "resume" {
		return m.authenticate(ctx, peer, r)
	}
	if r.Op == "create" || r.Op == "join" {
		return m.admit(ctx, peer, r)
	}
	c, session, err := m.lookup(peer)
	if err != nil {
		return protocol.SessionView{}, err
	}
	if session == nil {
		if r.Op == "sync" {
			return sessionView(c.identity, nil), nil
		}
		return protocol.SessionView{}, protocol.Fail("NOT_IN_GAME", "Start a game or join one with an invite code first.")
	}
	value, err := session.Do(ctx, func(s *game.State, now int64) (any, []game.Delivery, bool, error) {
		// Replacement tokens invalidate old connections even if a command was queued earlier.
		m.mu.RLock()
		current := m.online[c.identity.ID]
		m.mu.RUnlock()
		if current == nil || current.ID() != peer.ID() {
			return nil, nil, false, protocol.Fail("SESSION_REPLACED", "Reconnect on the active connection.")
		}
		var events []game.Delivery
		changed := false
		var err error
		if r.Op == "command" {
			events, changed, err = game.Apply(session.World(), s, c.identity.ID, r.Text, now)
		}
		return game.View(session.World(), s, c.identity.ID), events, changed, err
	})
	if err != nil {
		return protocol.SessionView{}, err
	}
	return sessionView(c.identity, value.(*protocol.GameView)), nil
}
func (m *Manager) authenticate(ctx context.Context, peer Peer, r protocol.Request) (protocol.SessionView, error) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.RLock()
	_, logged := m.connections[peer.ID()]
	closed := m.closed
	m.mu.RUnlock()
	if closed {
		return protocol.SessionView{}, protocol.Fail("SHUTDOWN", "Server is shutting down.")
	}
	if logged {
		return protocol.SessionView{}, protocol.Fail("ALREADY_LOGGED_IN", "This connection is already logged in.")
	}
	var identity store.Identity
	token := ""
	if r.Op == "login" {
		token = random(32)
		identity = store.Identity{ID: random(16), Name: r.Name, TokenHash: hash(token)}
		if err := m.store.CreateIdentity(identity); err != nil {
			return protocol.SessionView{}, err
		}
	} else {
		var err error
		identity, err = m.store.Lookup(hash(r.Token))
		if errors.Is(err, store.ErrNotFound) {
			return protocol.SessionView{}, protocol.Fail("INVALID_TOKEN", "Reconnect token is invalid or expired.")
		}
		if err != nil {
			return protocol.SessionView{}, err
		}
	}
	m.mu.RLock()
	session := m.games[identity.GameCode]
	old := m.online[identity.ID]
	m.mu.RUnlock()
	var view *protocol.GameView
	if session != nil {
		// Resuming saves at once: clearing EmptySince must reach storage, or a crash could
		// restore the old empty time and expire a game that a player had come back to.
		value, err := session.DoAndSave(ctx, func(s *game.State, now int64) (any, []game.Delivery, bool, error) {
			p := s.Player(identity.ID)
			if p == nil {
				return nil, nil, false, fmt.Errorf("identity has no seat in saved game")
			}
			p.Connected = true
			s.EmptySince = nil
			s.Paused = false
			s.LastTime = now
			return game.View(session.World(), s, identity.ID), nil, true, nil
		})
		if err != nil {
			return protocol.SessionView{}, err
		}
		view = value.(*protocol.GameView)
	} else {
		identity.GameCode = ""
	}
	m.mu.Lock()
	if old != nil {
		delete(m.connections, old.ID())
	}
	m.connections[peer.ID()] = connection{identity, peer}
	m.online[identity.ID] = peer
	m.mu.Unlock()
	if old != nil {
		old.Close()
	}
	v := sessionView(identity, view)
	v.Token = token
	return v, nil
}
func (m *Manager) admit(ctx context.Context, peer Peer, r protocol.Request) (protocol.SessionView, error) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	c, existing, err := m.lookup(peer)
	if err != nil {
		return protocol.SessionView{}, err
	}
	if existing != nil {
		return protocol.SessionView{}, protocol.Fail("ALREADY_IN_GAME", "You already have a reserved seat in a game.")
	}
	var view *protocol.GameView
	if r.Op == "create" {
		code := strings.ToUpper(random(4))
		m.mu.RLock()
		_, used := m.games[code]
		m.mu.RUnlock()
		for used {
			code = strings.ToUpper(random(4))
			m.mu.RLock()
			_, used = m.games[code]
			m.mu.RUnlock()
		}
		s := game.New(code, m.world, c.identity.ID, c.identity.Name, m.clock.Now().UnixMilli())
		if err = m.store.Save(s); err != nil {
			return protocol.SessionView{}, err
		}
		session := game.NewSession(m.world, s, m.clock, m.store.Save, m.publish)
		c.identity.GameCode = code
		m.mu.Lock()
		m.games[code] = session
		m.connections[peer.ID()] = c
		m.mu.Unlock()
		view = game.View(m.world, s, c.identity.ID)
		m.publish([]game.Delivery{s.Event([]string{c.identity.ID}, "world", "room", game.Describe(m.world, s, "car"), nil)})
	} else {
		m.mu.RLock()
		session := m.games[r.Code]
		m.mu.RUnlock()
		if session == nil {
			return protocol.SessionView{}, protocol.Fail("NO_GAME", "No game has that code.")
		}
		// A join is saved at once: the seat and the identity's game link must survive a crash.
		value, err := session.DoAndSave(ctx, func(s *game.State, now int64) (any, []game.Delivery, bool, error) {
			if err := s.Add(c.identity.ID, c.identity.Name); err != nil {
				return nil, nil, false, err
			}
			w := session.World()
			return game.View(w, s, c.identity.ID), []game.Delivery{s.Event(s.Audience("", c.identity.ID), "world", "joined", c.identity.Name+" takes a seat.", nil), s.Event([]string{c.identity.ID}, "world", "room", game.Describe(w, s, "car"), nil)}, true, nil
		})
		if err != nil {
			return protocol.SessionView{}, err
		}
		view = value.(*protocol.GameView)
		c.identity.GameCode = r.Code
		m.mu.Lock()
		m.connections[peer.ID()] = c
		m.mu.Unlock()
	}
	return sessionView(c.identity, view), nil
}
func (m *Manager) Disconnect(peer Peer) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	c, ok := m.connections[peer.ID()]
	if !ok {
		m.mu.Unlock()
		return nil
	}
	delete(m.connections, peer.ID())
	delete(m.online, c.identity.ID)
	session := m.games[c.identity.GameCode]
	m.mu.Unlock()
	if session == nil {
		return nil
	}
	// Leaving saves at once, along with any moves since the last checkpoint.
	_, err := session.DoAndSave(context.Background(), func(s *game.State, now int64) (any, []game.Delivery, bool, error) {
		p := s.Player(c.identity.ID)
		if p != nil {
			p.Connected = false
		}
		occupied := false
		for _, p := range s.Players {
			occupied = occupied || p.Connected
		}
		if !occupied {
			s.EmptySince = &now
		}
		return nil, nil, true, nil
	})
	return err
}
func (m *Manager) Tick(ctx context.Context) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.RLock()
	sessions := map[string]*game.Session{}
	for code, s := range m.games {
		sessions[code] = s
	}
	m.mu.RUnlock()
	// One game's failed checkpoint must not skip maintenance for the others.
	var failures error
	for code, session := range sessions {
		if ctx.Err() != nil {
			return errors.Join(failures, ctx.Err())
		}
		// The tick is the periodic checkpoint: it saves games changed more than SaveMS ago.
		value, err := session.DoAndCheckpoint(ctx, func(s *game.State, now int64) (any, []game.Delivery, bool, error) {
			// Recover presence after a transient failure to save a disconnect.
			m.mu.RLock()
			occupied := false
			for i := range s.Players {
				s.Players[i].Connected = m.online[s.Players[i].ID] != nil
				occupied = occupied || s.Players[i].Connected
			}
			m.mu.RUnlock()
			changed := false
			if !occupied && s.EmptySince == nil {
				s.EmptySince = &now
				changed = true
			}
			return s.EmptySince != nil && now-*s.EmptySince >= game.RetentionMS, nil, changed, nil
		})
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("game %s: %w", code, err))
			continue
		}
		if value.(bool) {
			if err := m.store.Delete(code); err != nil {
				// Stay registered so the next tick retries the deletion.
				failures = errors.Join(failures, fmt.Errorf("delete game %s: %w", code, err))
				continue
			}
			m.mu.Lock()
			delete(m.games, code)
			m.mu.Unlock()
			session.Stop()
		}
	}
	now := m.clock.Now().UnixMilli()
	if m.prunedAt != nil && now-*m.prunedAt < PruneMS {
		return failures
	}
	m.mu.RLock()
	protectedIDs := make([]string, 0, len(m.online))
	for id := range m.online {
		protectedIDs = append(protectedIDs, id)
	}
	m.mu.RUnlock()
	if err := m.store.Prune(protectedIDs); err != nil {
		return errors.Join(failures, err)
	}
	m.prunedAt = &now
	return failures
}
func (m *Manager) Close() error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	m.closed = true
	sessions := m.games
	m.games = map[string]*game.Session{}
	peers := m.online
	m.online = map[string]Peer{}
	m.connections = map[string]connection{}
	m.mu.Unlock()
	for _, peer := range peers {
		peer.Close()
	}
	var failures error
	for _, session := range sessions {
		// Shutdown saves every game, so a deploy or restart loses no moves.
		_, err := session.DoAndSave(context.Background(), func(s *game.State, now int64) (any, []game.Delivery, bool, error) {
			for i := range s.Players {
				s.Players[i].Connected = false
			}
			if s.EmptySince == nil {
				s.EmptySince = &now
			}
			return nil, nil, true, nil
		})
		failures = errors.Join(failures, err)
		session.Stop()
	}
	return failures
}
