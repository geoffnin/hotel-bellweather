class_name MapView
extends Control
## Draws the floor map as a node graph: rooms are rings on a grid, joined by
## short connectors. Visited rooms are cream, remembered ones grey, special
## rooms have a blue fill, your room an amber fill, and a red dot marks where
## you last saw someone. Big rooms are loops of nodes.
##
## data = {
##   "nodes": {id: {"at": [col, row], "state": "visited|remembered|special",
##                  "npc": bool, "name": String}},
##   "edges": [[a, b], [a, b, "fade"]],
##   "here": id,
## }

const VISITED := Color("#efe8d4")
const REMEMBERED := Color("#77756d")
const SPECIAL := Color("#a9d6f2")
const HERE := Color("#f0b429")
const NPC := Color("#e5322d")
const EDGE := Color("#c9c4b6")
const BG := Color("#0b0b0a")

var data := {}:
	set(v):
		data = v
		queue_redraw()
## Pixels between grid columns and rows, before fitting to the control.
var spacing := Vector2(44, 40)
var radius := 9.0
var ring := 2.2
## Dark gap between the ring and a filled center.
var gap := 1.6
## Optional labels under nodes that have a "label".
var font: Font
var font_size := 12


func _ready() -> void:
	resized.connect(queue_redraw)


func _layout() -> Dictionary:
	var lo := Vector2(INF, INF)
	var hi := Vector2(-INF, -INF)
	for id in data.get("nodes", {}):
		var p := _cell(id)
		lo = lo.min(p)
		hi = hi.max(p)
	if lo.x == INF:
		return {"scale": 1.0, "offset": Vector2.ZERO}
	var extent := (hi - lo) * spacing
	var room := size - Vector2(radius, radius) * 4
	var s := 1.0
	if extent.x > 0:
		s = minf(s, room.x / extent.x)
	if extent.y > 0:
		s = minf(s, room.y / extent.y)
	var offset := (size - extent * s) / 2.0 - lo * spacing * s
	return {"scale": s, "offset": offset}


func _cell(id: Variant) -> Vector2:
	var at: Array = data.nodes[id].at
	return Vector2(at[0], at[1])


func _draw() -> void:
	if data.is_empty():
		return
	var lay := _layout()
	var s: float = lay.scale
	var r := radius * clampf(s, 0.85, 1.2)
	var pos := func(id) -> Vector2: return (_cell(id) * spacing * s + lay.offset).round()
	var nodes: Dictionary = data.nodes
	for e in data.get("edges", []):
		var a: Vector2 = pos.call(e[0])
		var b: Vector2 = pos.call(e[1])
		var ca := _edge_color(nodes[e[0]])
		var cb := _edge_color(nodes[e[1]])
		var dir := (b - a).normalized()
		a += dir * r
		b -= dir * r
		if e.size() > 2 and e[2] == "fade":
			# A way you know of but haven't followed: it fades out in the middle.
			var mid := (a + b) / 2.0
			draw_polyline_colors(PackedVector2Array([a, mid.lerp(a, 0.25), mid, mid.lerp(b, 0.25), b]),
				PackedColorArray([ca, Color(ca, 0.5), Color(ca, 0.0), Color(cb, 0.5), cb]), 2.0, true)
		else:
			draw_line(a, b, ca.lerp(cb, 0.5), 2.0, true)
	for id in nodes:
		var n: Dictionary = nodes[id]
		var p: Vector2 = pos.call(id)
		var st := str(n.get("state", "visited"))
		var col := REMEMBERED if st == "remembered" else VISITED
		draw_circle(p, r, BG)
		var fill_r := r - ring * 0.5 - gap
		if id == data.get("here"):
			draw_circle(p, fill_r, HERE, true, -1.0, true)
		elif st == "special":
			draw_circle(p, fill_r, SPECIAL, true, -1.0, true)
		elif st == "person":
			draw_circle(p, fill_r, NPC, true, -1.0, true)
		draw_arc(p, r, 0, TAU, 32, col, ring, true)
	if font:
		for id in nodes:
			var label := str(nodes[id].get("label", ""))
			if label == "":
				continue
			var p: Vector2 = pos.call(id)
			var w := font.get_string_size(label, HORIZONTAL_ALIGNMENT_LEFT, -1, font_size).x
			var col := REMEMBERED if nodes[id].get("state") == "remembered" else Color("#a39a86")
			var at := p + Vector2(-w / 2.0, r + font_size + 2)
			match str(nodes[id].get("label_side", "down")):
				"up": at = p + Vector2(-w / 2.0, -r - 5)
				"right": at = p + Vector2(r + 5, font_size * 0.35)
				"left": at = p + Vector2(-r - 5 - w, font_size * 0.35)
			draw_string(font, at, label, HORIZONTAL_ALIGNMENT_LEFT, -1, font_size, col)
	# People on top, each dot with a dark edge so it reads against the ring.
	for id in nodes:
		if nodes[id].get("npc", false):
			var d: Vector2 = pos.call(id) + Vector2(r * 0.8, -r * 0.8)
			draw_circle(d, maxf(r * 0.45, 3.0) + 1.5, BG, true, -1.0, true)
			draw_circle(d, maxf(r * 0.45, 3.0), NPC, true, -1.0, true)


func _edge_color(n: Dictionary) -> Color:
	return REMEMBERED if n.get("state") == "remembered" else EDGE
