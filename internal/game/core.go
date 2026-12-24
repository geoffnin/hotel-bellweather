package game

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"hotel-bellweather/components"
	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/protocol"
)

// Worlds written for the new engine core (internal/core) play through the
// same sessions and admission as the old engine's: a State whose play is
// set hands the world to a core.Game and keeps only the roster, the clock
// and the panes it last sent. The old engine's fields stay empty.
//
// This is a stopgap until the server switches to the core outright, after
// the hotel and the King's Road are ported. All it does with a running
// game is pass in commands, session signals and the clock, and copy out
// the pane components on each player's entity: the streams' new lines,
// and the room, map and vocab views the kernel draws.

// corePlay is a running core game. A State's clones share the game
// itself: a script paused in a wait can't be copied. Instead the session
// journals each operation (begin, then settle), and a failed one's
// changes are undone.
type corePlay struct {
	game *core.Game
	// entity maps a client's id to their player entity, and client back.
	entity map[string]core.Entity
	client map[core.Entity]string
}

func (p *corePlay) clone() *corePlay {
	return &corePlay{game: p.game, entity: maps.Clone(p.entity), client: maps.Clone(p.client)}
}

// begin starts journaling an operation's changes to a core game.
func (s *State) begin() {
	if s.play != nil {
		s.play.game.Begin()
	}
}

// settle keeps an operation's changes to a core game, or undoes them.
func (s *State) settle(ok bool) {
	if s.play == nil {
		return
	}
	if ok {
		s.play.game.Commit()
	} else {
		s.play.game.Rollback()
	}
}

// IsCoreWorld reports whether dir holds a world for the new engine core.
func IsCoreWorld(dir string) bool { return core.IsWorld(dir) }

// CompileCore loads and checks a core world, with the standard component
// packages built into the server.
func CompileCore(dir string) (*Definitions, []string, error) {
	w, warnings, err := core.Compile(components.Std(), os.DirFS(dir))
	if err != nil {
		return nil, nil, err
	}
	g, err := w.New(slog.New(slog.DiscardHandler))
	if err != nil {
		return nil, nil, err
	}
	world := g.WorldEntity()
	name := g.Name(world)
	if name == world {
		name = filepath.Base(dir)
	}
	d := &Definitions{core: w, world: protocol.WorldInfo{ID: filepath.Base(dir), Name: name}}
	if n, ok := g.Get(world, "World", "max_players").(int64); ok {
		d.manifest.MaxPlayers = int(n)
	}
	return d, warnings, nil
}

func (d *Definitions) newCore(code, id, name string, now int64) (*State, error) {
	g, err := d.core.New(slog.Default())
	if err != nil {
		return nil, err
	}
	s := &State{
		Definitions: d, Code: code, host: playerID(id), LastTime: now, started: true,
		players: map[entity]player{}, sent: map[entity]map[string]string{}, Flags: map[string]bool{},
		play: &corePlay{game: g, entity: map[string]core.Entity{}, client: map[core.Entity]string{}},
	}
	// A world with a lobby waits for its host to type start.
	if corePhase(g) != "lobby" {
		g.Start("")
	}
	g.Out()
	if err := s.Add(id, name); err != nil {
		return nil, err
	}
	return s, nil
}

// corePhase is the World's phase as the client names it: lobby, playing
// or finished.
func corePhase(g *core.Game) string {
	p, _ := g.Get(g.WorldEntity(), "World", "phase").(string)
	if p == "" {
		return "playing"
	}
	return strings.ToLower(p)
}

// coreElapsed is how long the game has been played: none in the lobby.
func (s *State) coreElapsed() int64 {
	g := s.play.game
	if corePhase(g) == "lobby" {
		return 0
	}
	started, _ := g.Get(g.WorldEntity(), "World", "started_ms").(int64)
	return max(0, s.ElapsedMS-started)
}

func (s *State) coreJoinError() error {
	g := s.play.game
	if corePhase(g) == "finished" {
		return protocol.Fail("FINISHED", "This game is over.")
	}
	if g.Get(g.WorldEntity(), "World", "closed") == true {
		return protocol.Fail("STARTED", "This game has already started. Only its players can rejoin.")
	}
	if s.manifest.MaxPlayers > 0 && len(s.party) >= s.manifest.MaxPlayers {
		return protocol.Fail("FULL", "This game is full.")
	}
	return nil
}

