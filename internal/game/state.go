// Package game runs one playthrough of a world for the server: the roster
// of players, the clock, and the panes each player was last sent. The
// world itself plays out in a core.Game (internal/core).
package game

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/protocol"
)

// GraceMS is how long an empty game keeps its clock running before it
// pauses; RetentionMS is how long it stays paused before it ends.
const GraceMS int64 = 30_000
const RetentionMS int64 = 86_400_000

// Definitions is a compiled world, shared by every game that plays it.
type Definitions struct {
	core       *core.World
	world      protocol.WorldInfo
	maxPlayers int
	dir        string
	// LogDir, if set, is where a game of the world started by NewLogged
	// writes its log file (see log.go). Without it no game keeps a log.
	LogDir string
}

// World says which world these are, as players pick it.
func (d *Definitions) World() protocol.WorldInfo { return d.world }

// Fingerprint names this version of the world's files: the same files
// give the same fingerprint, so a log can say what was played.
func (d *Definitions) Fingerprint() string {
	h := sha256.New()
	err := filepath.WalkDir(d.dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(d.dir, path)
		fmt.Fprintf(h, "%s\x00%d\x00", filepath.ToSlash(rel), len(raw))
		h.Write(raw)
		return nil
	})
	if err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// An entity is a player: the client's id with a prefix.
type entity string

const playerPrefix = "player:"

func playerID(id string) entity { return entity(playerPrefix + id) }

// clientID is the id clients know the player by.
func (e entity) clientID() string { return strings.TrimPrefix(string(e), playerPrefix) }

type player struct {
	name      string
	connected bool
}

// State is one game. The session owns the only committed copy; an
// operation runs on a clone, which replaces it only if the operation
// succeeds.
type State struct {
	*Definitions
	players map[entity]player
	// party is the players in the order they joined.
	party []entity
	// sent is the JSON of the last pane of each kind each player was sent.
	sent map[entity]map[string]string
	// drawn is the game's change count when the panes were last drawn.
	drawn uint64

	Code       string
	host       entity
	ElapsedMS  int64
	LastTime   int64
	EmptySince *int64
	Paused     bool
	play       *corePlay
	log        *gameLog
}

// Delivery is a message and the players it goes to.
type Delivery struct {
	Recipients []string
	Message    protocol.Message
}

// New starts a game of these definitions with its host seated.
func (d *Definitions) New(code, id, name string, now int64) (*State, error) {
	return d.newCore(code, id, name, now, false)
}

// NewLogged is New for a game that writes a log to LogDir.
func (d *Definitions) NewLogged(code, id, name string, now int64) (*State, error) {
	return d.newCore(code, id, name, now, true)
}

func (s *State) Clone() *State {
	n := *s
	n.players = maps.Clone(s.players)
	n.party = slices.Clone(s.party)
	n.sent = maps.Clone(s.sent)
	for e, panes := range n.sent {
		n.sent[e] = maps.Clone(panes)
	}
	if s.EmptySince != nil {
		t := *s.EmptySince
		n.EmptySince = &t
	}
	n.play = s.play.clone()
	return &n
}

// Finished is whether the game has ended.
func (s *State) Finished() bool { return corePhase(s.play.game) == "finished" }

// JoinError says why nobody new can join: the game is over, has started
// (and the world doesn't let players join late), or is full.
func (s *State) JoinError() error { return s.coreJoinError() }

// Add seats a player.
func (s *State) Add(id, name string) error { return s.coreAdd(id, name) }

// Apply runs a player's typed command.
func (s *State) Apply(id, input string, now int64) ([]Delivery, error) {
	return s.coreApply(id, input)
}

// Advance runs the clock to now: it pauses an empty game after the grace
// period and plays the world's due timers.
func (s *State) Advance(now int64) ([]Delivery, bool) { return s.coreAdvance(now) }

// View is the game as one player's session sees it.
func (s *State) View(id string) *protocol.GameView { return s.coreView(id) }

// Notice tells a player who just started or joined the game what it is.
// Sharing tells the host to type share for an online code instead of
// handing out this game's own.
func (s *State) Notice(id string, created, sharing bool) string {
	return s.coreNotice(id, created, sharing)
}

// Refresh sends what the game told since the last refresh, and the panes
// that changed.
func (s *State) Refresh() []Delivery { return s.coreRefresh() }

// Forget drops what a player was last sent, so their next refresh sends
// every pane again, as a new connection needs.
func (s *State) Forget(id string) { delete(s.sent, playerID(id)) }

// Event addresses a message from the server itself to players.
func (s *State) Event(ids []string, stream, kind, text string) Delivery {
	style := ""
	if kind == "lobby" {
		style = "system"
	}
	return Delivery{ids, protocol.Message{Type: "event", Game: s.Code, Stream: stream, Kind: kind, Text: text, Style: style}}
}

// Leave takes a player out of the game for good: the world's systems on
// quit hear of it (std's end the game when its host leaves), and their
// seat stays, offline, so the others' reports don't change.
func (s *State) Leave(id string, now int64) {
	if p, ok := s.play.entity[id]; ok {
		s.play.game.Quit(p)
	}
	s.SetConnected(id, false, now)
}

// SetConnected keeps the player's place in the game, location and inventory on disconnect.
func (s *State) SetConnected(id string, connected bool, now int64) bool {
	e := playerID(id)
	p, ok := s.players[e]
	if !ok {
		return false
	}
	p.connected = connected
	s.players[e] = p
	s.coreConnected(id, connected)
	if connected {
		s.EmptySince = nil
		s.Paused = false
		s.LastTime = now
	} else {
		s.checkEmpty(now)
	}
	return true
}

func (s *State) checkEmpty(now int64) {
	for _, p := range s.players {
		if p.connected {
			s.EmptySince = nil
			s.Paused = false
			return
		}
	}
	if s.EmptySince == nil {
		s.EmptySince = &now
	}
}

// RefreshPresence reconciles the roster with live connections and reports expiry.
func (s *State) RefreshPresence(online func(string) bool, now int64) bool {
	for e, p := range s.players {
		was := p.connected
		p.connected = online(e.clientID())
		s.players[e] = p
		if was != p.connected {
			s.coreConnected(e.clientID(), p.connected)
		}
	}
	s.checkEmpty(now)
	return s.EmptySince != nil && now-*s.EmptySince >= RetentionMS
}
