class_name MapView
extends Control
## The floor map as a node graph: rooms are rings on a grid, joined by short
## connectors. Visited rooms are cream, remembered ones grey, special rooms
## have a blue fill, your room an amber fill, and a red dot marks where you
## last saw someone. Big rooms are loops of nodes.
##
## The zoom never changes, however big the floor is. The camera has a dead
## zone: you move freely inside a box in the middle of the view, and when you
## step past its edge the camera slides along to keep you inside it. Only
## nodes and edges in view are drawn, so a floor of thousands of rooms is fine.
##
## data = {
##   "floor": "GROUND FLOOR",
##   "nodes": {id: {"at": [col, row], "state": "visited|remembered|special",
##                  "fill": "#rrggbb", "mark": true | "#rrggbb", "name": String}},
##   (fill: the center color, default blue for special rooms and none
##   otherwise. mark: a dot the server sets to point at a room, e.g.
##   something special is there or it's where a sound came from; true is red.
##   Where you stand is always the amber fill.)
##   "edges": [[a, b], [a, b, "fade"], [a, b, "locked"], [a, b, "named"]],
##   "here": id,
##   "map": "ground",
##   "zone": {"id": "hotel", "name": "Hotel Bellweather",
##            "floors": [{"id": "G", "map": "ground", "name": "GROUND FLOOR", "label": "G",
##                        "state": "here|visited|known"}]},
##   "moving": bool,
##   "glyphs": bool,  # each node carries "glyphs": its cell's stack (_glyph_nodes)
## }
## A map is one floor, cellar, attic or other world; "floor" is its title.
## When "map" changes the camera jumps to you on the new map.
##
## A zone is a group of maps (the hotel, a forest, a dream). When the zone
## lists floors, they run down the map's right edge, short labels top to
## bottom with yours in amber; a zone without floors shows none. "moving"
## (riding a lift or a car) dims the map until you arrive.
##
## Compass exits are edges. A named exit to a room on the same map ("climb
## out the window") is a "named" edge: a dotted line, never a doorway.
## Exits that leave the map are marks on their room, from the node's
## "links": [{"kind": "up|down|named|portal", "locked": bool}]:
## up and down (stairs, ladders, hatches) are, in the box style, a doorway
## onto a triangle outside the room (see _stairs); in the ring style small
## triangles inside the room, a portal is a violet ring and a named exit a small diamond. A
## locked one is drawn orange. A link's "icon" replaces its default mark.
##
## The author can put any icons in a room: "icon" is a name from ICONS
## ("bed", "skull") or any symbol typed as is ("⚗", "♜"), or a list of
## them, with an optional "icon_color". They sit inside the box beside any
## exit marks, cut out of the fill on a filled room. "draw" overrides
## instead: the room shows exactly those icons and none of the automatic
## marks ("draw": [] shows nothing).

const VISITED := Color("#efe8d4")
const REMEMBERED := Color("#77756d")
const SPECIAL := Color("#a9d6f2")
const HERE := Color("#f0b429")
const MARK := Color("#e5322d")
const LOCKED := Color("#d08a4a")
const EDGE := Color("#c9c4b6")
const BG := Color("#100e0b")
const PORTAL := Color("#b89cf5")
## A room on another floor that you've been to: there, but distant.
const DISTANT := Color("#4a4740")

## The default icon set: names an author can use instead of typing a symbol.
const ICONS := {
	"bed": "🛏", "bell": "🔔", "book": "📖", "candle": "🕯", "clock": "🕰",
	"coffin": "⚰", "door": "🚪", "eye": "👁", "fire": "🔥", "flag": "🚩",
	"heart": "♥", "key": "🗝", "ladder": "🪜", "mirror": "🪞", "moon": "🌙",
	"music": "🎵", "question": "?", "skull": "☠", "star": "★", "sun": "☀",
	"tree": "🌲", "lift": {"svg": LIFT_SVG, "grid": true}, "lift-away": "□",
	"cart": "🛒", "warning": "⚠", "water": "💧", "web": "🕸",
}
## Opposing up and down arrows, 11 pixels square. Drawn shapes are SVG
## source, not imported textures, so each is rasterised at the size it
## takes on screen. These two are drawn on a pixel grid (every edge on a
## whole unit) and drawn at a whole number of pixels per unit, so at the
## map's size each unit is one sharp pixel instead of a blur.
const LIFT_SVG := "<svg xmlns='http://www.w3.org/2000/svg' width='11' height='11' viewBox='0 0 11 11'><path fill='#fff' d='M2 0H3V1H4V2H5V3H3V11H2V3H0V2H1V1H2ZM8 0H9V8H11V9H10V10H9V11H8V10H7V9H6V8H8Z'/></svg>"
## The padlock as 5 by 6 pixels: a shackle as wide as the body, over a
## body with a keyhole. Six tall leaves a pixel clear above and below it
## in the eight-pixel doorway.
const PADLOCK_SVG := "<svg xmlns='http://www.w3.org/2000/svg' width='5' height='6' viewBox='0 0 5 6'><path fill='#fff' fill-rule='evenodd' d='M1 0H4V1H1ZM0 1H1V2H0ZM4 1H5V2H4ZM0 2H5V6H0ZM2 3V5H3V3Z'/></svg>"
const PADLOCK_SIZE := Vector2(5, 6)