func (s *State) coreAdd(id, name string) error {
	if err := s.coreJoinError(); err != nil {
		return err
	}
	e := playerID(id)
	if _, ok := s.players[e]; ok {
		return protocol.Fail("ALREADY_JOINED", "You are already in this game.")
	}
	s.players[e] = player{name, true}
	s.party = append(s.party, e)
	s.EmptySince = nil
	s.Paused = false
	p := s.play.game.Join(name)
	s.play.entity[id], s.play.client[p] = p, id
	return nil
}

// flush sends each player the lines their CommandStream and WorldStream
// gathered since the last flush, which empties them.
func (s *State) flush() []Delivery {
	var out []Delivery
	for _, e := range s.party {
		id := e.clientID()
		for _, l := range s.play.game.Lines(s.play.entity[id]) {
			style := l.Style
			if style == "" {
				style = map[string]string{"command": "result", "world": "observe"}[l.Stream]
			}
			m := protocol.Message{Type: "event", Game: s.Code, Stream: l.Stream, Kind: "core", Text: l.Text, Style: style}
			for _, r := range l.Runs {
				m.Runs = append(m.Runs, protocol.Run{Text: r.Text, Style: r.Style})
			}
			out = append(out, Delivery{[]string{id}, m})
		}
	}
	return out
}

func (s *State) coreApply(id, input string) ([]Delivery, error) {
	p, ok := s.play.entity[id]
	if !ok {
		return nil, protocol.Fail("NOT_IN_GAME", "Join a game first.")
	}
	g := s.play.game
	verb := strings.ToLower(strings.Join(strings.Fields(input), " "))
	if first, _, _ := strings.Cut(verb, " "); first != "" {
		verb = first
	}
	switch {
	case verb == "help":
		runs := g.Help()
		var b strings.Builder
		for _, r := range runs {
			b.WriteString(r.Text)
		}
		d := s.Event([]string{id}, "command", "help", b.String(), nil)
		d.Message.Runs = runs
		return []Delivery{d}, nil
	case verb == "start":
		// The host starts a game that waits in its lobby; the world's
		// systems on started play out its opening.
		if corePhase(g) != "lobby" {
			return nil, protocol.Fail("ALREADY_STARTED", "The game has already started.")
		}
		if playerID(id) != s.host {
			return nil, protocol.Fail("HOST_ONLY", "Only the host can start the game.")
		}
		g.Start(p)
		return nil, nil
	case corePhase(g) == "finished" && !afterEnd[verb]:
		// After the end the party can still look around and talk it
		// over, but nothing in the world changes.
		return nil, protocol.Fail("FINISHED", "This game is over. Type leave to go back to the lobby.")
	}
	// What the command told stays in the game until Refresh, which the
	// session calls only once the whole operation has succeeded.
	s.play.game.Command(p, input)
	return nil, nil
}

// coreAdvance runs the game's due timers. What they tell stays in the
// players' streams until Refresh, which the session calls only once an
// operation has succeeded. The session advances before it begins an
// operation's journal, so the timers' changes stay even if the operation
// fails, and their lines go out with the next one that succeeds.
// afterEnd are the commands a finished game still takes: they change
// nothing.
var afterEnd = map[string]bool{"look": true, "examine": true, "x": true, "l": true, "inventory": true, "i": true, "inv": true, "say": true, "shout": true, "yell": true}

func (s *State) coreAdvance(now int64) ([]Delivery, bool) {
	now = max(now, s.LastTime)
	// A finished game's clock stops, so the report's time stays put.
	if !s.Paused && corePhase(s.play.game) != "finished" {
		end := now
		if s.EmptySince != nil {
			// An empty game stops counting at the grace deadline, as the
			// old engine's does.
			end = min(end, *s.EmptySince+GraceMS)
		}
		s.ElapsedMS += max(0, end-s.LastTime)
	}
	s.LastTime = now
	changed := false
	if s.EmptySince != nil && now >= *s.EmptySince+GraceMS && !s.Paused {
		s.Paused = true
		changed = true
	}
	// The game's clock is the time it has been played, so a paused game's
	// timers wait too.
	s.play.game.Advance(s.ElapsedMS)
	return nil, changed
}

func (s *State) coreConnected(id string, connected bool) {
	if p, ok := s.play.entity[id]; ok {
		s.play.game.SetConnected(p, connected)
	}
}

