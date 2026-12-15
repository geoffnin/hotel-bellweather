package game

import (
	"cmp"
	"fmt"
	"hotel-bellweather/internal/world"
	"iter"
	"slices"
)

// IDs are local to a playthrough. Authored IDs are unique only within their
// source namespace. Systems select entities by component membership.
type entity struct {
	namespace, id string
}

func roomID(id string) entity   { return entity{"room", id} }
func playerID(id string) entity { return entity{"player", id} }
func itemID(id string) entity   { return entity{"item", id} }
func npcID(id string) entity    { return entity{"npc", id} }

type location struct{ parent entity }
type player struct {
	name, seat string
	connected  bool
}
type item struct {
	name, description string
	// scenery is part of its room: it can be looked at but isn't listed.
	scenery bool
}

// Keep the original NPC spawn room out of runtime dialogue queries.
type dialogue interface {
	Hello() (string, []string)
	Respond(string, map[string]bool) world.Turn
}
type npc struct {
	name, description string
	dialogue
}

// Definitions holds the immutable components shared by all parties playing
// this world. Only the spawn locations are copied into each new game. An
// entity with no spawn location starts offstage: it has no Location until
// something moves it.
type Definitions struct {
	manifest  world.Manifest
	rooms     map[entity]world.Room
	items     map[entity]item
	portable  map[entity]bool
	actions   map[entity]map[string]world.Action
	npcs      map[entity]npc
	itemOrder []entity
	npcOrder  []entity
	spawn     map[entity]location
	// Map data: zone names, floors, each zone's floors in order, and whether
	// any room is plotted (if none is, the server sends no map at all).
	zones      map[string]string
	floors     map[string]world.Floor
	zoneFloors map[string][]string
	plotted    bool
}

// Compile translates validated authoring data once, before admission starts.
func Compile(w *world.World) *Definitions {
	d := &Definitions{
		manifest: w.Manifest, rooms: map[entity]world.Room{}, items: map[entity]item{},
		portable: map[entity]bool{}, actions: map[entity]map[string]world.Action{},
		npcs: map[entity]npc{}, spawn: map[entity]location{},
		zones: w.Zones, floors: w.Floors, zoneFloors: map[string][]string{},
	}
	for id, r := range w.Rooms {
		d.rooms[roomID(id)] = r
		d.plotted = d.plotted || r.Plot != nil
	}
	for _, id := range world.Keys(w.Floors) {
		f := w.Floors[id]
		d.zoneFloors[f.Zone] = append(d.zoneFloors[f.Zone], id)
	}
	for _, floors := range d.zoneFloors {
		slices.SortStableFunc(floors, func(a, b string) int { return cmp.Compare(w.Floors[a].Order, w.Floors[b].Order) })
	}
	for _, id := range world.Keys(w.Items) {
		e, def := itemID(id), w.Items[id]
		d.items[e] = item{def.Name, def.Description, def.Scenery}
		d.itemOrder = append(d.itemOrder, e)
		if def.Takeable {
			d.portable[e] = true
		}
		if len(def.Actions) > 0 {
			d.actions[e] = def.Actions
		}
		if def.Room != "" {
			d.spawn[e] = location{roomID(def.Room)}
		}
	}
	for _, id := range world.Keys(w.NPCs) {
		def := w.NPCs[id]
		e := npcID(id)
		d.npcOrder = append(d.npcOrder, e)
		d.npcs[e] = npc{def.Name, def.Description, def}
		if def.Room != "" {
			d.spawn[e] = location{roomID(def.Room)}
		}
	}
	return d
}

// move is the only runtime writer of Location. Rooms are roots. Players
// and NPCs can occupy rooms, and portable items can also occupy inventories.
// These edges cannot form a cycle. Exit links are independent of containment.
func (s *State) move(e, parent entity) error {
	_, isPlayer := s.players[e]
	_, isNPC := s.npcs[e]
	_, isItem := s.items[e]
	_, room := s.rooms[parent]
	_, inventory := s.players[parent]
	canOccupyRoom := room && (isPlayer || isNPC || isItem)
	canBeCarried := inventory && s.portable[e]
	if !canOccupyRoom && !canBeCarried {
		return fmt.Errorf("invalid location for %v in %v", e, parent)
	}
	s.locations[e] = location{parent}
	if isPlayer && !slices.Contains(s.visited[e], parent) {
		s.visited[e] = append(s.visited[e], parent)
	}
	return nil
}

func (s *State) parent(e entity) entity { return s.locations[e].parent }

// at joins an ordered component query with Location. Direct children only:
// a carried item stays private when its owner changes rooms.
func (s *State) at(parent entity, candidates []entity) iter.Seq[entity] {
	return func(yield func(entity) bool) {
		for _, e := range candidates {
			if loc, ok := s.locations[e]; ok && loc.parent == parent && !yield(e) {
				return
			}
		}
	}
}
