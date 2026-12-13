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
##   "edges": [[a, b], [a, b, "fade"], [a, b, "locked"]],
##   "here": id,
##   "zone": {"id": "hotel", "name": "Hotel Bellweather",
##            "floors": [{"id": "G", "name": "GROUND FLOOR", "state": "here|visited|known"}]},
##   (a zone is a group of rooms; the floor list shows only when the zone you
##   are in sets floors, so a forest or a dream world has none.)
##   "moving": bool,   (riding a vehicle: the map dims until it arrives)
## A node may have "kind": "lift" (a shaft, drawn the same on every floor),
## "portal" or "car". "away": true means the car isn't here (an empty shaft,
## its door sent as a locked edge until it comes back).
## }

const VISITED := Color("#efe8d4")
const REMEMBERED := Color("#77756d")
const SPECIAL := Color("#a9d6f2")
const HERE := Color("#f0b429")
const MARK := Color("#e5322d")
const LOCKED := Color("#d08a4a")
const EDGE := Color("#c9c4b6")
const BG := Color("#100e0b")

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
	# A new floor is a new layer: snap the camera rather than glide to it.
	var new_floor: bool = d.get("floor") != data.get("floor") and not d.get("moving", false) and not data.get("moving", false)
	data = d
	self_modulate.a = 0.35 if d.get("moving", false) else 1.0  # in transit
	if new_floor:
		_placed = false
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
	var locks := []
	for e in data.get("edges", []):
		if not (nodes.has(e[0]) and nodes.has(e[1])):
			continue
		var a := node_pos(e[0])
		var b := node_pos(e[1])
		if not view.intersects(Rect2(a, Vector2.ZERO).expand(b)):
			continue
		var locked: bool = e.size() > 2 and e[2] == "locked"
		if node_style == "cluster" and (b - a).abs().is_equal_approx(_step() * (b - a).sign().abs()):
			# Neighbours share a wall; its doorway is the link.
			if locked:
				var w := (b - a).normalized()
				locks.append([(a + b) / 2.0 + offset, Vector2(-w.y, w.x), cluster_radius * door])
			continue
		var ca := _edge_color(nodes[e[0]])
		var cb := _edge_color(nodes[e[1]])
		var dir := (b - a).normalized()
		a += offset + dir * r
		b += offset - dir * r
		if e.size() > 2 and e[2] == "fade":
			# A way you know of but haven't followed: it fades out in the middle.
			var mid := (a + b) / 2.0
			draw_polyline_colors(PackedVector2Array([a, mid.lerp(a, 0.25), mid, mid.lerp(b, 0.25), b]),
				PackedColorArray([ca, Color(ca, 0.5), Color(ca, 0.0), Color(cb, 0.5), cb]), 2.0, true)
		else:
			draw_line(a, b, ca.lerp(cb, 0.5), 2.0, true)
		if locked:
			locks.append([(a + b) / 2.0, Vector2(-dir.y, dir.x), radius * 0.55])
	var here: Variant = data.get("here")
	var marks := []
	var doors := _doors(nodes) if node_style == "cluster" else {}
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
		if node_style == "cluster":
			_draw_box(p, Vector2(r, r), col, fill, doors.get(id, {}))
		else:
			draw_circle(p, r, BG)
			if fill != null:
				draw_circle(p, fill_r, fill, true, -1.0, true)
			draw_arc(p, r, 0, TAU, 32, col, ring, true)
		_draw_kind(p, r, "away" if n.get("away", false) else str(n.get("kind", "")), col, fill)
		var mark: Variant = _color(n.get("mark"), MARK)
		if mark != null:
			marks.append([p, mark])
	for k in locks:
		_draw_lock(k[0], k[1], k[2])
	# Marks on top, each dot with a dark edge so it reads against the ring.
	for m in marks:
		var d: Vector2 = m[0] + Vector2(r * 0.8, -r * 0.8)
		draw_circle(d, maxf(r * 0.45, 3.0) + 1.5, BG, true, -1.0, true)
		draw_circle(d, maxf(r * 0.45, 3.0), m[1], true, -1.0, true)
	_draw_floors()


## Vehicles get a mark in the middle of their box: a lift shaft is three
## bars (the same on every floor), a portal a ring, a parked car a diamond.
func _draw_kind(p: Vector2, r: float, kind: String, col: Color, fill: Variant) -> void:
	if kind == "":
		return
	var f := r - ring - gap
	var ink: Color = BG if fill != null else col
	match kind:
		"lift":
			for k in [-1, 0, 1]:
				var y: float = p.y + k * f * 0.6
				draw_line(Vector2(p.x - f * 0.75, y), Vector2(p.x + f * 0.75, y), ink, 1.6)
		"away":
			# An empty shaft: just the outline of where the car would be.
			var q := f * 0.8
			draw_rect(Rect2(p - Vector2(q, q), Vector2(q, q) * 2), ink, false, 1.2)
		"portal":
			draw_arc(p, f * 0.75, 0, TAU, 24, ink, 1.6, true)
		"car":
			var q := f * 0.8
			draw_polyline(PackedVector2Array([p + Vector2(0, -q), p + Vector2(q, 0), p + Vector2(0, q), p + Vector2(-q, 0), p + Vector2(0, -q)]), ink, 1.6, true)


## The floors you know of, top to bottom, down the right edge: where you are
## in amber, floors you've been on in cream, others grey.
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
		var c := HERE if f.get("state") == "here" else (VISITED if f.get("state") == "visited" else REMEMBERED)
		var t := str(f.get("id", "?"))
		var pos := Vector2(size.x - 12.0, y0 + i * step + fs * 0.35)
		if f.get("state") == "here":
			draw_string(font, pos - Vector2(12, 0), "▸", HORIZONTAL_ALIGNMENT_LEFT, -1, fs, HERE)
		draw_string(font, pos, t, HORIZONTAL_ALIGNMENT_LEFT, -1, fs, c)

## A room as a box: each side is a rule, broken in the middle where a way
## leads out, and a filled square sits inside with a dark gap around it.
func _draw_box(p: Vector2, half: Vector2, col: Color, fill: Variant, open: Dictionary) -> void:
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
		if open.has(side):
			var mid := (a + b) / 2.0
			var dh := (b - a).normalized() * (r * door)
			draw_line(a, mid - dh, col, ring)
			draw_line(mid + dh, b, col, ring)
		else:
			draw_line(a, b, col, ring)
	if fill != null:
		# A square in the middle, the size it is in the small box style.
		var f := r - ring - gap
		draw_rect(Rect2(p - Vector2(f, f), Vector2(f, f) * 2), fill)


## Grid step: the fixed spacing, or box-to-box in the cluster style.
func _step() -> Vector2:
	return Vector2.ONE * (cluster_radius * 2.0 + cluster_gap) if node_style == "cluster" else spacing


## A locked door: a bar across the doorway with a notch on each side.
func _draw_lock(mid: Vector2, along: Vector2, half_width: float) -> void:
	var across := Vector2(-along.y, along.x)
	draw_line(mid - along * half_width, mid + along * half_width, LOCKED, ring + 0.6)
	for k in [-1.0, 1.0]:
		var c: Vector2 = mid + along * half_width * 0.45 * k
		draw_line(c - across * ring * 1.2, c + across * ring * 1.2, LOCKED, 1.4)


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
		var how: Variant = "locked" if e.size() > 2 and e[2] == "locked" else true
		out[e[0]][side] = how
		# A way you know of but haven't followed ("fade") is open only on the
		# side you came from; the far room stays closed until you go through.
		if not (e.size() > 2 and e[2] == "fade"):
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