## Map symbols: the text font, then symbol and monochrome emoji fonts for
## whatever it lacks, so any symbol an author picks draws in one color.
static var icon_font: Font = _icon_font()


static func _icon_font() -> Font:
	# No system fallback: a system color emoji font would ignore the tint.
	var fonts: Array[Font] = []
	for path in ["res://fonts/JetBrainsMonoNL-Bold.ttf", "res://fonts/NotoSansSymbols2-Regular.ttf", "res://fonts/NotoEmoji-Regular.ttf"]:
		var f: FontFile = load(path).duplicate()
		f.allow_system_fallback = false
		fonts.append(f)
	# Bold strokes so small symbols survive in a 20 px box.
	var emoji := FontVariation.new()
	emoji.base_font = fonts[2]
	emoji.variation_opentype = {TextServerManager.get_primary_interface().name_to_tag("wght"): 700}
	fonts[0].fallbacks = [fonts[1], emoji]
	return fonts[0]


## Icons the server defined on connect, by name: a symbol, or a texture
## from the world's own SVG. They win over ICONS, so a world can add or
## redraw icons without a client update.
static var server_icons := {}


## Takes the server's {name: "symbol" | {"svg": "<svg ...>"}}. SVGs become
## white masks so they tint like any other icon.
static func set_server_icons(icons: Dictionary) -> void:
	server_icons = {}
	for name in icons:
		var v: Variant = icons[name]
		if v is Dictionary and v.has("svg"):
			var tex := svg_texture(str(v.svg))
			if tex != null:
				server_icons[name] = tex
		elif str(v) != "":
			server_icons[name] = str(v)


## What to draw for an icon: a texture, or a symbol. A name from the
## server's set or ICONS, else the text itself; an unknown name (a plain
## word) shows "?" so the author can spot it.
static func resolve(icon: Variant) -> Variant:
	var t := str(icon) if icon != null else ""
	if server_icons.has(t):
		return server_icons[t]
	if ICONS.has(t):
		var d: Variant = ICONS[t]
		return svg_texture(d.svg, d.get("grid", false)) if d is Dictionary else d
	if t.length() > 1 and RegEx.create_from_string("^[A-Za-z_-]+$").search(t) != null:
		return "?"
	return t


static var _svg_textures := {}
static var _svg_rasters := {}


## A white mask of an SVG, 64 pixels on its long side, or null if it doesn't
## parse. It keeps the source as "svg" meta, so drawing can rasterise it
## again at the size it takes on screen instead of shrinking this one.
## `grid` marks a drawing made on a pixel grid (see LIFT_SVG): it is
## drawn at a whole number of pixels per unit.
static func svg_texture(svg: String, grid := false) -> Texture2D:
	var id := "%s|%s" % [grid, svg]
	if _svg_textures.has(id):
		return _svg_textures[id]
	# Measured at 16x, so a drawing a few units across keeps its proportions.
	var img := Image.new()
	if img.load_svg_from_string(svg, 16.0) != OK or img.is_empty():
		return null
	var base := Vector2(img.get_size()) / 16.0
	var tex := ImageTexture.create_from_image(_svg_mask(svg, 64.0 / maxf(base.x, base.y)))
	tex.set_meta("svg", svg)
	tex.set_meta("base", base)
	tex.set_meta("grid", grid)
	_svg_textures[id] = tex
	return tex


## The SVG rasterised at `scale` as a white mask, so it tints like text.
## `hard` keeps each pixel on or off: the rasteriser smooths even edges
## that lie on whole pixels, which blurs a pixel-grid drawing.
static func _svg_mask(svg: String, scale: float, hard := false) -> Image:
	var img := Image.new()
	img.load_svg_from_string(svg, scale)
	img.convert(Image.FORMAT_RGBA8)
	for y in img.get_height():
		for x in img.get_width():
			var a := img.get_pixel(x, y).a
			img.set_pixel(x, y, Color(1, 1, 1, (1.0 if a >= 0.45 else 0.0) if hard else a))
	return img


## The symbol to draw for an icon, or "" when it is a texture.
static func glyph(icon: Variant) -> String:
	var v: Variant = resolve(icon)
	return v if v is String else ""

## Pixels between grid columns and rows. Fixed: the map never zooms to fit.
var spacing := Vector2(36, 32)
var radius := 8.0
var ring := 2.2
## Dark gap between the ring and a filled center.
var gap := 1.6
## The dead zone, as a fraction of the view's size, centered in it.
var dead_zone := Vector2(0.4, 0.4)
## How fast the camera catches up, per second. 0 snaps.
var follow_speed := 10.0

