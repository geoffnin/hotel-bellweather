package core

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/protocol"
)

// A world that defines Glyph entities draws its map from them. Each cell of
// the map holds a stack of glyphs: the look of the room that owns the cell,
// then the look of everything drawn in it, in the order they are placed.
// Nothing here knows what a glyph means; the world's looks pick them from
// the state of the entities, and the client only paints the stack.

const cGlyph = "Glyph"

// look is one of a Mappable's looks.
type look struct {
	on                 string
	has, lacks, glyphs []string
	// visited is nil when the look doesn't care.
	visited any
}

func (g *Game) looks(e Entity) []look {
	var out []look
	for _, v := range list(g.raw(e, cMappable, "looks")) {
		m, ok := v.(protoreflect.Message)
		if !ok || !m.IsValid() {
			continue
		}
		out = append(out, look{
			on:      text(g.rawMsg(m, "on")),
			has:     strs(g.rawMsg(m, "has")),
			lacks:   strs(g.rawMsg(m, "lacks")),
			glyphs:  strs(g.rawMsg(m, "glyphs")),
			visited: g.rawMsg(m, "visited"),
		})
	}
	return out
}

// checkLooks checks that a Mappable's position has both x and y, and that
// the components its looks test exist. Their paths and glyphs are checked
// with the other entity fields.
func (g *Game) checkLooks(e Entity) []error {
	var errs []error
	if pos, ok := g.position(e); ok {
		if in := g.Holder(e); in != "" && !g.holdsRooms(in) {
			errs = append(errs, fmt.Errorf("%s: Mappable.position: it is inside %s, which doesn't hold rooms, so it is drawn in %s's cell; leave the position out", e, in, g.roomOf(in)))
		}
		for _, f := range []protoreflect.Name{"x", "y"} {
			if !pos.Has(pos.Descriptor().Fields().ByName(f)) {
				errs = append(errs, fmt.Errorf("%s: Mappable.position needs %s", e, f))
			}
		}
	}
	for i, l := range g.looks(e) {
		for _, c := range append(append([]string{}, l.has...), l.lacks...) {
			if g.reg.comps[g.reg.componentName(c)] == nil {
				errs = append(errs, fmt.Errorf("%s: Mappable.looks[%d]: no component %q", e, i, c))
			}
		}
	}
	return errs
}

// glyphsOf is the glyphs of an entity's first look whose test passes, and
// whether one did: a look may pass and draw nothing.
func (g *Game) glyphsOf(e Entity, visited bool) ([]string, bool) {
	for _, l := range g.looks(e) {
		if l.visited != nil && l.visited != visited {
			continue
		}
		on := e
		if l.on != "" {
			on, _ = g.value(l.on, map[string]any{"self": e}).(string)
		}
		ok := on != "" && g.Exists(on)
		for _, c := range l.has {
			ok = ok && g.Has(on, g.reg.componentName(c))
		}
		for _, c := range l.lacks {
			ok = ok && !g.Has(on, g.reg.componentName(c))
		}
		if ok {
			return l.glyphs, true
		}
	}
	return nil, false
}

// drawsGlyphs is whether the world has a glyph library.
func (g *Game) drawsGlyphs() bool { return len(g.With(cGlyph)) > 0 }

// position is an entity's Mappable.position, when it has one.
func (g *Game) position(e Entity) (protoreflect.Message, bool) {
	m, ok := g.raw(e, cMappable, "position").(protoreflect.Message)
	return m, ok && m.IsValid()
}

// holdsRooms is whether an entity is a place for rooms, such as a floor or
// a zone: what a cell is on. A room people stand in isn't one, even if
// rooms can be placed inside it.
func (g *Game) holdsRooms(e Entity) bool {
	accepts := strs(g.raw(e, cLocation, "accepts"))
	return slices.Contains(accepts, "ROOMS") && !slices.Contains(accepts, "PEOPLE") && !slices.Contains(accepts, "THINGS")
}

