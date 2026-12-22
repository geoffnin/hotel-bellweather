// Package admission handles login, Start Game, and Join Game by invite; each game still owns its own state.
//
// Everything lives in memory. A server restart ends every game and forgets every reconnect
// token; a graceful shutdown drains first, so players can finish (see Drain).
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
	"hotel-bellweather/internal/world"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

type Peer interface {
	ID() string
	Send(protocol.Message)
	Close()
}

// A remote peer came through the relay from another computer. It may log in,
// join a shared game, play and leave, but not start or share a game, and it
// may resume only into a shared game. The host's own computer is trusted.
type remote interface{ Remote() bool }

func isRemote(p Peer) bool {
	r, ok := p.(remote)
	return ok && r.Remote()
}

// Identity is a temporary player identity, reclaimed with its private reconnect token.
type Identity struct{ ID, Name, GameCode string }

type account struct {
	Identity
	idleSince int64 // Clock milliseconds since it last had no seat; expires after IdentityTTL.
}
type connection struct {
	identity Identity
	peer     Peer
}
type Manager struct {
	// worlds are the worlds a new game can play, the default first.
	worlds []*game.Definitions
	// gameWorld is the id of the world each game plays.
	gameWorld   map[string]string
	clock       game.Clock
	lifecycle   sync.Mutex // Serializes admission/replacement/expiration, never ordinary game commands.
	mu          sync.RWMutex
	games       map[string]*game.Session
	accounts    map[string]*account // By token hash; only hashes are kept.
	connections map[string]connection
	online      map[string]Peer
	// Record, if set, receives every dialogue turn after its command succeeds,
	// outside the game's lock, with the id of the game's world. Set it
	// before serving.
	Record func(world, game, player, npc, said string, turn world.Turn)
	// Share, if set, puts a game online (registers it with the relay) and
	// returns the code friends join it with. Without it, share fails with
	// NO_RELAY. Set it before serving.
	Share func(ctx context.Context, game string) (online string, err error)
	// Unshare, if set, is told when a shared game ends, so it can take it
	// off the relay. Set it before serving.
	Unshare func(game string)
	// Observe, if set, is told what a game looks like after each change
	// that succeeds (a command, a clock tick, a player joining), with a
	// label for what caused it. The world editor's debugger sets it; set it
	// before serving.
	Observe func(game, label string, snapshot game.Snapshot)
	// Hold, if set, can refuse players' commands, as when the world
	// editor's debugger has paused the game. Set it before serving.
	Hold func(game string) error
	// Overhear, if set, gets a copy of every message a game sends, with
	// who it is for, as the world editor's debugger shows the messages of
	// the players it watches. Set it before serving.
	Overhear func(game.Delivery)
	sharing  sync.Mutex // Serializes share, relay call included.
	// shared maps each online code to its game's code.
	shared   map[string]string
	draining bool
	deadline time.Time // When a drain gives up and the server stops, ending every game.
	closed   bool
}

// do runs op on a game and, when Observe is set and op succeeds, pictures
// the game as op left it and tells Observe.
func (m *Manager) do(ctx context.Context, session *game.Session, code, label string, op game.Operation) (any, error) {
	if m.Observe == nil {
		return session.Do(ctx, op)
	}
	var snap game.Snapshot
	value, err := session.Do(ctx, func(s *game.State, now int64) (any, []game.Delivery, error) {
		value, out, err := op(s, now)
		if err == nil {
			snap = s.Snapshot()
		}
		return value, out, err
	})
	if err == nil {
		m.Observe(code, label, snap)
	}
	return value, err
}

// Games lists the codes of the games being played.
func (m *Manager) Games() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Sorted(maps.Keys(m.games))
}

// Debug runs op on a game for the world editor's debugger, as a command
// would run, and tells Observe what changed.
func (m *Manager) Debug(ctx context.Context, code, label string, op game.Operation) (any, error) {
	m.mu.RLock()
	session := m.games[code]
	m.mu.RUnlock()
	if session == nil {
		return nil, protocol.Fail("NO_GAME", "No game has that code.")
	}
	return m.do(ctx, session, code, label, op)
}

