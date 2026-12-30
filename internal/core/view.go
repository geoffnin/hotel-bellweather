package core

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"hotel-bellweather/internal/core/corepb"
	"hotel-bellweather/internal/protocol"
)

// The views a player's client shows besides the streams: the room they are
// in (RoomView), the map they know (MapView) and the words they can use.
// Systems on DrawRoom fill in the RoomView. The kernel draws the map from
// the standard room components (Location, Placed, Exit, Names, Mappable,
// Floor, Hidden) and the rooms the player's MapView knows, which systems
// write.

const (
	cMappable = "Mappable"
	cFloor    = "Floor"
	cListed   = "Listed"
	cLocked   = "Locked"

	cCommandStream = "CommandStream"
	cWorldStream   = "WorldStream"
	cSoundStream   = "SoundStream"
	cRoomView      = "RoomView"
	cMapView       = "MapView"
	cReportView    = "ReportView"

	sDrawRoom   = "draw_room"
	sDrawReport = "draw_report"
)

// RoomOf is the room an entity is in, or "" when it is offstage.
func (g *Game) RoomOf(e Entity) Entity { return g.roomOf(e) }

// Name is what messages call an entity.
func (g *Game) Name(e Entity) string { return g.nameOf(e) }

// revealed lists the rooms on a player's map, in the order revealed.
func (g *Game) revealed(player Entity) []Entity { return strs(g.raw(player, cMapView, "revealed")) }

// Visited is whether a player has been in a room.
func (g *Game) Visited(player, room Entity) bool {
	return slices.Contains(strs(g.raw(player, cMapView, "visited")), room)
}

// Revealed is whether a room is on a player's map: they have been there or
// next door, or a system revealed it.
func (g *Game) Revealed(player, room Entity) bool { return slices.Contains(g.revealed(player), room) }

// mapVisible is whether an entity can be on a map: its Mappable doesn't
// say visible: false.
func (g *Game) mapVisible(e Entity) bool { return g.raw(e, cMappable, "visible") != false }

// AdjacentTo lists the rooms a room's exits lead to, leaving out Hidden
// exits, each room once, in the order of the exits.
func (g *Game) AdjacentTo(room Entity) []Entity {
	var out []Entity
	for _, x := range g.visible(room) {
		to := text(g.raw(x, cExit, "to"))
		if g.Has(x, cExit) && to != "" && g.roomOf(to) == to && !slices.Contains(out, to) {
			out = append(out, to)
		}
	}
	return out
}

// words are the names a player can call an entity by.
func (g *Game) words(e Entity) []string {
	out := []string{}
	add := func(v any) {
		if s := strings.ToLower(text(v)); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
			if o := object(s); o != s {
				out = append(out, o)
			}
		}
	}
	add(g.readField(e, cNames, "name", 0))
	if l, ok := g.readField(e, cNames, "aliases", 0).([]any); ok {
		for _, a := range l {
			add(a)
		}
	}
	return out
}

// visible lists what is placed in a holder, leaving out Hidden entities.
func (g *Game) visible(holder Entity) []Entity {
	var out []Entity
	for _, e := range g.Contents(holder) {
		if !g.Has(e, cHidden) {
			out = append(out, e)
		}
	}
	return out
}

// exitLocked is whether an exit, or the door it shares, is Locked.
func (g *Game) exitLocked(x Entity) bool {
	door := text(g.raw(x, cExit, "door"))
	return g.Has(x, cLocked) || door != "" && g.Has(door, cLocked)
}

// usable is whether an entity answers a verb beyond looking, taking and
// going: the client shows it in another colour.
func (g *Game) usable(e Entity) bool {
	for _, v := range g.reg.verbList {
		switch v.component {
		case "", "Description", "Portable", "Exit", "Inventory", cPlayer:
			continue
		}
		if g.Has(e, v.component) {
			return true
		}
	}
	return false
}