var data := {}
## Camera center in map pixels: where it is going, and where it is drawn.
var camera := Vector2.ZERO
var camera_drawn := Vector2.ZERO
## Nodes drawn in the last frame, for tests.
var drawn_nodes := 0
## "cluster" (the default): rooms are bracketed boxes packed side by side
## with a narrow gap, open on each side that has a way through, with a
## filled square inside; neighbours need no connector line. "ring": round
## nodes on a wider grid joined by lines (the first style).
var node_style := "cluster":
	set(v):
		node_style = v
		if not data.is_empty():
			_follow(true)
		queue_redraw()
## Pixels between neighbouring boxes in the cluster style.
var cluster_gap := 5.0
## Half-size of a box in the cluster style.
var cluster_radius := 11.0
## Share of a box side left open where a way leads out.
var door := 0.4
var _placed := false


func _ready() -> void:
	clip_contents = true
	mouse_filter = Control.MOUSE_FILTER_IGNORE
	resized.connect(func(): _follow(true))


func set_data(d: Dictionary) -> void:
	if d.get("map") != data.get("map"):
		_placed = false  # a different map: start the camera on you
	data = d
	self_modulate.a = 0.35 if d.get("moving", false) else 1.0  # in transit
	_follow(not _placed)
	queue_redraw()


## Map pixel position of a node.
func node_pos(id: Variant) -> Vector2:
	var at: Array = data.nodes[id].at
	return Vector2(at[0], at[1]) * _step()


## The dead zone in map pixels, around the camera.
func dead_rect() -> Rect2:
	var half := size * dead_zone / 2.0
	return Rect2(camera - half, half * 2.0)


## Moves the camera the least it can so that you are inside the dead zone.
## snap also jumps the drawn camera there, as on the first map.
func _follow(snap := false) -> void:
	var here: Variant = data.get("here")
	if here == null or not data.get("nodes", {}).has(here):
		return
	var p := node_pos(here)
	if not _placed or size == Vector2.ZERO:
		camera = p
	else:
		var r := dead_rect()
		if p.x < r.position.x:
			camera.x -= r.position.x - p.x
		elif p.x > r.end.x:
			camera.x += p.x - r.end.x
		if p.y < r.position.y:
			camera.y -= r.position.y - p.y
		elif p.y > r.end.y:
			camera.y += p.y - r.end.y
	_placed = true
	if snap or follow_speed <= 0.0:
		camera_drawn = camera
	queue_redraw()


func _process(delta: float) -> void:
	if camera_drawn.is_equal_approx(camera):
		return
	var t := 1.0 - exp(-follow_speed * delta)
	camera_drawn = camera_drawn.lerp(camera, t)
	if camera_drawn.distance_to(camera) < 0.5:
		camera_drawn = camera
	queue_redraw()