// held is whether an entity is drawn in its holder's cell: it is Mappable
// with no cell of its own.
func (g *Game) held(e Entity) bool {
	return g.Has(e, cMappable) && !g.ownCell(e)
}

// ownCell is whether an entity has a cell of its own: a room on the map.
func (g *Game) ownCell(e Entity) bool {
	_, ok := g.placeOf(e)
	return ok
}

// Stack is the glyphs drawn in a room's cell. Looks are chosen knowing
// whether the player has been in the room. A room they haven't been in
// shows only its own look; once they have, the stack adds the looks of
// what is in it, leaving out Hidden entities, Mappables that aren't
// visible and anything inside another room.
func (g *Game) Stack(room Entity, visited bool) []protocol.MapGlyph {
	var out []protocol.MapGlyph
	add := func(owner Entity) {
		ids, matched := g.glyphsOf(owner, visited)
		if !matched && owner == room {
			// A room with no look that passes is a plain box.
			out = append(out, protocol.MapGlyph{Owner: room, Shape: "box"})
			return
		}
		for _, id := range ids {
			if gl, ok := g.glyph(id, owner); ok {
				out = append(out, gl)
			}
		}
	}
	add(room)
	if !visited {
		return out
	}
	seen := map[Entity]bool{room: true}
	var walk func(holder Entity)
	walk = func(holder Entity) {
		for _, e := range g.visible(holder) {
			// Another room, mapped or not, draws its own contents.
			if seen[e] || g.ownCell(e) || g.roomOf(e) == e {
				continue
			}
			seen[e] = true
			if g.held(e) && g.mapVisible(e) {
				add(e)
			}
			walk(e)
		}
	}
	walk(room)
	return out
}

// glyph is a library glyph drawn for an owner, and whether it can be
// drawn. A doorway, locked door or stairs with no side of its own goes on
// the side its owner's name gives, as an exit called "west" opens the west
// side; an owner with no compass name leaves it undrawn. So one glyph
// serves an exit that turns, such as a lift car's way out.
func (g *Game) glyph(id, owner Entity) (protocol.MapGlyph, bool) {
	gl := protocol.MapGlyph{Glyph: id, Owner: owner,
		Shape:  strings.ToLower(text(g.raw(id, cGlyph, "shape"))),
		Side:   sideName[text(g.raw(id, cGlyph, "side"))],
		Symbol: text(g.raw(id, cGlyph, "symbol")),
		Color:  text(g.raw(id, cGlyph, "color")),
	}
	if gl.Shape == "shape_unspecified" {
		gl.Shape = ""
	}
	gl.Anchor = anchorName[text(g.raw(id, cGlyph, "anchor"))]
	if off, ok := g.raw(id, cGlyph, "offset").(protoreflect.Message); ok && off.IsValid() {
		gl.Offset = &[2]int{int(num(g.rawMsg(off, "x"))), int(num(g.rawMsg(off, "y")))}
	}
	if gl.Color == "" && gl.Shape == "fill" {
		gl.Color = text(g.raw(owner, cMappable, "fill"))
	}
	if gl.Side == "" && sided[gl.Shape] {
		gl.Side = sides[strings.ToLower(g.nameOf(owner))]
		if gl.Side == "" {
			return gl, false
		}
	}
	return gl, true
}

// sided is the shapes drawn on a side of the cell.
var sided = map[string]bool{"doorway": true, "locked": true, "stairs_up": true, "stairs_down": true}

var sideName = map[string]string{"NORTH": "n", "EAST": "e", "SOUTH": "s", "WEST": "w"}

var anchorName = map[string]string{"CENTER": "c", "TOP": "n", "TOP_RIGHT": "ne", "RIGHT": "e",
	"BOTTOM_RIGHT": "se", "BOTTOM": "s", "BOTTOM_LEFT": "sw", "LEFT": "w", "TOP_LEFT": "nw"}

// list is a field's value as a list: a repeated field's items, or a
// singular field's value alone.
func list(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return []any{v}
}