// RoomPane is the room a player is in: what their RoomView shows, and
// where the rest of the players are. It raises DrawRoom at the player
// first, so the systems on it can fill in the RoomView.
func (g *Game) RoomPane(player Entity) *protocol.RoomPane {
	room := g.roomOf(player)
	if room == "" || !g.Has(player, cRoomView) {
		return nil
	}
	g.begin()
	g.raise(nil, sDrawRoom, player, nil)
	g.drain()
	// A system on DrawRoom may have moved the player.
	if room = g.roomOf(player); room == "" || !g.Has(player, cRoomView) {
		return nil
	}
	title := capitalize(text(g.raw(player, cRoomView, "title")))
	pane := &protocol.RoomPane{Type: "room", Name: title,
		Exits: []protocol.RoomExit{}, People: []protocol.RoomThing{}, Things: []protocol.RoomThing{}, Party: []protocol.RoomMate{}}
	for _, e := range strs(g.raw(player, cRoomView, "shown")) {
		switch {
		case g.Has(e, cExit):
			x := protocol.RoomExit{Dir: g.nameOf(e)}
			if to := text(g.raw(e, cExit, "to")); to != "" && g.Visited(player, to) {
				x.To = capitalize(g.nameOf(to))
			}
			pane.Exits = append(pane.Exits, x)
		case g.kind(e) == "PEOPLE":
			if e != player {
				pane.People = append(pane.People, protocol.RoomThing{Name: g.nameOf(e)})
			}
		case g.Has(e, cPortable) || g.Has(e, cListed):
			pane.Things = append(pane.Things, protocol.RoomThing{Name: g.nameOf(e), Usable: g.usable(e)})
		}
	}
	for _, p := range g.With(cPlayer) {
		mate := protocol.RoomMate{Name: g.nameOf(p), Online: g.raw(p, cPlayer, "connected") == true, Self: p == player}
		if g.roomOf(p) == room {
			mate.Where = title
		}
		pane.Party = append(pane.Party, mate)
	}
	return pane
}

// ReportPane is the final report a player reads once the game is over:
// what their ReportView says, or nil while they have none. It raises
// DrawReport at the player first, so the systems on it can fill it in.
func (g *Game) ReportPane(player Entity) *protocol.ReportPane {
	if !g.Has(player, cReportView) {
		return nil
	}
	g.begin()
	g.raise(nil, sDrawReport, player, nil)
	g.drain()
	if !g.Has(player, cReportView) {
		return nil
	}
	return &protocol.ReportPane{
		Type:    "report",
		Title:   text(g.raw(player, cReportView, "title")),
		Won:     g.raw(player, cReportView, "won") == true,
		Summary: text(g.raw(player, cReportView, "summary")),
		Stats:   append([]string{}, strs(g.raw(player, cReportView, "stats"))...),
	}
}

// VocabPane is the words a player can use now: every verb, and the names
// of what is in reach.
func (g *Game) VocabPane(player Entity) *protocol.VocabPane {
	if g.roomOf(player) == "" {
		return nil
	}
	pane := &protocol.VocabPane{Type: "vocab", Verbs: map[string]string{"help": "verb"}, Targets: map[string]string{}, Names: map[string]string{}, Acts: map[string][]string{}, Speech: []string{}}
	for _, v := range g.reg.verbList {
		style := "verb"
		if v.GetText() {
			style = "verb.social"
		}
		if v.GetSpeech() {
			pane.Speech = append(pane.Speech, v.GetVerb())
			pane.Speech = append(pane.Speech, v.GetAliases()...)
		}
		for _, w := range append([]string{v.GetVerb()}, v.GetAliases()...) {
			pane.Verbs[w] = style
		}
	}
	// A synonym reads as the verb it stands for: "ask" for say is speech.
	for _, key := range slices.Sorted(maps.Keys(g.reg.synonyms)) {
		for _, w := range g.reg.synonyms[key] {
			if pane.Verbs[w] != "" {
				continue
			}
			pane.Verbs[w] = "verb"
			for _, d := range g.reg.verbs[w] {
				if d.GetText() {
					pane.Verbs[w] = "verb.social"
				}
				if d.GetSpeech() && !slices.Contains(pane.Speech, w) {
					pane.Speech = append(pane.Speech, w)
				}
			}
		}
	}
	for _, e := range g.reach(player) {
		style := "item"
		switch {
		case g.Has(e, cExit):
			style = "exit"
		case g.Has(e, cPlayer):
			style = "name.player"
		case g.kind(e) == "PEOPLE":
			style = "name.npc"
		case g.kind(e) == "ROOMS":
			style = "room"
		case g.usable(e):
			style = "item.usable"
		}
		name := object(g.nameOf(e))
		words := g.words(e)
		for _, w := range words {
			pane.Targets[w] = style
			pane.Names[w] = name
		}
		for _, verb := range slices.Sorted(maps.Keys(pane.Verbs)) {
			if g.acts(verb, e) {
				pane.Acts[verb] = append(pane.Acts[verb], words...)
			}
		}
	}
	for verb, words := range pane.Acts {
		slices.Sort(words)
		pane.Acts[verb] = slices.Compact(words)
	}
	return pane
}