func (s *State) coreView(id string) *protocol.GameView {
	self := playerID(id)
	p, ok := s.play.entity[id]
	if _, seated := s.players[self]; !ok || !seated {
		return nil
	}
	g := s.play.game
	room := g.RoomOf(p)
	desc, _ := g.Get(room, "Description", "text").(string)
	v := &protocol.GameView{
		World: s.world, AcceptingPlayers: s.coreJoinError() == nil, Code: s.Code, Phase: corePhase(g),
		Host: s.host.clientID(), ElapsedMS: s.coreElapsed(), Paused: s.Paused,
		Room:  protocol.RoomView{ID: room, Description: desc},
		Items: []protocol.ItemView{}, Inventory: []protocol.ItemView{},
	}
	for _, e := range g.Contents(room) {
		if g.Has(e, "Portable") && !g.Has(e, "Hidden") {
			v.Items = append(v.Items, protocol.ItemView{ID: e, Name: g.Name(e)})
		}
	}
	for _, e := range g.Contents(p) {
		if !g.Has(e, "Hidden") {
			v.Inventory = append(v.Inventory, protocol.ItemView{ID: e, Name: g.Name(e)})
		}
	}
	for _, e := range s.party {
		pv := protocol.PlayerView{ID: e.clientID(), Name: s.players[e].name, Connected: s.players[e].connected}
		if g.RoomOf(s.play.entity[e.clientID()]) == room {
			pv.Room = room
		}
		if e == self {
			v.Self = pv
		}
		v.Players = append(v.Players, pv)
	}
	return v
}

func (s *State) coreNotice(id string, created, sharing bool) string {
	world := s.world.Name
	if corePhase(s.play.game) == "lobby" {
		who := "The host types start to begin."
		if playerID(id) == s.host {
			who = "Type start when everyone's in."
		}
		switch {
		case created && sharing:
			return fmt.Sprintf("You're waiting to begin %s. Type share to get a code friends can join with over the internet, before you start: nobody new can join once the game is under way. %s", world, who)
		case created:
			return fmt.Sprintf("You're waiting to begin %s. Game code %s: share it so friends can join. %s", world, s.Code, who)
		}
		return fmt.Sprintf("You joined %s. %s", world, who)
	}
	switch {
	case created && sharing:
		return fmt.Sprintf("You're playing %s. Type share to get a code friends can join with over the internet, any time. Type help for what you can do.", world)
	case created:
		return fmt.Sprintf("You're playing %s. Game code %s: share it so friends can join, any time. Type help for what you can do.", world, s.Code)
	}
	return fmt.Sprintf("You joined %s. Type help for what you can do.", world)
}

// clearPane empties a pane on the client, as the client does itself when
// it leaves a game.
var clearPane = map[string]any{
	"map":   map[string]any{"type": "map", "nodes": map[string]any{}, "edges": []any{}},
	"room":  map[string]any{"type": "room"},
	"vocab": map[string]any{"type": "vocab", "targets": map[string]any{}},
}

// coreRefresh sends what the game told since the last flush, then the
// room, map and vocab panes that changed for each connected player.
func (s *State) coreRefresh() []Delivery {
	out := s.flush()
	g := s.play.game
	for _, e := range s.party {
		if !s.players[e].connected {
			continue
		}
		p := s.play.entity[e.clientID()]
		panes := map[string]any{}
		if pane := g.MapPane(p); pane != nil {
			panes["map"] = pane
		}
		if pane := g.RoomPane(p); pane != nil {
			panes["room"] = pane
		}
		if pane := g.VocabPane(p); pane != nil {
			panes["vocab"] = pane
		}
		if corePhase(g) == "finished" {
			world := g.WorldEntity()
			ending, _ := g.Get(world, "World", "ending").(string)
			visited, _ := g.Get(p, "MapView", "visited").([]any)
			panes["report"] = map[string]any{
				"type": "report", "world": s.world.Name, "won": g.Get(world, "World", "won") == true,
				"summary": ending, "elapsed_ms": s.coreElapsed(), "party_size": len(s.party),
				"rooms": len(visited), "carried": len(g.Contents(p)),
			}
		}
		for _, kind := range []string{"map", "room", "vocab", "report"} {
			pane, ok := panes[kind]
			if !ok {
				// A view that was sent and is gone now, such as when a
				// system detaches RoomView, is cleared on the client.
				if s.sent[e][kind] != "" {
					delete(s.sent[e], kind)
					if clearPane[kind] == nil {
						continue
					}
					out = append(out, Delivery{[]string{e.clientID()}, protocol.Message{Type: kind, Game: s.Code, Pane: clearPane[kind]}})
				}
				continue
			}
			raw, err := json.Marshal(pane)
			if err != nil || string(raw) == s.sent[e][kind] {
				continue
			}
			if s.sent[e] == nil {
				s.sent[e] = map[string]string{}
			}
			s.sent[e][kind] = string(raw)
			out = append(out, Delivery{[]string{e.clientID()}, protocol.Message{Type: kind, Game: s.Code, Pane: pane}})
		}
	}
	return out
}