func _draw() -> void:
	drawn_nodes = 0
	var nodes: Dictionary = data.get("nodes", {})
	if nodes.is_empty():
		return
	var offset := (size / 2.0 - camera_drawn).round()
	var view := Rect2(-offset, size).grow(radius * 2)
	var r := cluster_radius if node_style == "cluster" else radius
	var from_glyphs: bool = data.get("glyphs", false) and node_style == "cluster"
	if from_glyphs:
		nodes = _glyph_nodes(nodes)
	var locks := {}
	for e in data.get("edges", []):
		if not (nodes.has(e[0]) and nodes.has(e[1])):
			continue
		var a := node_pos(e[0])
		var b := node_pos(e[1])
		if not view.intersects(Rect2(a, Vector2.ZERO).expand(b)):
			continue
		var locked: bool = e.size() > 2 and e[2] == "locked"
		var named: bool = e.size() > 2 and e[2] == "named"
		if node_style == "cluster" and not named and (b - a).abs().is_equal_approx(_step() * (b - a).sign().abs()):
			# Neighbours share a wall; its doorway is the link. With glyphs,
			# each cell draws its own doorways and locks.
			if locked and not from_glyphs:
				locks[(a + b) / 2.0 + offset] = true
			continue
		var ca := _edge_color(nodes[e[0]])
		var cb := _edge_color(nodes[e[1]])
		var dir := (b - a).normalized()
		a += offset + dir * r
		b += offset - dir * r
		if named:
			# A way that isn't a doorway: a window, a chute, a gap in the hedge.
			draw_dashed_line(a, b, ca.lerp(cb, 0.5), 1.6, 3.0, true, true)
		elif e.size() > 2 and e[2] == "fade":
			# A way you know of but haven't followed: it fades out in the middle.
			var mid := (a + b) / 2.0
			draw_polyline_colors(PackedVector2Array([a, mid.lerp(a, 0.25), mid, mid.lerp(b, 0.25), b]),
				PackedColorArray([ca, Color(ca, 0.5), Color(ca, 0.0), Color(cb, 0.5), cb]), 2.0, true)
		else:
			draw_line(a, b, ca.lerp(cb, 0.5), 2.0, true)
		if locked:
			locks[(a + b) / 2.0] = true
	var here: Variant = data.get("here")
	var marks := []
	var doors := {}
	if from_glyphs:
		for id in nodes:
			doors[id] = nodes[id].sides
	elif node_style == "cluster":
		doors = _doors(nodes)
	var stairs := _stairs(nodes, doors) if node_style == "cluster" else []
	for id in nodes:
		var n: Dictionary = nodes[id]
		var p := node_pos(id)
		if not view.has_point(p):
			continue
		drawn_nodes += 1
		p += offset
		var st := str(n.get("state", "visited"))
		var col := REMEMBERED if st == "remembered" else VISITED
		var fill_r := r - ring * 0.5 - gap
		var fill: Variant = HERE if id == here else _color(n.get("fill"), SPECIAL, SPECIAL if st == "special" else null)
		if from_glyphs:
			if n.box:
				_draw_box(p, Vector2(r, r), col, fill, doors.get(id, {}), n.get("empty", false))
			elif fill != null:
				var f := r - ring - gap
				draw_rect(Rect2(p - Vector2(f, f), Vector2(f, f) * 2), fill)
			for side in n.sides:
				if n.sides[side] is String:
					var w: Vector2 = SIDES[side]
					locks[p + w * (r + cluster_gap / 2.0)] = true
		elif node_style == "cluster":
			_draw_box(p, Vector2(r, r), col, fill, doors.get(id, {}))
		else:
			draw_circle(p, r, BG)
			if fill != null:
				draw_circle(p, fill_r, fill, true, -1.0, true)
			draw_arc(p, r, 0, TAU, 32, col, ring, true)
		var links: Array = n.get("links", [])
		if not links.is_empty() or n.has("icon") or n.has("draw"):
			_draw_inside(p, r, col, fill, n, links)
		var mark: Variant = _color(n.get("mark"), MARK)
		if mark != null:
			marks.append([p + Vector2(r * 0.8, -r * 0.8), mark])
		for pl in n.get("placed", []):
			var at: Vector2 = p + pl.offset * _step().x / 100.0
			if pl.kind == "mark":
				marks.append([at + ANCHORS.get(pl.anchor, Vector2.ZERO) * r * 0.8, _color(null if str(pl.color) == "" else pl.color, MARK, MARK)])
			else:
				var inner := r - ring - gap
				var ink: Color = BG if fill != null else col
				_draw_icon(at + ANCHORS.get(pl.anchor, Vector2.ZERO) * inner, pl.symbol, inner * 1.4, _icon_tint(pl.color, ink))
	for st in stairs:
		var sp: Vector2 = node_pos(st.id)
		if not view.has_point(sp):
			continue
		_draw_stair(sp + offset, st, r)
	for mid in locks:
		_draw_lock(mid)
	# Marks on top, each dot with a dark edge so it reads against the ring.
	for m in marks:
		var d: Vector2 = m[0]
		draw_circle(d, maxf(r * 0.45, 3.0) + 1.5, BG, true, -1.0, true)
		draw_circle(d, maxf(r * 0.45, 3.0), m[1], true, -1.0, true)
	_draw_floors()


## The zone's floors down the right edge, top to bottom: yours in amber with
## a ▸, floors you've been on in cream, the rest grey. They dim with the
## map while you ride.
func _draw_floors() -> void:
	var floors: Array = data.get("zone", {}).get("floors", [])
	if floors.size() < 2:
		return
	var font := get_theme_default_font()
	var fs := 13
	var step := fs + 6.0
	var y0 := size.y / 2.0 - step * (floors.size() - 1) / 2.0
	for i in floors.size():
		var f: Dictionary = floors[i]
		var st := str(f.get("state", "known"))
		var c := HERE if st == "here" else (VISITED if st == "visited" else REMEMBERED)
		var pos := Vector2(size.x - 12.0, y0 + i * step + fs * 0.35)
		if st == "here":
			draw_string(font, pos - Vector2(12, 0), "▸", HORIZONTAL_ALIGNMENT_LEFT, -1, fs, HERE)
		draw_string(font, pos, str(f.get("label", f.get("id", "?"))), HORIZONTAL_ALIGNMENT_LEFT, -1, fs, c)


## A room as a box: each side is a rule, broken in the middle where a way
## leads out, and a filled square sits inside with a dark gap around it.
## An empty room (a lift shaft with the car away) has a dotted outline.
func _draw_box(p: Vector2, half: Vector2, col: Color, fill: Variant, open: Dictionary, empty := false) -> void:
	draw_rect(Rect2(p - half, half * 2), BG)
	var h := half - Vector2(ring, ring) * 0.5
	var r := minf(half.x, half.y)
	var corners := [p + Vector2(-h.x, -h.y), p + Vector2(h.x, -h.y), p + Vector2(h.x, h.y), p + Vector2(-h.x, h.y)]
	var sides := {"n": [0, 1], "e": [1, 2], "s": [2, 3], "w": [3, 0]}
	for side in sides:
		var a: Vector2 = corners[sides[side][0]]
		var b: Vector2 = corners[sides[side][1]]
		# Run each side a half-stroke past its corners so they close square.
		var d := (b - a).normalized() * ring * 0.5
		a -= d
		b += d
		var line := func(from: Vector2, to: Vector2) -> void:
			if empty:
				_pixel_dashes(from, to, col, ring, ring * 1.5, ring * 2.5, true)
			else:
				draw_line(from, to, col, ring)
		if open.has(side):
			var mid := (a + b) / 2.0
			var dh := (b - a).normalized() * (r * door)
			line.call(a, mid - dh)
			line.call(mid + dh, b)
		else:
			line.call(a, b)
	if fill != null:
		# A square in the middle, the size it is in the small box style.
		var f := r - ring - gap
		draw_rect(Rect2(p - Vector2(f, f), Vector2(f, f) * 2), fill)