// DebugPlayer runs a debugger operation on the peer's own player, such as
// the world editor putting its player where "try from here" starts.
func (m *Manager) DebugPlayer(ctx context.Context, peer Peer, label string, op func(s *game.State, player string) ([]game.Delivery, error)) error {
	c, session, err := m.lookup(peer)
	if err != nil {
		return err
	}
	if session == nil {
		return protocol.Fail("NOT_IN_GAME", "Start a game or join one with an invite code first.")
	}
	_, err = m.do(ctx, session, c.identity.GameCode, label, func(s *game.State, _ int64) (any, []game.Delivery, error) {
		out, err := op(s, c.identity.ID)
		return nil, out, err
	})
	return err
}

// Withdraw takes the peer's player out of its game before the game starts,
// for the world editor's debugger: it seats a player to create a game, then
// leaves the game to the players it watches. The next player becomes host.
func (m *Manager) Withdraw(ctx context.Context, peer Peer) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	c, session, err := m.lookup(peer)
	if err != nil {
		return err
	}
	if session == nil {
		return protocol.Fail("NOT_IN_GAME", "Start a game or join one with an invite code first.")
	}
	_, err = m.do(ctx, session, c.identity.GameCode, c.identity.Name+" leaves the lobby", func(s *game.State, now int64) (any, []game.Delivery, error) {
		out, err := s.DebugWithdraw(c.identity.ID)
		return nil, out, err
	})
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.setGame(c.identity.ID, "")
	m.mu.Unlock()
	return nil
}

// IdentityTTL is how long an identity without a seat (never seated, or whose game expired)
// can still be resumed.
const IdentityTTL int64 = 86_400_000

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

// New serves the given worlds; the first is the one a game plays when
// create names none.
func New(clock game.Clock, worlds ...*world.World) *Manager {
	defs := make([]*game.Definitions, len(worlds))
	for i, w := range worlds {
		defs[i] = game.Compile(w)
	}
	return NewFrom(clock, defs...)
}

// NewFrom is New for worlds already compiled, such as worlds for the new
// engine core (game.CompileCore).
func NewFrom(clock game.Clock, worlds ...*game.Definitions) *Manager {
	return &Manager{clock: clock, worlds: worlds, gameWorld: map[string]string{}, games: map[string]*game.Session{}, accounts: map[string]*account{}, connections: map[string]connection{}, online: map[string]Peer{}, shared: map[string]string{}}
}

// Worlds lists the worlds a new game can play.
func (m *Manager) Worlds() []protocol.WorldInfo {
	out := []protocol.WorldInfo{}
	for _, d := range m.worlds {
		out = append(out, d.World())
	}
	return out
}

// definitions finds a world by id; empty means the first.
func (m *Manager) definitions(id string) (*game.Definitions, error) {
	for _, d := range m.worlds {
		if id == "" || d.World().ID == id {
			return d, nil
		}
	}
	return nil, protocol.Fail("NO_WORLD", "This server has no world by that name.")
}

// setGame records an identity's seat on its account and on its live connection.
func (m *Manager) setGame(id, code string) {
	for _, a := range m.accounts {
		if a.ID == id {
			a.GameCode = code
		}
	}
	if peer := m.online[id]; peer != nil {
		if c, ok := m.connections[peer.ID()]; ok {
			c.identity.GameCode = code
			m.connections[peer.ID()] = c
		}
	}
}

