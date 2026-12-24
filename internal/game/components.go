package game

import (
	"cmp"
	"fmt"
	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"iter"
	"slices"
	"strings"
)

// An entity is its id. Authored ids are unique across the world; what an
// entity is follows from the components stored for it. Players aren't
// authored, so their ids carry a prefix no authored id can have.
type entity string

const playerPrefix = "player:"

func playerID(id string) entity { return entity(playerPrefix + id) }

// clientID is the id clients know the entity by: a player's id without its
// prefix. It loses the prefix, so use it only where ids leave the engine
// (protocol messages, typed commands); inside the engine the entity itself is
// the id.
func (e entity) clientID() string { return strings.TrimPrefix(string(e), playerPrefix) }

type location struct{ parent entity }
type player struct {
	name      string
	connected bool
}

// dialogue is what the speech component answers with.
type dialogue interface {
	Hello() (string, []string)
	Respond(string, map[string]bool) world.Turn
}
type speech struct {
	publicReplies bool
	dialogue
}

// Definitions holds the immutable components shared by all parties playing
// this world. Only the spawn locations are copied into each new game. An
// entity with no spawn location starts offstage: it has no Location until
// something moves it.
type Definitions struct {
	// core, when set, is a world for the new engine core; the rest is
	// left empty but for world and manifest.MaxPlayers.
	core     *core.World
	world    protocol.WorldInfo
	manifest world.Manifest
	// Authored references resolve once to the same identity used by each store.
	authored map[string]entity
	// names and descriptions are every named or described entity's.
	names        map[entity]string
	descriptions map[entity]world.Description
	containers   map[entity]bool
	// doors are the entities with the exit component.
	doors      map[entity]bool
	clocks     map[entity]world.Clock
	clockOrder []entity
	verbs      map[string]bool
	rooms      map[entity]world.Room
	docks      map[entity]world.Dock
	// moving lists the rooms that dock, in id order.
	moving   []entity
	plots    map[entity]*world.Plot
	portable map[entity]bool
	// scenery is part of its room: it can be looked at but isn't listed.
	scenery map[entity]bool
	actions map[entity]map[string]world.Action
	speech  map[entity]speech
	// things are the entities that aren't part of the world's layout, in
	// id order: quiet ones and ones with speech. Speech still decides how a
	// thing is listed (with the people or with the items), as the old
	// item/NPC split did; speech, being listed, being physical and being
	// portable should become independent later.
	things          map[entity]bool
	quiet, speakers []entity
	spawn           map[entity]location
	// Map data: zone names, floors, each zone's floors in order, and whether
	// any room is plotted (if none is, the server sends no map at all).
	zones      map[string]bool
	floors     map[string]world.Floor
	zoneFloors map[string][]string
	plotted    bool
	// playerDescription is what others see when they look at a player,
	// with {name} for their name.
	playerDescription string
	// naming holds things' aliases and introductions.
	naming map[entity]world.Naming
	// behaviours are entities' authored behaviour.
	behaviours map[entity]world.Behaviour
	// machines are entities' state machines.
	machines map[entity]world.StateMachine
	// buttons are things players press, with their values, and listeners
	// the behaviours with a handler that listens for presses, in id order.
	// Which button each one hears is worked out at the press.
	buttons map[entity]string
	// buttonWorksIf holds when each button works.
	buttonWorksIf map[entity][]world.Condition
	listeners     []entity
	// findIn works out a behaviour's query; see State.find.
	findIn func(query world.Query, args map[string]string, live func(id, component, field string) (string, bool)) []string
}

// World names the world these definitions come from.
func (d *Definitions) World() protocol.WorldInfo { return d.world }