## What sits inside a room, left to right: the room's icons, each link's
## own icon (it replaces that link's default mark), then one default mark
## per kind for links without one. "draw" replaces all of them. An icon is
## ["icon", symbol, "room" | "link" | "locked"]; kinds collects the default
## marks' kinds, true when one of them is locked.
static func _groups(n: Dictionary, links: Array, kinds: Dictionary, stairs_outside := false) -> Array:
	var groups := []
	if n.has("draw"):
		for i in _list(n.draw):
			# An icon from a glyph is [symbol, colour].
			if i is Array:
				groups.append(["icon", i[0], "room", i[1]])
			else:
				groups.append(["icon", i, "room"])
		return groups
	for i in _list(n.get("icon")):
		groups.append(["icon", i, "room"])
	for l in links:
		var kind := str(l.get("kind", "")) if l is Dictionary else str(l)
		var locked: bool = l is Dictionary and l.get("locked", false)
		if stairs_outside and kind in ["up", "down"]:
			continue  # drawn as a doorway onto a stair, not inside
		if l is Dictionary and str(l.get("icon", "")) != "":
			groups.append(["icon", l.icon, "locked" if locked else "link"])
		else:
			kinds[kind] = kinds.get(kind, false) or locked
	if kinds.has("up") or kinds.has("down"):
		groups.append("stairs")
	for k in ["portal", "named"]:
		if kinds.has(k):
			groups.append(k)
	return groups


## Draws what _groups lists: the author's icon, then marks for exits that
## leave the map: stairs as a small triangle (up, down, or both stacked), a
## portal as a violet ring, a named way out as a diamond. On a filled room
## they are cut out of the fill.
func _draw_inside(p: Vector2, r: float, col: Color, fill: Variant, n: Dictionary, links: Array) -> void:
	var kinds := {}
	var groups := _groups(n, links, kinds, node_style == "cluster")
	if groups.is_empty():
		return
	var ink: Color = BG if fill != null else col
	var inner := r - ring - gap  # half-size of the fill square
	var w := inner * 2.0 / groups.size()
	var s := minf(inner * 0.62, w * 0.42)
	for i in groups.size():
		var at := p + Vector2(-inner + w * (i + 0.5), 0)
		if groups[i] is Array:
			var tint: Variant = ink
			if groups[i][2] == "room":
				tint = _icon_tint(groups[i][3] if groups[i].size() > 3 else n.get("icon_color"), ink)
			elif groups[i][2] == "locked":
				tint = LOCKED
			# On its own the icon may use the whole inside of the box.
			var room := (r - ring) * 2.0 if groups.size() == 1 else w
			_draw_icon(at, groups[i][1], room, tint)
			continue
		match groups[i]:
			"stairs":
				var both: bool = kinds.has("up") and kinds.has("down")
				for k in ["up", "down"]:
					if not kinds.has(k):
						continue
					var dir := -1.0 if k == "up" else 1.0
					var c := at + Vector2(0, dir * s * 0.55) if both else at
					var h := s * 0.5 if both else s * 0.8
					var tint: Color = LOCKED if kinds[k] else ink
					draw_colored_polygon(PackedVector2Array([c + Vector2(0, dir * h), c + Vector2(-s, -dir * h), c + Vector2(s, -dir * h)]), tint)
			"portal":
				if fill != null:
					draw_circle(at, s + 0.8, BG, true, -1.0, true)
				draw_arc(at, s - 0.7, 0, TAU, 24, LOCKED if kinds.portal else PORTAL, 1.7, true)
			"named":
				var q := s * 0.9
				draw_colored_polygon(PackedVector2Array([at + Vector2(0, -q), at + Vector2(q, 0), at + Vector2(0, q), at + Vector2(-q, 0)]),
					LOCKED if kinds.named else ink)


## An icon's colour: its own when it has one, else the ink.
static func _icon_tint(v: Variant, ink: Color) -> Color:
	var c: Variant = _color(null if str(v) == "" else v, ink, ink)
	return c if c is Color else ink


