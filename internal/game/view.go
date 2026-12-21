package game

import (
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"strings"
)

func (s *State) exits(room entity) map[string]world.Exit {
	exits := map[string]world.Exit{}
	authored := s.authoredExits(room)
	for dir, e := range s.waysOut(room) {
		// Until the game starts, only exits within the lobby zone, or marked
		// before_start, can be used. An exit into a dock is in its zone.
		if !s.started && !e.BeforeStart && s.zoneOf(authored[dir].To) != s.lobby() {
			continue
		}
		if (e.Requires == "" || s.Flags[e.Requires]) && s.matches(e.Conditions) {
			exits[dir] = e
		}
	}
	return exits
}

// lobby is the zone players gather in before the game starts: the zone of
// the room they appear in.
func (s *State) lobby() string { return s.rooms[entity(s.manifest.StartingRoom)].Zone }

func (s *State) describe(room entity) string {
	lines := []string{s.names[room], s.descriptions[room].Text}
	lines = append(lines, s.additions(room)...)
	dirs := world.Keys(s.exits(room))
	exits := "none"
	if len(dirs) > 0 {
		exits = strings.Join(dirs, ", ")
	}
	return strings.Join(append(lines, "Exits: "+exits+"."), "\n")
}

func (s *State) itemViews(parent entity) []protocol.ItemView {
	items := []protocol.ItemView{}
	for e := range s.at(parent, s.quiet) {
		items = append(items, protocol.ItemView{ID: e.clientID(), Name: s.name(e)})
	}
	if _, inventory := s.players[parent]; inventory {
		for e := range s.at(parent, s.speakers) {
			items = append(items, protocol.ItemView{ID: e.clientID(), Name: s.names[e]})
		}
	}
	return items
}

// View projects only what this player can see, in join and authored ID order.
func (s *State) View(id string) *protocol.GameView {
	if s.play != nil {
		return s.coreView(id)
	}
	self := playerID(id)
	if _, ok := s.players[self]; !ok {
		return nil
	}
	room := s.parent(self)
	phase := "lobby"
	if s.started {
		phase = "playing"
	}
	if s.ending != "" {
		phase = "finished"
	}
	v := &protocol.GameView{
		World:            s.world,
		AcceptingPlayers: s.JoinError() == nil,
		Code:             s.Code, Phase: phase, Host: s.host.clientID(), ElapsedMS: s.ElapsedMS, Paused: s.Paused,
		Room:  protocol.RoomView{ID: room.clientID(), Description: s.describe(room)},
		Items: s.itemViews(room), Inventory: s.itemViews(self),
	}
	for _, e := range s.party {
		p := s.players[e]
		pv := protocol.PlayerView{ID: e.clientID(), Name: p.name, Connected: p.connected}
		if s.parent(e) == room {
			pv.Room = room.clientID()
		}
		if e == self {
			v.Self = pv
		}
		v.Players = append(v.Players, pv)
	}
	return v
}

// Arrival sends the initial room and optionally announces a new player.
func (s *State) Arrival(id string, announce bool) []Delivery {
	if s.play != nil {
		// The world's systems on joined place and greet the player; what
		// they tell goes out with the next Refresh, as all core output
		// does, so a failed operation can't lose it.
		return nil
	}
	e := playerID(id)
	room := s.parent(e)
	var out []Delivery
	if announce {
		out = append(out, s.Event(s.audience(room, e), "world", "joined", s.players[e].name+" "+s.manifest.JoinText, nil))
	}
	s.see(e, room)
	return append(out, s.Event([]string{id}, "command", "room", s.lookText(e, room), map[string]string{"room": room.clientID()}))
}

func (s *State) audience(room, exclude entity) []string {
	ids := []string{}
	for e := range s.at(room, s.party) {
		if e != exclude {
			ids = append(ids, e.clientID())
		}
	}
	return ids
}

func (s *State) speechRecipients(speaker entity, shout bool) []string {
	room := s.parent(speaker)
	hops := s.manifest.SayHops
	if shout {
		hops = s.manifest.ShoutHops
	}
	rooms := s.audible(room, hops)
	ids := []string{}
	for _, other := range s.party {
		if rooms[s.parent(other)] {
			ids = append(ids, other.clientID())
		}
	}
	return ids
}

// audible follows visible sound links breadth first. Each room is visited
// at most once, even with cycles and several paths to a listener.
func (s *State) audible(room entity, hops int) map[entity]bool {
	heard := map[entity]bool{room: true}
	frontier := []entity{room}
	for hops > 0 && len(frontier) > 0 {
		var next []entity
		for _, from := range frontier {
			for _, x := range s.exits(from) {
				to := entity(x.To)
				if x.Sound && !heard[to] && s.passable(x) {
					heard[to] = true
					next = append(next, to)
				}
			}
		}
		frontier = next
		hops--
	}
	return heard
}
