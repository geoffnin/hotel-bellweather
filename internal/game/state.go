// Package game owns the rules of one isolated playthrough, independent of transport and SQL.
package game

import (
	"fmt"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"maps"
	"slices"
	"strings"
)

var Seats = []string{"driver", "front-passenger", "rear-left", "rear-right"}

const ChimeMS int64 = 300_000
const GraceMS int64 = 30_000
const RetentionMS int64 = 86_400_000

type Player struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Seat      string   `json:"seat"`
	Room      string   `json:"room"`
	Visited   []string `json:"visited"`
	Connected bool     `json:"-"`
}
type State struct {
	Code       string            `json:"code"`
	World      string            `json:"world"`
	Host       string            `json:"host"`
	Phase      string            `json:"phase"`
	Players    []Player          `json:"players"`
	Locations  map[string]string `json:"locations"`
	Flags      map[string]bool   `json:"flags"`
	ElapsedMS  int64             `json:"elapsedMs"`
	Chimes     int64             `json:"chimes"`
	LastTime   int64             `json:"lastTime"`
	EmptySince *int64            `json:"emptySince"`
	Paused     bool              `json:"paused"`
}
type Delivery struct {
	Recipients []string
	Message    protocol.Message
}

func New(code string, w *world.World, id, name string, now int64) *State {
	s := &State{Code: code, World: w.Fingerprint, Host: id, Phase: "car", Locations: map[string]string{}, Flags: map[string]bool{}, LastTime: now}
	for id, item := range w.Items {
		s.Locations[id] = item.Room
	}
	_ = s.Add(id, name)
	return s
}
func (s *State) Clone() *State {
	n := *s
	n.Players = slices.Clone(s.Players)
	for i := range n.Players {
		n.Players[i].Visited = slices.Clone(s.Players[i].Visited)
	}
	n.Locations = maps.Clone(s.Locations)
	n.Flags = maps.Clone(s.Flags)
	if s.EmptySince != nil {
		t := *s.EmptySince
		n.EmptySince = &t
	}
	return &n
}
func (s *State) Player(id string) *Player {
	for i := range s.Players {
		if s.Players[i].ID == id {
			return &s.Players[i]
		}
	}
	return nil
}
func (s *State) Add(id, name string) error {
	if s.Phase != "car" {
		return protocol.Fail("DEPARTED", "Only returning players may join after departure.")
	}
	if len(s.Players) >= 4 {
		return protocol.Fail("FULL", "All four seats are reserved.")
	}
	if s.Player(id) != nil {
		return protocol.Fail("ALREADY_JOINED", "You already have a seat.")
	}
	s.Players = append(s.Players, Player{ID: id, Name: name, Seat: Seats[len(s.Players)], Room: "car", Visited: []string{"car"}, Connected: true})
	s.EmptySince = nil
	s.Paused = false
	return nil
}
func (s *State) Audience(room, exclude string) []string {
	ids := []string{}
	for _, p := range s.Players {
		if (room == "" || p.Room == room) && p.ID != exclude {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
func (s *State) Event(ids []string, stream, kind, text string, data any) Delivery {
	return Delivery{ids, protocol.Message{Type: "event", Game: s.Code, Stream: stream, Kind: kind, Text: text, Data: data}}
}
func Exits(w *world.World, s *State, room string) map[string]world.Exit {
	exits := map[string]world.Exit{}
	for dir, e := range w.Rooms[room].Exits {
		if e.Requires == "" || s.Flags[e.Requires] {
			exits[dir] = e
		}
	}
	return exits
}
func Describe(w *world.World, s *State, room string) string {
	r := w.Rooms[room]
	lines := []string{r.Name, r.Description}
	for _, a := range r.Additions {
		if s.Flags[a.When] {
			lines = append(lines, a.Text)
		}
	}
	dirs := world.Keys(Exits(w, s, room))
	exits := "none"
	if len(dirs) > 0 {
		exits = strings.Join(dirs, ", ")
	}
	return strings.Join(append(lines, "Exits: "+exits+"."), "\n")
}
func View(w *world.World, s *State, id string) *protocol.GameView {
	p := s.Player(id)
	if p == nil {
		return nil
	}
	self := protocol.PlayerView{ID: p.ID, Name: p.Name, Seat: p.Seat, Room: p.Room, Connected: p.Connected}
	v := &protocol.GameView{Code: s.Code, Phase: s.Phase, Host: s.Host, ElapsedMS: s.ElapsedMS, Paused: s.Paused, Self: self, Players: []protocol.PlayerView{}, Room: protocol.RoomView{ID: p.Room, Description: Describe(w, s, p.Room)}, Items: []protocol.ItemView{}, Inventory: []protocol.ItemView{}}
	for _, other := range s.Players {
		pv := protocol.PlayerView{ID: other.ID, Name: other.Name, Seat: other.Seat, Connected: other.Connected}
		if other.Room == p.Room {
			pv.Room = other.Room
		}
		v.Players = append(v.Players, pv)
	}
	for _, id := range world.Keys(w.Items) {
		item := protocol.ItemView{ID: id, Name: w.Items[id].Name}
		if s.Locations[id] == p.Room {
			v.Items = append(v.Items, item)
		}
		if s.Locations[id] == "player:"+p.ID {
			v.Inventory = append(v.Inventory, item)
		}
	}
	return v
}
func SpeechRecipients(w *world.World, s *State, p *Player, shout bool) []string {
	rooms := map[string]bool{p.Room: true}
	if shout {
		for _, e := range Exits(w, s, p.Room) {
			if e.Sound {
				rooms[e.To] = true
			}
		}
	}
	ids := []string{}
	for _, other := range s.Players {
		if rooms[other.Room] {
			ids = append(ids, other.ID)
		}
	}
	return ids
}

// ValidateSnapshot prevents malformed or mismatched persisted state from reaching the engine.
func ValidateSnapshot(w *world.World, s *State) error {
	if s.World != w.Fingerprint {
		return fmt.Errorf("saved game %s belongs to different world content; use the original world or a new database", s.Code)
	}
	if s.Code == "" || (s.Phase != "car" && s.Phase != "hotel") || len(s.Players) < 1 || len(s.Players) > 4 || s.Player(s.Host) == nil || s.ElapsedMS < 0 || s.Chimes < 0 || s.Flags == nil || s.Locations == nil {
		return fmt.Errorf("invalid snapshot %s", s.Code)
	}
	seen := map[string]bool{}
	for i, p := range s.Players {
		if p.ID == "" || seen[p.ID] || p.Seat != Seats[i] || w.Rooms[p.Room].Name == "" {
			return fmt.Errorf("invalid snapshot player")
		}
		seen[p.ID] = true
		if s.Phase == "car" && p.Room != "car" || s.Phase == "hotel" && p.Room == "car" {
			return fmt.Errorf("invalid snapshot phase/room")
		}
		for _, room := range p.Visited {
			if w.Rooms[room].Name == "" {
				return fmt.Errorf("invalid visited room")
			}
		}
	}
	for id := range w.Items {
		loc := s.Locations[id]
		if w.Rooms[loc].Name == "" && (!strings.HasPrefix(loc, "player:") || s.Player(strings.TrimPrefix(loc, "player:")) == nil) {
			return fmt.Errorf("invalid item location")
		}
	}
	return nil
}