## Stairs, ladders and hatches in the box style: a dotted line off a free
## side of the room with an up or down triangle on it. Until you've taken
## them ("seen" false) it's grey and stops just past the triangle; after,
## it's cream and runs on to a dim box 2.5 steps away, the room at the
## other end. A link
## may pick its side with "side": "n|e|s|w"; otherwise the first side with
## no door and no room in the way. Returns [{id, kind, dir, locked, icon, seen}].
func _stairs(nodes: Dictionary, doors: Dictionary) -> Array:
	var out := []
	var taken := {}
	for id in nodes:
		taken[str(nodes[id].at)] = true
	var dirs := {"n": Vector2.UP, "e": Vector2.RIGHT, "s": Vector2.DOWN, "w": Vector2.LEFT}
	for id in nodes:
		for l in nodes[id].get("links", []):
			if not (l is Dictionary and str(l.get("kind")) in ["up", "down"]):
				continue
			if not doors.has(id):
				doors[id] = {}
			var at := Vector2(at_of(nodes[id]))
			var seen: bool = l.get("seen", false)
			var reach := 3 if seen else 2
			var side := str(l.get("side", ""))
			if not dirs.has(side):
				side = ""
				for sd in ["n", "e", "s", "w"]:
					var free: bool = not doors[id].has(sd)
					for k in range(1, reach + 1):
						free = free and not taken.has(_cell(at + dirs[sd] * k))
					if free:
						side = sd
						break
			if side == "":
				continue  # boxed in: no room for a stair
			for k in range(1, reach + 1):
				taken[_cell(at + dirs[side] * k)] = true  # one stair per spot
			out.append({"id": id, "kind": l.kind, "dir": dirs[side], "locked": l.get("locked", false),
				"icon": l.get("icon", ""), "seen": seen})
	return out


static func at_of(n: Dictionary) -> Vector2i:
	return Vector2i(int(n.at[0]), int(n.at[1]))


static func _cell(c: Vector2) -> String:
	return str([int(c.x), int(c.y)])


## The stairs aren't a room: you pass through them, so the arrow sits on
## the line. Like other ways, grey until you've been through, cream after,
## and then the line runs on to the room at the other end, dim and distant.
func _draw_stair(p: Vector2, st: Dictionary, r: float) -> void:
	var dir: Vector2 = st.dir
	var step := _step().x
	var col: Color = LOCKED if st.locked else (EDGE if st.seen else REMEMBERED)
	var h := r * 0.5
	var a := p + dir * (r + 3.0)
	var mid := a + dir * (h + 12.0)
	var end := mid + dir * (h + 6.0)
	if st.seen:
		var q := p + dir * step * 2.5
		_draw_box(q, Vector2(r, r), DISTANT, null, {})
		end = q - dir * (r + 3.0)
	# Dots both sides of the arrow, with a clear gap round it.
	_dots(a, mid - dir * (h + 3.0), col)
	_dots(mid + dir * (h + 3.0), end, col)
	if str(st.icon) != "":
		_draw_icon(mid, st.icon, r * 2.0, col)
		return
	var d := -1.0 if st.kind == "up" else 1.0
	draw_colored_polygon(PackedVector2Array([mid + Vector2(0, d * h * 0.8), mid + Vector2(-h, -d * h * 0.8), mid + Vector2(h, -d * h * 0.8)]), col)


## Dots about every 4 px from a to b, so even a short run reads as dotted.
func _dots(a: Vector2, b: Vector2, col: Color) -> void:
	_pixel_dashes(a, b, col, 1.8, 1.8, 4.0)


## Marks `mark` long and `width` wide, every `period`, along the
## straight (across or down) run from a to b. Sizes are in map units.
## Each mark is a rect set on whole screen pixels, so the run stays sharp:
## a round or antialiased dot this small, between pixels, is drawn as a
## grey smudge. The period is a whole number of pixels too, so every gap
## is the same width; what's left over at the ends is split between them.
## With `ends` (a box's outline) the first and last marks stretch to the
## ends of the run, so the corners close; otherwise the marks sit centred
## on it, and a run too short for two gets one in the middle.
func _pixel_dashes(a: Vector2, b: Vector2, col: Color, width: float, mark: float, period: float, ends := false) -> void:
	var xf := get_screen_transform()
	var px := xf.get_scale().x
	var sa := xf * a
	var sb := xf * b
	var across_x := absf(sb.x - sa.x) < absf(sb.y - sa.y)
	var axis := 1 if across_x else 0
	var start := roundf(minf(sa[axis], sb[axis]))
	var stop := roundf(maxf(sa[axis], sb[axis]))
	var w := maxf(1.0, roundf(width * px))
	var m := maxf(1.0, roundf(mark * px))
	var step := maxf(m + 1.0, roundf(period * px))
	var length := stop - start
	if length < m:
		return
	var n := floori((length - m) / step)  # gaps between marks
	var slack := length - m - n * step
	if ends and n > 0 and int(slack) % 2 == 1 and m + 1.0 < step:
		# An odd pixel over would make one corner longer than the other:
		# give it to the marks instead, all of them alike.
		m += 1.0
		slack -= 1.0
	var first := start + floorf(slack / 2.0)
	var side := roundf((sa[1 - axis] + sb[1 - axis]) / 2.0 - w / 2.0)
	var inv := xf.affine_inverse()
	for i in n + 1:
		var at := first + i * step
		var len := m
		if ends and i == 0:
			len += at - start
			at = start
		if ends and i == n:
			len = stop - at
		var corner := Vector2(side, at) if across_x else Vector2(at, side)
		var dims := Vector2(w, len) if across_x else Vector2(len, w)
		draw_rect(Rect2(inv * corner, dims / px), col)