// publish sends a game's deliveries to their recipients' live connections.
// A message from a game reaches only players whose seat is in that game
// now: a player who left a finished game keeps an offline seat in it, and
// nothing from it may reach them in their next game.
func (m *Manager) publish(out []game.Delivery) {
	for _, d := range out {
		if m.Overhear != nil {
			m.Overhear(d)
		}
		for _, id := range d.Recipients {
			m.mu.RLock()
			peer := m.online[id]
			current := ""
			if peer != nil {
				current = m.connections[peer.ID()].identity.GameCode
			}
			m.mu.RUnlock()
			if peer != nil && (d.Message.Game == "" || d.Message.Game == current) {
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
func (m *Manager) sessionView(i Identity, v *protocol.GameView) protocol.SessionView {
	if v != nil {
		m.mu.RLock()
		v.AcceptingPlayers = v.AcceptingPlayers && !m.draining && !m.closed
		v.Online = m.onlineCode(v.Code)
		m.mu.RUnlock()
	}
	return protocol.SessionView{Version: protocol.Version, PlayerID: i.ID, Name: i.Name, Game: v, Worlds: m.Worlds()}
}

// onlineCode is a game's online code, or "" if it isn't shared. Call with m.mu held.
func (m *Manager) onlineCode(game string) string {
	for online, code := range m.shared {
		if code == game {
			return online
		}
	}
	return ""
}
func (m *Manager) Handle(ctx context.Context, peer Peer, r protocol.Request) (protocol.SessionView, error) {
	if isRemote(peer) && (r.Op == "create" || r.Op == "share") {
		return protocol.SessionView{}, protocol.Fail("HOST_ONLY", "Only the host's computer can start or share a game.")
	}
	if r.Op == "share" {
		return m.share(ctx, peer)
	}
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
			return m.sessionView(c.identity, nil), nil
		}
		return protocol.SessionView{}, protocol.Fail("NOT_IN_GAME", "Start a game or join one with an invite code first.")
	}
	if r.Op == "command" && m.Hold != nil {
		if err := m.Hold(c.identity.GameCode); err != nil {
			return protocol.SessionView{}, err
		}
	}
	if r.Op == "leave" {
		return m.leave(ctx, peer, c, session)
	}
	type spoken struct {
		game, npc, said string
		turn            world.Turn
	}
	var turns []spoken
	label := r.Op
	if r.Op == "command" {
		label = "> " + r.Text
	}
	value, err := m.do(ctx, session, c.identity.GameCode, label, func(s *game.State, now int64) (any, []game.Delivery, error) {
		turns = turns[:0]
		// Replacement tokens invalidate old connections even if a command was queued earlier.
		m.mu.RLock()
		current := m.online[c.identity.ID]
		m.mu.RUnlock()
		if current == nil || current.ID() != peer.ID() {
			return nil, nil, protocol.Fail("SESSION_REPLACED", "Reconnect on the active connection.")
		}
		var events []game.Delivery
		var err error
		if r.Op == "command" {
			var hook game.DialogueHook
			if m.Record != nil {
				hook = func(npc, said string, turn world.Turn) {
					turns = append(turns, spoken{s.Code, npc, said, turn})
				}
			}
			events, err = s.Apply(c.identity.ID, r.Text, now, hook)
		}
		return s.View(c.identity.ID), events, err
	})
	if err != nil {
		return protocol.SessionView{}, err
	}
	for _, t := range turns {
		m.mu.RLock()
		w := m.gameWorld[t.game]
		m.mu.RUnlock()
		m.Record(w, t.game, c.identity.ID, t.npc, t.said, t.turn)
	}
	return m.sessionView(c.identity, value.(*protocol.GameView)), nil
}
func (m *Manager) authenticate(ctx context.Context, peer Peer, r protocol.Request) (protocol.SessionView, error) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	_, logged := m.connections[peer.ID()]
	closed, draining := m.closed, m.draining
	var identity Identity
	token := ""
	found := false
	if r.Op == "login" {
		token = random(32)
		identity = Identity{ID: random(16), Name: r.Name}
		if !closed && !draining && !logged {
			m.accounts[hash(token)] = &account{identity, m.clock.Now().UnixMilli()}
		}
	} else if a := m.accounts[hash(r.Token)]; a != nil && !m.expired(a, m.clock.Now().UnixMilli()) {
		// From another computer, only a seat in a shared game (or none) can be resumed.
		if !isRemote(peer) || a.GameCode == "" || m.onlineCode(a.GameCode) != "" {
			identity, found = a.Identity, true
		}
	}
	m.mu.Unlock()
	if closed {
		return protocol.SessionView{}, protocol.Fail("SHUTDOWN", "Server is shutting down.")
	}
	if logged {
		return protocol.SessionView{}, protocol.Fail("ALREADY_LOGGED_IN", "This connection is already logged in.")
	}
	if draining && r.Op == "login" {
		return protocol.SessionView{}, protocol.Fail("DRAINING", "The server is restarting soon and isn't taking new players.")
	}
	if r.Op == "resume" && !found {
		return protocol.SessionView{}, protocol.Fail("INVALID_TOKEN", "Reconnect token is invalid or expired.")
	}
	m.mu.RLock()
	session := m.games[identity.GameCode]
	old := m.online[identity.ID]
	m.mu.RUnlock()
	if draining && session == nil {
		return protocol.SessionView{}, protocol.Fail("DRAINING", "The server is restarting soon; only players already in a game can reconnect.")
	}
	var view *protocol.GameView
	if session != nil {
		value, err := m.do(ctx, session, identity.GameCode, identity.Name+" reconnects", func(s *game.State, now int64) (any, []game.Delivery, error) {
			if !s.SetConnected(identity.ID, true, now) {
				return nil, nil, fmt.Errorf("identity has no seat in its game")
			}
			return s.View(identity.ID), nil, nil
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
	if session != nil {
		// The new connection starts with empty panes: send them again.
		if _, err := session.Do(ctx, func(s *game.State, now int64) (any, []game.Delivery, error) {
			s.Forget(identity.ID)
			return nil, nil, nil
		}); err != nil {
			return protocol.SessionView{}, err
		}
	}
	if draining {
		// A player reclaiming their seat mid-drain hears the deadline again.
		peer.Send(m.drainNotice())
	}
	v := m.sessionView(identity, view)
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
		return protocol.SessionView{}, protocol.Fail("ALREADY_IN_GAME", "You are already in a game.")
	}
	m.mu.RLock()
	draining := m.draining
	m.mu.RUnlock()
	if draining {
		return protocol.SessionView{}, protocol.Fail("DRAINING", "The server is restarting soon, so no new games can start or be joined.")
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
		defs, err := m.definitions(r.World)
		if err != nil {
			return protocol.SessionView{}, err
		}
		s, err := defs.New(code, c.identity.ID, c.identity.Name, m.clock.Now().UnixMilli())
		if err != nil {
			return protocol.SessionView{}, err
		}
		arrival := append(s.Arrival(c.identity.ID, false), s.Event([]string{c.identity.ID}, "command", "lobby", s.Notice(c.identity.ID, true, m.Share != nil), nil))
		arrival = append(arrival, s.Refresh()...)
		session := game.NewSession(s, m.clock, m.publish)
		c.identity.GameCode = code
		m.mu.Lock()
		m.games[code] = session
		m.gameWorld[code] = defs.World().ID
		m.setGame(c.identity.ID, code)
		m.mu.Unlock()
		view = s.View(c.identity.ID)
		if m.Observe != nil {
			m.Observe(code, c.identity.Name+" starts the game", s.Snapshot())
		}
		m.publish(arrival)
	} else {
		m.mu.RLock()
		code, online := m.shared[r.Code]
		if !online && !isRemote(peer) {
			code = r.Code
		}
		session := m.games[code]
		m.mu.RUnlock()
		if session == nil {
			return protocol.SessionView{}, protocol.Fail("NO_GAME", "No game has that code.")
		}
		r.Code = code
		// Seat the player in the game before it runs the join, which
		// publishes their first panes; publish drops a game's messages to
		// anyone not seated in it.
		m.mu.Lock()
		m.setGame(c.identity.ID, r.Code)
		m.mu.Unlock()
		value, err := m.do(ctx, session, r.Code, c.identity.Name+" joins", func(s *game.State, now int64) (any, []game.Delivery, error) {
			if err := s.Add(c.identity.ID, c.identity.Name); err != nil {
				return nil, nil, err
			}
			notice := s.Event([]string{c.identity.ID}, "command", "lobby", s.Notice(c.identity.ID, false, false), nil)
			return s.View(c.identity.ID), append(s.Arrival(c.identity.ID, true), notice), nil
		})
		if err != nil {
			m.mu.Lock()
			m.setGame(c.identity.ID, "")
			m.mu.Unlock()
			return protocol.SessionView{}, err
		}
		view = value.(*protocol.GameView)
		c.identity.GameCode = r.Code
	}
	return m.sessionView(c.identity, view), nil
}

// share puts the caller's game online, once; sharing it again returns the
// same code. The relay call happens outside the locks.
func (m *Manager) share(ctx context.Context, peer Peer) (protocol.SessionView, error) {
	c, session, err := m.lookup(peer)
	if err != nil {
		return protocol.SessionView{}, err
	}
	if session == nil {
		return protocol.SessionView{}, protocol.Fail("NOT_IN_GAME", "Start a game first, then share it.")
	}
	if m.Share == nil {
		return protocol.SessionView{}, protocol.Fail("NO_RELAY", "Online play isn't set up on this server.")
	}
	// An invite only makes sense while someone new can still join: once the
	// game has started (or is full or over) there is nobody left to invite.
	// A code shared earlier keeps working for the players already seated,
	// who reconnect through it.
	if _, err := session.Do(ctx, func(s *game.State, _ int64) (any, []game.Delivery, error) {
		return nil, nil, s.JoinError()
	}); err != nil {
		if f := (*protocol.Error)(nil); errors.As(err, &f) && f.Code == "STARTED" {
			return protocol.SessionView{}, protocol.Fail("STARTED", "The game has already started, so nobody new can join. Share it before you type start.")
		}
		return protocol.SessionView{}, err
	}
	code := c.identity.GameCode
	// One share at a time, so two at once register the game once.
	m.sharing.Lock()
	defer m.sharing.Unlock()
	m.mu.RLock()
	online := m.onlineCode(code)
	m.mu.RUnlock()
	if online == "" {
		if online, err = m.Share(ctx, code); err != nil {
			return protocol.SessionView{}, protocol.Fail("RELAY", "Couldn't put the game online: "+err.Error())
		}
		m.mu.Lock()
		m.shared[online] = code
		m.mu.Unlock()
	}
	peer.Send(protocol.Message{Type: "event", Game: code, Stream: "command", Kind: "lobby", Style: "system",
		Text: fmt.Sprintf("Friends can join with code %s: they type join %s on their title screen. It works while this game is open on your computer.", online, online)})
	return m.Handle(ctx, peer, protocol.Request{Op: "sync"})
}

// Offline forgets an online code the relay no longer knows, so the game
// stops advertising it and a later share registers the game again.
func (m *Manager) Offline(online string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.shared, online)
}

// leave takes a player out of a finished game and back to the lobby. Their
// seat stays in the game, offline, so the others' reports don't change.
func (m *Manager) leave(ctx context.Context, peer Peer, c connection, session *game.Session) (protocol.SessionView, error) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	_, err := m.do(ctx, session, c.identity.GameCode, c.identity.Name+" leaves", func(s *game.State, now int64) (any, []game.Delivery, error) {
		m.mu.RLock()
		current := m.online[c.identity.ID]
		m.mu.RUnlock()
		if current == nil || current.ID() != peer.ID() {
			return nil, nil, protocol.Fail("SESSION_REPLACED", "Reconnect on the active connection.")
		}
		if !s.Finished() {
			return nil, nil, protocol.Fail("GAME_IN_PROGRESS", "You can leave once the game is over.")
		}
		s.SetConnected(c.identity.ID, false, now)
		return nil, nil, nil
	})
	if err != nil {
		return protocol.SessionView{}, err
	}
	m.mu.Lock()
	m.setGame(c.identity.ID, "")
	now := m.clock.Now().UnixMilli()
	for _, a := range m.accounts {
		if a.ID == c.identity.ID {
			a.idleSince = now
		}
	}
	m.mu.Unlock()
	c.identity.GameCode = ""
	return m.sessionView(c.identity, nil), nil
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
	_, err := m.do(context.Background(), session, c.identity.GameCode, c.identity.Name+" disconnects", func(s *game.State, now int64) (any, []game.Delivery, error) {
		s.SetConnected(c.identity.ID, false, now)
		return nil, nil, nil
	})
	return err
}

// Tick pauses and expires empty games and forgets old identities that hold no seat.
func (m *Manager) Tick(ctx context.Context) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.RLock()
	sessions := map[string]*game.Session{}
	for code, s := range m.games {
		sessions[code] = s
	}
	m.mu.RUnlock()
	var failures error
	for code, session := range sessions {
		if ctx.Err() != nil {
			return errors.Join(failures, ctx.Err())
		}
		value, err := m.do(ctx, session, code, "clock", func(s *game.State, now int64) (any, []game.Delivery, error) {
			m.mu.RLock()
			defer m.mu.RUnlock()
			// A player who left a finished game is online, but not here.
			expired := s.RefreshPresence(func(id string) bool {
				p := m.online[id]
				return p != nil && m.connections[p.ID()].identity.GameCode == code
			}, now)
			return expired, nil, nil
		})
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("game %s: %w", code, err))
			continue
		}
		if value.(bool) {
			m.mu.Lock()
			delete(m.games, code)
			delete(m.gameWorld, code)
			online := m.onlineCode(code)
			delete(m.shared, online)
			now := m.clock.Now().UnixMilli()
			for _, a := range m.accounts {
				if a.GameCode == code {
					a.GameCode, a.idleSince = "", now
				}
			}
			m.mu.Unlock()
			session.Stop()
			if online != "" && m.Unshare != nil {
				m.Unshare(code)
			}
		}
	}
	now := m.clock.Now().UnixMilli()
	m.mu.Lock()
	for h, a := range m.accounts {
		if m.expired(a, now) {
			delete(m.accounts, h)
		}
	}
	m.mu.Unlock()
	return failures
}