// acts is whether a verb word can name an entity: it has a component that
// answers the verb, or, for a verb that takes text, the one the words can
// be said to (a Speaker for say).
func (g *Game) acts(verb string, e Entity) bool {
	for _, d := range g.reg.verbs[verb] {
		switch {
		case d.GetMeans() != "":
		case d.GetText():
			if d.GetTo() != "" && g.Has(e, d.GetTo()) {
				return true
			}
		case g.Has(e, d.component):
			return true
		}
	}
	return false
}

// Help lists the verbs, each with its other words: a heading, then each
// verb styled as one. A word several components answer is one line, with
// the other words of them all, and then its synonyms: "use (also push,
// press)". A shortcut for a whole command has no line of its own: its words
// join the line of the verb it stands for, "go <something> (also move,
// walk, north, n, ...)".
func (g *Game) Help() []protocol.Run {
	type line struct {
		key, verb, rest string
		also            []string
	}
	var lines []*line
	byKey := map[string]*line{}
	add := func(l *line, words ...string) {
		for _, w := range words {
			if w != l.verb && !slices.Contains(l.also, w) {
				l.also = append(l.also, w)
			}
		}
	}
	var shortcuts []*verbDef
	for _, v := range g.reg.verbList {
		if v.GetMeans() != "" {
			shortcuts = append(shortcuts, v)
			continue
		}
		key := helpKey(v.Verb)
		l := byKey[key]
		if l == nil {
			l = &line{key: key, verb: v.GetVerb(), rest: helpRest(v.Verb)}
			byKey[key] = l
			lines = append(lines, l)
		}
		add(l, v.GetAliases()...)
	}
	for _, l := range lines {
		add(l, g.reg.synonyms[l.key]...)
	}
	for _, v := range shortcuts {
		words := append([]string{v.GetVerb()}, v.GetAliases()...)
		meant, _, _ := strings.Cut(strings.TrimSpace(v.GetMeans())+" ", " ")
		if i := slices.IndexFunc(lines, func(l *line) bool { return l.verb == meant && l.rest != " <words>" }); i >= 0 {
			add(lines[i], words...)
			continue
		}
		// Nothing to join: the shortcut is a line after all.
		l := &line{verb: v.GetVerb()}
		add(l, v.GetAliases()...)
		lines = append(lines, l)
	}
	runs := []protocol.Run{{Text: "You can type:", Style: "panel.heading"}}
	for _, l := range lines {
		rest := l.rest
		if len(l.also) > 0 {
			rest += " (also " + strings.Join(l.also, ", ") + ")"
		}
		runs = append(runs, protocol.Run{Text: "\n  "}, protocol.Run{Text: l.verb, Style: "verb"}, protocol.Run{Text: rest})
	}
	return runs
}

// helpRest is what help shows after a verb: what it takes.
func helpRest(v *corepb.Verb) string {
	switch {
	case v.GetText():
		return " <words>"
	case v.GetMeans() == "" && v.GetBare() == "":
		return " <something>"
	}
	return ""
}

// helpKey names a verb's line in help: "use <something>" and
// "press <words>" are lines of their own. A verb that can go bare takes
// a thing too, so "look" and "look <something>" share a line.
func helpKey(v *corepb.Verb) string {
	if v.GetText() {
		return v.GetVerb() + " <words>"
	}
	return v.GetVerb()
}

