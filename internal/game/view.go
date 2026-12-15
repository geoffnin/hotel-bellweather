package game

import (
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"strings"
)

func (s *State) exits(room entity) map[string]world.Exit {
	exits := map[string]world.Exit{}
	for dir, e := range s.rooms[room].Exits {
		if (s.started || e.BeforeStart) && (e.Requires == "" || s.Flags[e.Requires]) && s.matches(e.Conditions) {
			exits[dir] = e
		}
	}
	return exits
}

func (s *State) describe(room entity) string {
	r := s.rooms[room]
	lines := []string{r.Name, r.Description}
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
	for e := range s.at(parent, s.itemOrder) {
		items = append(items, protocol.ItemView{ID: e.id, Name: s.items[e].name})
	}
	if _, inventory := s.players[parent]; inventory {
		for e := range s.at(parent, s.npcOrder) {
			items = append(items, protocol.ItemView{ID: e.id, Name: s.npcs[e].name})
		}
	}
	return items
}

// View projects only what this player can see, in seat and authored ID order.
func (s *State) View(id string) *protocol.GameView {
	self := playerID(id)
	if _, ok := s.players[self]; !ok {
		return nil
	}
	room := s.parent(self)
	// Keep protocol v1 phase labels independent of authored room IDs.
	phase := "car"
	if s.started {
		phase = "hotel"
	}
	v := &protocol.GameView{
		AcceptingPlayers: s.seatError() == nil,
		Code:             s.Code, Phase: phase, Host: s.host.id, ElapsedMS: s.ElapsedMS, Paused: s.Paused,
		Room:  protocol.RoomView{ID: room.id, Description: s.describe(room)},
		Items: s.itemViews(room), Inventory: s.itemViews(self),
	}
	for _, e := range s.seatOrder {
		p := s.players[e]
		pv := protocol.PlayerView{ID: e.id, Name: p.name, Seat: p.seat, Connected: p.connected}
		if s.parent(e) == room {
			pv.Room = room.id
		}
		if e == self {
			v.Self = pv
		}
		v.Players = append(v.Players, pv)
	}
	return v
}

// Arrival sends the initial room and optionally announces a new passenger.
func (s *State) Arrival(id string, announce bool) []Delivery {
	e := playerID(id)
	room := s.parent(e)
	var out []Delivery
	if announce {
		out = append(out, s.Event(s.audience(room, e), "world", "joined", s.players[e].name+" "+s.manifest.JoinText, nil))
	}
	s.see(e, room)
	return append(out, s.Event([]string{id}, "command", "room", s.lookText(e, room), map[string]string{"room": room.id}))
}

func (s *State) audience(room, exclude entity) []string {
	ids := []string{}
	for e := range s.at(room, s.seatOrder) {
		if e != exclude {
			ids = append(ids, e.id)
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
	for _, other := range s.seatOrder {
		if rooms[s.parent(other)] {
			ids = append(ids, other.id)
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
				to := roomID(x.To)
				if x.Sound && !heard[to] && s.matches(x.TraverseIf) {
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