// expired reports whether an account has been offline without a seat for IdentityTTL.
// Call with m.mu held.
func (m *Manager) expired(a *account, now int64) bool {
	return a.GameCode == "" && m.online[a.ID] == nil && now-a.idleSince >= IdentityTTL
}

// Drain starts a graceful shutdown that ends every game at deadline. Seated players keep
// playing, can reconnect to their seat, and are told the deadline; nobody can log in, start
// a game or take a seat. The transport disconnects connections that aren't Playing, and the
// server waits for the rest to leave (see app.Server.Drain).
func (m *Manager) Drain(deadline time.Time) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	if m.draining || m.closed {
		m.mu.Unlock()
		return
	}
	m.draining = true
	m.deadline = deadline
	notify := []Peer{}
	for _, c := range m.connections {
		if m.games[c.identity.GameCode] != nil {
			notify = append(notify, c.peer)
		}
	}
	m.mu.Unlock()
	notice := m.drainNotice()
	for _, p := range notify {
		p.Send(notice)
	}
}

// drainNotice tells a player when the server stops and that their game ends with it.
func (m *Manager) drainNotice() protocol.Message {
	m.mu.RLock()
	deadline := m.deadline
	m.mu.RUnlock()
	return protocol.Message{
		Type: "event", Stream: "world", Kind: "draining", Deadline: deadline.UnixMilli(),
		Text: fmt.Sprintf("The server is restarting. You can keep playing for up to %s; then this game ends and all its progress is lost. It stops sooner once every player has disconnected, so reconnect quickly if you drop. New games are paused.", approximately(time.Until(deadline))),
	}
}

// approximately renders a wait for people: "15 minutes", "1 minute", "30 seconds".
func approximately(d time.Duration) string {
	unit, n := "second", int64(max(d.Round(time.Second), time.Second)/time.Second)
	if d >= time.Minute {
		unit, n = "minute", int64(d.Round(time.Minute)/time.Minute)
	}
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// Playing reports whether a connection belongs to a player with a seat in a live game.
func (m *Manager) Playing(peerID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.connections[peerID]
	return ok && m.games[c.identity.GameCode] != nil
}

// Close disconnects everyone and ends every game.
func (m *Manager) Close() {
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
	for _, session := range sessions {
		session.Stop()
	}
}