// place is where a room is drawn: on its floor, which is in a zone, or
// straight in a zone when it has no floor, or alone when it is nowhere.
type place struct {
	floor, zone, alone Entity
	x, y               int
}

func (g *Game) placeOf(room Entity) (place, bool) {
	at := g.Holder(room)
	if at == "" && g.roomOf(room) == room {
		// A room nowhere, such as a lift between floors, has no floor or
		// zone. Its map is named for it, and holds what it links to.
		p := place{alone: room}
		if pos, ok := g.position(room); ok {
			p.x, p.y = int(num(g.rawMsg(pos, "x"))), int(num(g.rawMsg(pos, "y")))
		}
		return p, true
	}
	pos, ok := g.position(room)
	if !ok {
		return place{}, false
	}
	p := place{x: int(num(g.rawMsg(pos, "x"))), y: int(num(g.rawMsg(pos, "y")))}
	if at == "" || !g.holdsRooms(at) {
		return place{}, false // offstage, or a thing in a room: drawn in its cell
	}
	if g.Has(at, cFloor) {
		p.floor, at = at, g.Holder(at)
	}
	p.zone = at
	if p.zone == "" && p.floor == "" {
		return place{}, false
	}
	return p, true
}

func (p place) mapID() Entity { return cmp.Or(p.floor, p.zone, p.alone) }

func num(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	}
	return 0
}

var sides = map[string]string{"north": "n", "east": "e", "south": "s", "west": "w"}