## One icon or a list of them, without blanks.
static func _list(v: Variant) -> Array:
	var a: Array = v if v is Array else ([] if v == null else [v])
	return a.filter(func(x): return str(x) != "")


## An icon centred on `at`: the server's texture, or a symbol.
func _draw_icon(at: Vector2, icon: Variant, room: float, color: Color) -> void:
	var v: Variant = resolve(icon)
	if v is Texture2D:
		var side := room * 0.85
		_draw_texture_fit(v, at, Vector2(side, side), color)
	else:
		_draw_glyph(at, str(v), room, color)


## A symbol centred on `at`, as large as fits a square `room` pixels wide.
func _draw_glyph(at: Vector2, text: String, room: float, color: Color) -> void:
	if text == "":
		return
	# Size and centre by the ink, not the font's line box: symbol and emoji
	# fonts sit their glyphs at different heights in the line.
	var size := maxi(int(room), 6)
	var ink := ink_rect(text, size)
	var big := maxf(ink.size.x, ink.size.y)
	if big > 0.0 and absf(big - room * 0.9) > 0.5:
		size = maxi(int(size * room * 0.9 / big), 6)
		ink = ink_rect(text, size)
	draw_string(icon_font, (at - ink.get_center()).round(), text, HORIZONTAL_ALIGNMENT_LEFT, -1, size, color)


static var _ink_cache := {}


## The drawn shape of text at a size, relative to where draw_string's pen
## starts on the baseline.
static func ink_rect(text: String, size: int) -> Rect2:
	var key := "%s|%d" % [text, size]
	if _ink_cache.has(key):
		return _ink_cache[key]
	var ts := TextServerManager.get_primary_interface()
	var shaped := ts.create_shaped_text()
	ts.shaped_text_add_string(shaped, text, icon_font.get_rids(), size)
	var rect := Rect2()
	var first := true
	var pen := 0.0
	for g in ts.shaped_text_get_glyphs(shaped):
		var rid: RID = g.font_rid
		if rid.is_valid():
			var sz := Vector2i(size, 0)
			var off: Vector2 = ts.font_get_glyph_offset(rid, sz, g.index)
			var gs: Vector2 = ts.font_get_glyph_size(rid, sz, g.index)
			if gs.x > 0 and gs.y > 0:
				var r := Rect2(Vector2(pen, 0) + g.offset + off, gs)
				rect = r if first else rect.merge(r)
				first = false
		pen += g.advance * g.repeat
	ts.free_rid(shaped)
	if first:
		rect = Rect2(0, -size * 0.7, pen, size * 0.7)
	_ink_cache[key] = rect
	return rect


## Grid step: the fixed spacing, or box-to-box in the cluster style.
func _step() -> Vector2:
	return Vector2.ONE * (cluster_radius * 2.0 + cluster_gap) if node_style == "cluster" else spacing


## An upright padlock centered between the doorway openings, five pixels
## wide so it fills the five-pixel room gap.
func _draw_lock(mid: Vector2) -> void:
	_draw_texture_fit(svg_texture(PADLOCK_SVG, true), mid, PADLOCK_SIZE, LOCKED)


## A texture centred on `at`, as large as fits `box` with its proportions
## kept. One made from an SVG is rasterised at the pixels it covers on
## screen and set on whole pixels, so it stays sharp at any size instead
## of being shrunk from 64 pixels; any other texture is just scaled.
func _draw_texture_fit(tex: Texture2D, at: Vector2, box: Vector2, color: Color) -> void:
	var size := tex.get_size()
	if tex.has_meta("base"):
		size = tex.get_meta("base")
	var fit := minf(box.x / size.x, box.y / size.y)
	if not tex.has_meta("svg"):
		draw_texture_rect(tex, Rect2(at - size * fit / 2.0, size * fit), false, color)
		return
	var xf := get_screen_transform()
	var px := xf.get_scale().x
	var scale := fit * px
	# A pixel-grid drawing takes whole pixels per unit when there's room
	# (a tenth of a pixel over is fine); squeezed smaller, it scales.
	var hard := false
	if tex.get_meta("grid", false) and scale >= 0.9:
		scale = maxf(1.0, floorf(scale + 0.1))
		hard = true
	var svg: String = tex.get_meta("svg")
	var key := "%d|%.2f|%s" % [svg.hash(), scale, hard]
	if not _svg_rasters.has(key):
		var img := _svg_mask(svg, scale, hard)
		_svg_rasters[key] = _pixel_runs(img) if hard else ImageTexture.create_from_image(img)
	var raster: Variant = _svg_rasters[key]
	var dims: Vector2 = raster.size if raster is Dictionary else raster.get_size()
	var corner := xf.affine_inverse() * (xf * at - dims / 2.0).round()
	if raster is Texture2D:
		draw_texture_rect(raster, Rect2(corner, dims / px), false, color)
		return
	# On whole pixels, plain rects land exactly where the box lines do; a
	# texture would be filtered across them wherever the map sits between
	# pixels.
	for run in raster.runs:
		draw_rect(Rect2(corner + run.position / px, run.size / px), color)


