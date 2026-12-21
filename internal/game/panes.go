package game

import (
	"cmp"
	"encoding/json"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"slices"
)

// mapOf is the map a room is drawn on: its floor, or its zone when the zone
// has no floors.
func (s *State) mapOf(room entity) string { return s.place(room).mapID }

// MapPane is what the player knows of the map they are on. The map is only a
// drawing: exits go wherever the author says, and an exit between rooms that
// aren't side by side is drawn as a dotted line. Only visible exits count, so
// a hidden exit, and a room only it leads to, never reach the client.
func (s *State) MapPane(id string) *protocol.MapPane {
	self := playerID(id)
	here := s.parent(self)
	if !s.plotted || s.names[here] == "" {
		return nil
	}
	current := s.mapOf(here)
	visited := s.visited[self]
	pane := &protocol.MapPane{Type: "map", Map: current, Here: here.clientID(), Nodes: map[string]protocol.MapNode{}, Edges: [][]string{}}
	r := s.place(here)
	pane.Floor = s.names[entity(r.zone)]
	if f, ok := s.floors[r.floor]; ok {
		pane.Floor = f.Name
	}
	pane.Zone = &protocol.MapZone{ID: r.zone, Name: s.names[entity(r.zone)]}
	for _, f := range s.zoneFloors[r.zone] {
		state := "known"
		if f == r.floor {
			state = "here"
		} else if slices.ContainsFunc(visited, func(v entity) bool { return s.place(v).floor == f }) {
			state = "visited"
		}
		pane.Zone.Floors = append(pane.Zone.Floors, protocol.MapFloor{ID: f, Map: f, Name: s.floors[f].Name, Label: s.floors[f].Label, State: state})
	}
	onMap := func(room entity) bool { return s.place(room).plot != nil && s.mapOf(room) == current }
	node := func(room entity) protocol.MapNode {
		p := s.place(room).plot
		n, ok := pane.Nodes[room.clientID()]
		if !ok {
			n = protocol.MapNode{At: [2]int{p.X, p.Y}, State: "remembered"}
		}
		if slices.Contains(visited, room) {
			n.State, n.Name, n.Fill, n.Icon, n.IconColor = "visited", s.names[room], p.Fill, p.Icons, p.IconColor
		}
		return n
	}
	edges := map[[2]string]string{}
	for _, v := range visited {
		if !onMap(v) {
			continue
		}
		pane.Nodes[v.clientID()] = node(v)
		exits := s.exits(v)
		for _, dir := range world.Keys(exits) {
			if exits[dir].To == "" {
				continue // an empty dock: nothing behind the door to draw
			}
			to := entity(exits[dir].To)
			locked := !s.matches(exits[dir].TraverseIf)
			if !onMap(to) {
				n := pane.Nodes[v.clientID()]
				n.Links = append(n.Links, protocol.MapLink{Kind: s.linkKind(v, to, dir), Side: sides[dir],
					Seen: slices.Contains(visited, to), Locked: locked})
				pane.Nodes[v.clientID()] = n
				continue
			}
			pane.Nodes[to.clientID()] = node(to)
			a, b := min(v.clientID(), to.clientID()), max(v.clientID(), to.clientID())
			kind := ""
			switch {
			case !adjacent(s.place(v).plot, s.place(to).plot):
				kind = "named"
			case locked:
				kind = "locked"
			case !slices.Contains(visited, to):
				kind = "fade"
			}
			if old, seen := edges[[2]string{a, b}]; !seen || old == "fade" || kind == "locked" {
				edges[[2]string{a, b}] = kind
			}
		}
	}
	keys := make([][2]string, 0, len(edges))
	for k := range edges {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(x, y [2]string) int { return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1])) })
	for _, k := range keys {
		e := []string{k[0], k[1]}
		if edges[k] != "" {
			e = append(e, edges[k])
		}
		pane.Edges = append(pane.Edges, e)
	}
	return pane
}