// MapPane is what a player knows of the map they are on: the visible
// rooms their MapView has revealed that their room's exits link it to. Rooms they have been in are
// "visited"; the rest are "remembered" and nameless. Edges and links come
// from the exits of visited rooms; Hidden exits are left out.
func (g *Game) MapPane(player Entity) *protocol.MapPane {
	here := g.roomOf(player)
	hp, ok := g.placeOf(here)
	if !ok || !g.Has(player, cMapView) {
		return nil
	}
	current := hp.mapID()
	pane := &protocol.MapPane{Type: "map", Map: current, Here: here, Nodes: map[string]protocol.MapNode{}, Edges: [][]string{}}
	if hp.alone == "" {
		// A room alone has no floor to title its map: the room's own name
		// says where you are.
		pane.Floor = capitalize(g.nameOf(current))
	}
	if hp.zone != "" {
		pane.Zone = &protocol.MapZone{ID: hp.zone, Name: capitalize(g.nameOf(hp.zone))}
		var floors []Entity
		for _, f := range g.Contents(hp.zone) {
			if g.Has(f, cFloor) {
				floors = append(floors, f)
			}
		}
		// Top floor first, as the client lists them.
		slices.SortStableFunc(floors, func(a, b Entity) int {
			return cmp.Compare(num(g.raw(b, cFloor, "order")), num(g.raw(a, cFloor, "order")))
		})
		for _, f := range floors {
			state := "known"
			if f == hp.floor {
				state = "here"
			} else if slices.ContainsFunc(g.revealed(player), func(r Entity) bool { p, ok := g.placeOf(r); return ok && p.floor == f && g.mapVisible(r) }) {
				state = "visited"
			}
			pane.Zone.Floors = append(pane.Zone.Floors, protocol.MapFloor{ID: f, Map: f, Name: capitalize(g.nameOf(f)),
				Label: text(g.raw(f, cFloor, "label")), State: state})
		}
	}
	linked := g.linkedTo(here)
	onMap := func(r Entity) bool {
		p, ok := g.placeOf(r)
		return ok && linked[r] && p.mapID() == current && g.mapVisible(r)
	}
	node := func(r Entity) protocol.MapNode {
		n, ok := pane.Nodes[r]
		if !ok {
			p, _ := g.placeOf(r)
			n = protocol.MapNode{At: [2]int{p.x, p.y}, State: "remembered"}
		}
		if g.Visited(player, r) {
			n.State, n.Name = "visited", capitalize(g.nameOf(r))
			n.Fill = text(g.raw(r, cMappable, "fill"))
			n.Icon = strs(g.raw(r, cMappable, "icons"))
			n.IconColor = text(g.raw(r, cMappable, "icon_color"))
		}
		return n
	}
	edges := map[[2]string]string{}
	for _, v := range g.revealed(player) {
		if !onMap(v) {
			continue
		}
		pane.Nodes[v] = node(v)
		if !g.Visited(player, v) {
			continue
		}
		for _, x := range g.visible(v) {
			to := text(g.raw(x, cExit, "to"))
			if !g.Has(x, cExit) || to == "" || g.roomOf(to) != to {
				continue
			}
			locked := g.exitLocked(x)
			if !onMap(to) {
				n := pane.Nodes[v]
				n.Links = append(n.Links, protocol.MapLink{Kind: g.linkKind(v, to, g.nameOf(x)), Side: sides[g.nameOf(x)],
					Seen: g.Visited(player, to), Locked: locked})
				pane.Nodes[v] = n
				continue
			}
			if !g.Revealed(player, to) || !g.mapVisible(to) {
				continue
			}
			pane.Nodes[to] = node(to)
			a, b := min(v, to), max(v, to)
			kind := ""
			pv, _ := g.placeOf(v)
			pt, _ := g.placeOf(to)
			dx, dy := pv.x-pt.x, pv.y-pt.y
			switch {
			case dx*dx+dy*dy != 1:
				kind = "named"
			case locked:
				kind = "locked"
			case !g.Visited(player, to):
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
	if g.drawsGlyphs() {
		pane.Glyphs = true
		ids := make([]string, 0, len(pane.Nodes))
		for id := range pane.Nodes {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			n := pane.Nodes[id]
			n.Glyphs = g.Stack(id, g.Visited(player, id))
			pane.Nodes[id] = n
		}
		g.mirrorDoorways(player, pane, ids)
	}
	return pane
}

// linkedTo is the rooms joined to a room by exits, followed either way
// and Hidden or not: the part of the world it belongs to. A map draws only
// these, so a room cut off from the rest, such as a lift between floors,
// is drawn alone, and the floor it left isn't.
func (g *Game) linkedTo(room Entity) map[Entity]bool {
	next := map[Entity][]Entity{}
	for _, x := range g.With(cExit) {
		from, to := g.roomOf(x), text(g.raw(x, cExit, "to"))
		if from == "" || to == "" || g.roomOf(to) != to {
			continue
		}
		next[from] = append(next[from], to)
		next[to] = append(next[to], from)
	}
	seen := map[Entity]bool{room: true}
	for todo := []Entity{room}; len(todo) > 0; {
		r := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, n := range next[r] {
			if !seen[n] {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	return seen
}

// mirrorDoorways shows a room you haven't been in with the doorways you
// know lead into it: each doorway or locked door drawn in a room you have
// been in, on an exit to a room you haven't, opens the facing side of that
// room too, as the automatic map does.
func (g *Game) mirrorDoorways(player Entity, pane *protocol.MapPane, ids []string) {
	facing := map[string]string{"n": "s", "s": "n", "e": "w", "w": "e"}
	for _, id := range ids {
		if !g.Visited(player, id) {
			continue
		}
		for _, gl := range pane.Nodes[id].Glyphs {
			to := text(g.raw(gl.Owner, cExit, "to"))
			n, ok := pane.Nodes[to]
			if (gl.Shape != "doorway" && gl.Shape != "locked") || facing[gl.Side] == "" || !ok || g.Visited(player, to) {
				continue
			}
			gl.Side = facing[gl.Side]
			n.Glyphs = append(n.Glyphs, gl)
			pane.Nodes[to] = n
		}
	}
}

// linkKind is how a way off the map is marked: up or down when it leads
// to another floor of the same zone (a higher order is further up), else
// by the exit's name, else "named".
func (g *Game) linkKind(from, to Entity, dir string) string {
	a, _ := g.placeOf(from)
	b, okB := g.placeOf(to)
	if okB && a.floor != "" && b.floor != "" && a.zone == b.zone {
		fa, fb := num(g.raw(a.floor, cFloor, "order")), num(g.raw(b.floor, cFloor, "order"))
		switch {
		case fb > fa:
			return "up"
		case fb < fa:
			return "down"
		}
	}
	if dir == "up" || dir == "down" {
		return dir
	}
	return "named"
}
