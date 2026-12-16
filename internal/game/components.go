package game

import (
	"cmp"
	"fmt"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"iter"
	"slices"
)

// Authored IDs are unique across the world. The namespace keeps player
// identities separate and selects the runtime store for a reference.
type entity struct {
	namespace, id string
}

func roomID(id string) entity   { return entity{"room", id} }
func playerID(id string) entity { return entity{"player", id} }
func itemID(id string) entity   { return entity{"item", id} }
func exitID(id string) entity   { return entity{"exit", id} }
func npcID(id string) entity    { return entity{"npc", id} }
func dockID(id string) entity   { return entity{"dock", id} }

type location struct{ parent entity }
type player struct {
	name      string
	connected bool
}
type item struct {
	name, description string
	// additions follow the description while their conditions hold.
	additions []world.Addition
	// scenery is part of its room: it can be looked at but isn't listed.
	scenery bool
}

// Keep the original NPC spawn room out of runtime dialogue queries.
type dialogue interface {
	Hello() (string, []string)
	Respond(string, map[string]bool) world.Turn
}
type npc struct {
	publicReplies     bool
	name, description string
	dialogue
}

// Definitions holds the immutable components shared by all parties playing
// this world. Only the spawn locations are copied into each new game. An
// entity with no spawn location starts offstage: it has no Location until
// something moves it.
type Definitions struct {
	world    protocol.WorldInfo
	manifest world.Manifest
	// Authored references resolve once to the same identity used by each store.
	authored   map[string]entity
	containers map[entity]bool
	doors      map[entity]world.Door
	clocks     map[entity]world.Clock
	clockOrder []entity
	verbs      map[string]bool
	rooms      map[entity]world.Room
	docks      map[entity]world.Dock
	// moving lists the rooms that dock, in id order.
	moving    []entity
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
	// playerDescription is what others see when they look at a player,
	// with {name} for their name.
	playerDescription string
	// naming holds items' and NPCs' aliases and introductions.
	naming map[entity]world.Naming
	// workflows are entities' authored behaviour.
	workflows map[entity]world.Workflow
	// find works out a workflow's query.
	find func(query world.Query, args map[string]string) []string
}

// World names the world these definitions come from.
func (d *Definitions) World() protocol.WorldInfo { return d.world }

// Compile translates validated authoring data once, before admission starts.
func Compile(w *world.World) *Definitions {
	d := &Definitions{
		authored: map[string]entity{}, containers: map[entity]bool{},
		doors: map[entity]world.Door{}, clocks: map[entity]world.Clock{}, verbs: map[string]bool{},
		world: protocol.WorldInfo{ID: w.ID, Name: w.Name}, manifest: w.Manifest, rooms: map[entity]world.Room{}, docks: map[entity]world.Dock{}, items: map[entity]item{},
		portable: map[entity]bool{}, actions: map[entity]map[string]world.Action{},
		npcs: map[entity]npc{}, spawn: map[entity]location{},
		zones: w.Zones, floors: w.Floors, zoneFloors: map[string][]string{},
		playerDescription: w.PlayerDescription, naming: map[entity]world.Naming{},
		workflows: map[entity]world.Workflow{}, find: w.Find,
	}
	if d.manifest.StartText == "" {
		d.manifest.StartText = "The game begins."
	}
	if d.manifest.JoinText == "" {
		d.manifest.JoinText = "joins the game."
	}
	for id, door := range w.Doors {
		d.authored[id] = exitID(id)
		d.doors[exitID(id)] = door
	}
	for _, id := range world.Keys(w.Docks) {
		d.authored[id] = dockID(id)
		d.docks[dockID(id)] = w.Docks[id]
		d.plotted = true
	}
	for _, id := range world.Keys(w.Rooms) {
		r := w.Rooms[id]
		d.authored[id] = roomID(id)
		d.rooms[roomID(id)] = r
		d.plotted = d.plotted || r.Plot != nil
		if r.Dock != "" {
			d.moving = append(d.moving, roomID(id))
			d.spawn[roomID(id)] = location{dockID(r.Dock)}
		}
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
		d.authored[id] = e
		d.items[e] = item{name: def.Name, description: def.Description, additions: def.Additions, scenery: def.Scenery}
		d.naming[e] = def.Naming
		d.itemOrder = append(d.itemOrder, e)
		if def.Takeable {
			d.portable[e] = true
		}
	}
	for _, id := range world.Keys(w.NPCs) {
		def := w.NPCs[id]
		e := npcID(id)
		d.npcOrder = append(d.npcOrder, e)
		d.authored[id] = e
		d.npcs[e] = npc{publicReplies: def.PublicReplies, name: def.Name, description: def.Description, dialogue: def}
		d.naming[e] = def.Naming
		if def.Takeable {
			d.portable[e] = true
		}
	}
	for id := range w.Containers {
		d.containers[d.authored[id]] = true
	}
	for id, item := range w.Items {
		if item.Parent != "" {
			d.spawn[itemID(id)] = location{d.parentID(item.Parent)}
		}
	}
	for id, npc := range w.NPCs {
		if npc.Parent != "" {
			d.spawn[npcID(id)] = location{d.parentID(npc.Parent)}
		}
	}
	for id, actions := range w.Actions {
		d.actions[d.authored[id]] = actions
		for verb := range actions {
			d.verbs[verb] = true
		}
	}
	for id, wf := range w.Workflows {
		d.workflows[d.authored[id]] = wf
	}
	for _, id := range world.Keys(w.Clocks) {
		e := d.authored[id]
		clock := w.Clocks[id]
		if clock.IntervalMS == 0 {
			clock.IntervalMS = ChimeMS
		}
		d.clocks[e] = clock
		d.clockOrder = append(d.clockOrder, e)
	}
	return d
}

// A starting parent can only be a room or an authored container.
func (d *Definitions) parentID(id string) entity {
	if _, ok := d.rooms[roomID(id)]; ok {
		return roomID(id)
	}
	return d.authored[id]
}

// Rooms are roots, apart from moving rooms, which sit in docks, one to a
// dock. Only portable entities can occupy inventories or containers.
func (s *State) move(e, parent entity) error {
	if _, dock := s.docks[parent]; dock {
		if r, ok := s.rooms[e]; !ok || r.Dock == "" {
			return fmt.Errorf("only a moving room can dock, not %v", e)
		}
		if other := s.docked(parent); other != (entity{}) && other != e {
			return fmt.Errorf("dock %v is taken by %v", parent, other)
		}
		s.locations[e] = location{parent}
		return nil
	}
	_, isPlayer := s.players[e]
	_, isNPC := s.npcs[e]
	_, isItem := s.items[e]
	_, room := s.rooms[parent]
	_, inventory := s.players[parent]
	canOccupyRoom := room && (isPlayer || isNPC || isItem)
	canBeCarried := (inventory || s.containers[parent]) && s.portable[e]
	if !canOccupyRoom && !canBeCarried {
		return fmt.Errorf("invalid location for %v in %v", e, parent)
	}
	for ancestor := parent; ancestor != (entity{}); ancestor = s.parent(ancestor) {
		if ancestor == e {
			return fmt.Errorf("cannot put %v inside itself", e)
		}
	}
	if old := s.parent(e); isPlayer && old != parent && s.rooms[old].ForgetOnExit {
		delete(s.seen[e], old)
		s.visited[e] = slices.DeleteFunc(s.visited[e], func(room entity) bool { return room == old })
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
