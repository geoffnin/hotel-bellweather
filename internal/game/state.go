// Package game owns the entity components, resources and systems for one playthrough.
package game

import (
	"hotel-bellweather/internal/protocol"
	"maps"
	"slices"
)

// ChimeMS is a clock's interval when the world doesn't set one.
const ChimeMS int64 = 300_000
const GraceMS int64 = 30_000
const RetentionMS int64 = 86_400_000

// State combines shared definitions, per-party component stores and singleton
// resources. The session owns the only committed copy of mutable data.
type State struct {
	*Definitions
	players map[entity]player
	// party is the players in the order they joined.
	party     []entity
	locations map[entity]location
	visited   map[entity][]entity
	// sent is the JSON of the last map and room pane each player was sent.
	sent map[entity]map[string]string
	// seen is what each player last saw of each room, so a return visit
	// can say what changed.
	seen map[entity]map[entity]roomMemory

	// The narration while the party waits in the lobby: the last line
	// shown (-1 for none), when the next is due, and the state of the
	// generator that picks lines and gaps, so a game replays the same way.
	waitingLast int
	waitingAt   int64
	rng         uint64
	// The paced opening after start: the next line (-1 when none is under
	// way) and when it is due.
	openingNext int
	openingAt   int64
	// pending are actions' later steps, in the order they are due.
	pending []pending
	// runs are the behaviour runs under way, by owner, and queued the
	// events waiting for a run to end. depth counts nested sends while an
	// operation runs.
	runs   map[entity]*run
	queued map[entity][]envelope
	depth  int
	// asks numbers the asks made, so each answer finds its own.
	asks int
	// draining marks owners whose queue an end is draining right now.
	draining map[entity]bool
	// firing is the time a timer was due while it runs; 0 otherwise.
	firing int64

	// Topic dialogue: the party's rapport with each NPC, how often it has
	// heard each line, and the topics it has heard NPCs mention.
	rapport map[entity]int
	heard   map[lineKey]int
	topics  map[entity]bool

	// What behaviours changed about their entities: the state each machine
	// is in once it has left its first, new names, and the dialogue set
	// each NPC speaks from when not its own.
	machineStates map[entity]string
	// machineChanges counts each machine's changes, so news of a change
	// stops once a newer one has gone out.
	machineChanges map[entity]int
	renamed        map[entity]string
	speaking       map[entity]string

	Code       string
	host       entity
	started    bool
	ending     string // the final report's summary; set once the game ends
	won        bool
	Flags      map[string]bool
	ElapsedMS  int64
	states     map[property]bool
	LastTime   int64
	EmptySince *int64
	Paused     bool
	// play, when set, is the core game this state hands its world to.
	play *corePlay
}

type Delivery struct {
	Recipients []string
	Message    protocol.Message
}

func (d *Definitions) New(code, id, name string, now int64) (*State, error) {
	if d.core != nil {
		return d.newCore(code, id, name, now)
	}
	s := &State{
		Definitions: d, Code: code, host: playerID(id), LastTime: now,
		players: map[entity]player{}, locations: maps.Clone(d.spawn),
		visited: map[entity][]entity{}, sent: map[entity]map[string]string{}, Flags: map[string]bool{}, states: map[property]bool{},
		seen: map[entity]map[entity]roomMemory{}, runs: map[entity]*run{}, queued: map[entity][]envelope{}, openingNext: -1, waitingLast: -1, rng: seed(code),
		rapport: map[entity]int{}, heard: map[lineKey]int{}, topics: map[entity]bool{},
		machineStates: map[entity]string{}, machineChanges: map[entity]int{}, renamed: map[entity]string{}, speaking: map[entity]string{},
	}
	if err := s.Add(id, name); err != nil {
		return nil, err
	}
	s.waitingAt = now + s.waitingGap()
	return s, nil
}

func (s *State) Clone() *State {
	n := *s
	n.players = maps.Clone(s.players)
	n.party = slices.Clone(s.party)
	n.locations = maps.Clone(s.locations)
	n.visited = maps.Clone(s.visited)
	for e, rooms := range n.visited {
		n.visited[e] = slices.Clone(rooms)
	}
	n.sent = maps.Clone(s.sent)
	for e, panes := range n.sent {
		n.sent[e] = maps.Clone(panes)
	}
	n.seen = maps.Clone(s.seen)
	for e, rooms := range n.seen {
		n.seen[e] = maps.Clone(rooms)
	}
	n.pending = slices.Clone(s.pending)
	n.runs = cloneRuns(s.runs)
	n.queued = cloneQueues(s.queued)
	n.draining = nil
	n.Flags = maps.Clone(s.Flags)
	n.rapport = maps.Clone(s.rapport)
	n.heard = maps.Clone(s.heard)
	n.topics = maps.Clone(s.topics)
	n.states = maps.Clone(s.states)
	n.machineStates = maps.Clone(s.machineStates)
	n.machineChanges = maps.Clone(s.machineChanges)
	n.renamed = maps.Clone(s.renamed)
	n.speaking = maps.Clone(s.speaking)
	if s.EmptySince != nil {
		t := *s.EmptySince
		n.EmptySince = &t
	}
	if s.play != nil {
		n.play = s.play.clone()
	}
	return &n
}

// Finished is whether an action has ended the game.
func (s *State) Finished() bool { return s.ending != "" }

// JoinError says why nobody new can join: the game is over, has started
// (and the world doesn't let players join late), or is full.
func (s *State) JoinError() error {
	if s.play != nil {
		return s.coreJoinError()
	}
	if s.ending != "" {
		return protocol.Fail("FINISHED", "This game is over.")
	}
	if s.started && !s.manifest.AllowLateJoin {
		return protocol.Fail("STARTED", "This game has already started. Only its players can rejoin.")
	}
	if len(s.party) >= s.manifest.MaxPlayers {
		return protocol.Fail("FULL", "This game is full.")
	}
	return nil
}

func (s *State) Add(id, name string) error {
	if s.play != nil {
		return s.coreAdd(id, name)
	}
	if err := s.JoinError(); err != nil {
		return err
	}
	e := playerID(id)
	if _, ok := s.players[e]; ok {
		return protocol.Fail("ALREADY_JOINED", "You are already in this game.")
	}
	s.players[e] = player{name, true}
	// A late joiner arrives where the opening left everyone else.
	room := s.manifest.StartingRoom
	if s.started && s.openingNext < 0 && s.manifest.Entry != "" {
		room = s.manifest.Entry
	}
	if err := s.move(e, entity(room)); err != nil {
		delete(s.players, e)
		return err
	}
	s.party = append(s.party, e)
	s.EmptySince = nil
	s.Paused = false
	return nil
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
	if s.play != nil {
		s.coreConnected(id, connected)
	}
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
		if s.play != nil && was != p.connected {
			s.coreConnected(e.clientID(), p.connected)
		}
	}
	s.checkEmpty(now)
	return s.EmptySince != nil && now-*s.EmptySince >= RetentionMS
}