// sides are where a compass exit leaves its room on the map.
var sides = map[string]string{"north": "n", "east": "e", "south": "s", "west": "w"}

// linkKind is how a way off the map is marked. Stairs are walked in a compass
// direction, so whether a way goes up or down comes from the floors: a floor
// with a lower order is higher up.
func (s *State) linkKind(from, to entity, dir string) string {
	a, b := s.place(from), s.place(to)
	if fa, ok := s.floors[a.floor]; ok && a.zone == b.zone {
		if fb, ok := s.floors[b.floor]; ok && fa.Order != fb.Order {
			if fb.Order < fa.Order {
				return "up"
			}
			return "down"
		}
	}
	if dir == "up" || dir == "down" {
		return dir
	}
	return "named"
}

func adjacent(a, b *world.Plot) bool {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx*dx+dy*dy == 1
}

// RoomPane lists the player's room: its visible exits, who and what is there,
// and where the rest of the party is when they share the room.
func (s *State) RoomPane(id string) *protocol.RoomPane {
	self := playerID(id)
	here := s.parent(self)
	if _, ok := s.rooms[here]; !ok {
		return nil
	}
	pane := &protocol.RoomPane{Type: "room", Name: s.names[here], Exits: []protocol.RoomExit{}, People: []protocol.RoomThing{}, Things: []protocol.RoomThing{}, Party: []protocol.RoomMate{}}
	exits := s.exits(here)
	for _, dir := range world.Keys(exits) {
		e := protocol.RoomExit{Dir: dir}
		if to := entity(exits[dir].To); slices.Contains(s.visited[self], to) {
			e.To = s.names[to]
		}
		pane.Exits = append(pane.Exits, e)
	}
	for e := range s.at(here, s.party) {
		if e != self {
			pane.People = append(pane.People, protocol.RoomThing{Name: s.players[e].name})
		}
	}
	for e := range s.at(here, s.speakers) {
		pane.People = append(pane.People, protocol.RoomThing{Name: capitalize(s.name(e))})
	}
	for _, e := range s.loose(here) {
		pane.Things = append(pane.Things, protocol.RoomThing{Name: s.name(e), Usable: len(s.actions[e]) > 0})
	}
	for _, e := range s.party {
		p := s.players[e]
		mate := protocol.RoomMate{Name: p.name, Online: p.connected, Self: e == self}
		if s.parent(e) == here {
			mate.Where = s.names[here]
		}
		pane.Party = append(pane.Party, mate)
	}
	return pane
}

// Refresh returns the map, room and vocab panes that changed since each
// connected player was last sent them. The session calls it after every change it publishes.
func (s *State) Refresh() []Delivery {
	if s.play != nil {
		return s.coreRefresh()
	}
	var out []Delivery
	for _, e := range s.party {
		if !s.players[e].connected {
			// Nobody to send them to. A player who comes back is sent every
			// pane again (Forget), so skipping them loses nothing.
			continue
		}
		panes := map[string]any{}
		if p := s.MapPane(e.clientID()); p != nil {
			panes["map"] = p
		}
		if p := s.RoomPane(e.clientID()); p != nil {
			panes["room"] = p
		}
		if p := s.VocabPane(e.clientID()); p != nil {
			panes["vocab"] = p
		}
		if s.ending != "" {
			panes["report"] = map[string]any{
				"type": "report", "world": s.manifest.Name, "won": s.won,
				"summary": s.ending, "elapsed_ms": s.ElapsedMS, "party_size": len(s.party),
				"rooms": len(s.visited[e]), "carried": len(s.itemViews(e)),
			}
		}
		for _, kind := range []string{"map", "room", "vocab", "report"} {
			pane, ok := panes[kind]
			if !ok {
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

// Forget makes the next Refresh send the player every pane again, as for a
// new connection.
func (s *State) Forget(id string) { delete(s.sent, playerID(id)) }