## An on-or-off mask as runs of lit pixels, row by row.
static func _pixel_runs(img: Image) -> Dictionary:
	var runs := []
	for y in img.get_height():
		var x := 0
		while x < img.get_width():
			if img.get_pixel(x, y).a == 0.0:
				x += 1
				continue
			var x0 := x
			while x < img.get_width() and img.get_pixel(x, y).a > 0.0:
				x += 1
			runs.append(Rect2(x0, y, x - x0, 1))
	return {"size": Vector2(img.get_size()), "runs": runs}


const SIDES := {"n": Vector2.UP, "e": Vector2.RIGHT, "s": Vector2.DOWN, "w": Vector2.LEFT}
## The points of a cell a glyph can be anchored to, as fractions of its
## half-size from the middle.
const ANCHORS := {"c": Vector2.ZERO, "n": Vector2(0, -1), "ne": Vector2(1, -1), "e": Vector2(1, 0),
	"se": Vector2(1, 1), "s": Vector2(0, 1), "sw": Vector2(-1, 1), "w": Vector2(-1, 0), "nw": Vector2(-1, -1)}


## A world with a glyph library sends each room's stack of glyphs, bottom
## first ("glyphs": true on the map). The stack says everything the box
## shows, so this turns it into what the drawing reads, and nothing is
## worked out from the edges: "box" draws the outline ("empty" a dotted
## one, for a room with nothing in it to stand on), "doorway" and
## "locked" open a side (locked adds the padlock), "fill" the square (its
## colour, or blue), "icon" a symbol inside (all of them replace the
## automatic marks), "stairs_up" and "stairs_down" the dotted way out of a
## side, "mark" the dot in the corner. An icon or mark with an "anchor" or
## an "offset" is drawn on its own at that point instead ("placed"): the
## offset is in hundredths of a cell and may leave the cell.
static func _glyph_nodes(nodes: Dictionary) -> Dictionary:
	var out := {}
	for id in nodes:
		var n: Dictionary = nodes[id].duplicate()
		for k in ["fill", "icon", "icon_color", "mark"]:
			n.erase(k)
		var sides := {}
		var icons := []
		var links := []
		var placed := []
		n.box = false
		for gl in n.get("glyphs", []):
			var side := str(gl.get("side", ""))
			var color: Variant = gl.get("color", "")
			var shape := str(gl.get("shape", ""))
			if shape in ["icon", "mark"] and (gl.has("anchor") or gl.has("offset")):
				var off: Array = gl.get("offset", [0, 0])
				placed.append({"kind": shape, "symbol": gl.get("symbol", ""), "color": color,
					"anchor": str(gl.get("anchor", "c" if shape == "icon" else "ne")),
					"offset": Vector2(float(off[0]), float(off[1]))})
				continue
			match shape:
				"box":
					n.box = true
				"empty":
					n.box = true
					n.empty = true
				"doorway":
					if SIDES.has(side) and not sides.has(side):
						sides[side] = true
				"locked":
					if SIDES.has(side):
						sides[side] = "locked"
				"fill":
					n.fill = color if str(color) != "" else true
				"icon":
					# Each icon keeps its own colour: [symbol, colour].
					icons.append([gl.get("symbol", ""), color])
				"stairs_up", "stairs_down":
					links.append({"kind": "up" if gl.shape == "stairs_up" else "down", "side": side})
				"mark":
					n.mark = color if str(color) != "" else true
		n.sides = sides
		n.placed = placed
		n.draw = icons
		n.links = links
		out[id] = n
	return out


## For each node, the sides with a way out, from the edges; a side is true,
## or "locked" for a locked door.
func _doors(nodes: Dictionary) -> Dictionary:
	var out := {}
	for e in data.get("edges", []):
		if not (nodes.has(e[0]) and nodes.has(e[1])):
			continue
		var d: Vector2 = node_pos(e[1]) - node_pos(e[0])
		var side := ("e" if d.x > 0 else "w") if absf(d.x) >= absf(d.y) else ("s" if d.y > 0 else "n")
		var back: String = {"e": "w", "w": "e", "n": "s", "s": "n"}[side]
		if not out.has(e[0]):
			out[e[0]] = {}
		if not out.has(e[1]):
			out[e[1]] = {}
		if e.size() > 2 and e[2] == "named":
			continue  # not a doorway
		var how: Variant = "locked" if e.size() > 2 and e[2] == "locked" else true
		# Both rooms show the doorway, also a room you haven't entered yet
		# ("fade"): you know that way in. Its other ways stay closed until
		# you go through.
		out[e[0]][side] = how
		out[e[1]][back] = how
	return out


## A color the server sent: "#rrggbb" (or a color name) is used as given,
## true means `on_true`, nothing means `if_unset`, anything else means none.
static func _color(v: Variant, on_true: Variant, if_unset: Variant = null) -> Variant:
	if v == null:
		return if_unset
	if v is String and v != "":
		var c := Color.from_string(v, Color(0, 0, 0, 0))
		return c if c.a > 0.0 else on_true
	if v is bool and v:
		return on_true
	return null


func _edge_color(n: Dictionary) -> Color:
	return REMEMBERED if n.get("state") == "remembered" else EDGE