// Compile translates validated authoring data once, before admission starts.
func Compile(w *world.World) *Definitions {
	d := &Definitions{
		authored: map[string]entity{}, names: map[entity]string{}, descriptions: map[entity]world.Description{}, containers: map[entity]bool{},
		doors: map[entity]bool{}, clocks: map[entity]world.Clock{}, verbs: map[string]bool{},
		world: protocol.WorldInfo{ID: w.ID, Name: w.Name}, manifest: w.Manifest, rooms: map[entity]world.Room{}, docks: map[entity]world.Dock{}, plots: map[entity]*world.Plot{},
		portable: map[entity]bool{}, scenery: map[entity]bool{}, actions: map[entity]map[string]world.Action{},
		speech: map[entity]speech{}, things: map[entity]bool{}, spawn: map[entity]location{},
		zones: w.Zones, floors: w.Floors, zoneFloors: map[string][]string{},
		playerDescription: w.PlayerDescription, naming: map[entity]world.Naming{},
		behaviours: map[entity]world.Behaviour{}, machines: map[entity]world.StateMachine{}, findIn: w.FindLive,
		buttons: map[entity]string{}, buttonWorksIf: map[entity][]world.Condition{},
	}
	if d.manifest.StartText == "" {
		d.manifest.StartText = "The game begins."
	}
	if d.manifest.JoinText == "" {
		d.manifest.JoinText = "joins the game."
	}
	for id, p := range w.Plots {
		d.plots[entity(id)] = p
	}
	for id, name := range w.Names {
		d.names[entity(id)] = name
	}
	for id, desc := range w.Descriptions {
		d.descriptions[entity(id)] = desc
	}
	for id := range w.Exits {
		d.authored[id] = entity(id)
		d.doors[entity(id)] = true
	}
	for _, id := range world.Keys(w.Docks) {
		d.authored[id] = entity(id)
		d.docks[entity(id)] = w.Docks[id]
		d.plotted = true
	}
	for _, id := range world.Keys(w.Rooms) {
		r := w.Rooms[id]
		d.authored[id] = entity(id)
		d.rooms[entity(id)] = r
		d.plotted = d.plotted || w.Plots[id] != nil
		if r.Dock != "" {
			d.moving = append(d.moving, entity(id))
			d.spawn[entity(id)] = location{entity(r.Dock)}
		}
	}
	for _, id := range world.Keys(w.Floors) {
		f := w.Floors[id]
		d.zoneFloors[f.Zone] = append(d.zoneFloors[f.Zone], id)
	}
	for _, floors := range d.zoneFloors {
		slices.SortStableFunc(floors, func(a, b string) int { return cmp.Compare(w.Floors[a].Order, w.Floors[b].Order) })
	}
	for _, id := range world.Keys(w.Things) {
		e := entity(id)
		d.authored[id] = e
		d.things[e] = true
		if sp, ok := w.Speech[id]; ok {
			d.speech[e] = speech{publicReplies: sp.PublicReplies, dialogue: sp}
			d.speakers = append(d.speakers, e)
		} else {
			d.quiet = append(d.quiet, e)
		}
		d.naming[e] = w.Naming[id]
		if w.Portable[id] {
			d.portable[e] = true
		}
		if w.Scenery[id] {
			d.scenery[e] = true
		}
	}
	for id := range w.Containers {
		d.containers[d.authored[id]] = true
	}
	for id, in := range w.Spawn {
		d.spawn[entity(id)] = location{d.parentID(in)}
	}
	for id, actions := range w.Actions {
		d.actions[d.authored[id]] = actions
		for verb := range actions {
			d.verbs[verb] = true
		}
	}
	for id, wf := range w.Behaviours {
		d.behaviours[d.authored[id]] = wf
	}
	for id, m := range w.Machines {
		d.machines[d.authored[id]] = m
	}
	for id, value := range w.Buttons {
		d.buttons[d.authored[id]] = value
		if list := w.ButtonWorksIf[id]; len(list) > 0 {
			d.buttonWorksIf[d.authored[id]] = list
		}
		d.verbs["use"] = true
	}
	for _, id := range world.Keys(w.Behaviours) {
		for _, h := range w.Behaviours[id].Handlers {
			if h.From != nil {
				d.listeners = append(d.listeners, d.authored[id])
				break
			}
		}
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
	if _, ok := d.rooms[entity(id)]; ok {
		return entity(id)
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
		if other := s.docked(parent); other != (entity("")) && other != e {
			return fmt.Errorf("dock %v is taken by %v", parent, other)
		}
		s.locations[e] = location{parent}
		return nil
	}
	_, isPlayer := s.players[e]
	_, room := s.rooms[parent]
	_, inventory := s.players[parent]
	canOccupyRoom := room && (isPlayer || s.isThing(e))
	canBeCarried := (inventory || s.containers[parent]) && s.portable[e]
	if !canOccupyRoom && !canBeCarried {
		return fmt.Errorf("invalid location for %v in %v", e, parent)
	}
	for ancestor := parent; ancestor != (entity("")); ancestor = s.parent(ancestor) {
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

// isThing is whether e is in the world rather than part of its layout.
func (d *Definitions) isThing(e entity) bool { return d.things[e] }
