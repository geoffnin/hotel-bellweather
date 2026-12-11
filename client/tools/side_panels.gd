class_name SidePanels
extends RefCounted
## Mockups for the panel beside the map.

const AMBER := "#f0c95e"
const FG := "#d6ccb4"
const DIM := "#857c68"
const DIMMER := "#5d5546"
const NPC := "#e5322d"
const PLAYER := "#9cc4e4"
const ITEM := "#e3b27a"
const EXIT := "#9cc4e4"


static func c(t: String, col: String, bold := false) -> String:
	var s := "[color=%s]%s[/color]" % [col, t.replace("[", "[lb]")]
	return "[b]%s[/b]" % s if bold else s


static func label(code: String) -> RichTextLabel:
	var l := RichTextLabel.new()
	l.bbcode_enabled = true
	l.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	l.scroll_active = false
	l.text = code
	return l


static func build(kind: String, cell: Node) -> Dictionary:
	match kind:
		"here":
			var h := func(t: String) -> String: return c(t.rpad(8), AMBER, true)
			var pad := "        "
			return {"title": "FOYER", "node": label("\n".join([
				h.call("Exits") + c("north", EXIT) + c(" → hallway", DIM),
				pad + c("east", EXIT) + c(" → vault", DIM),
				h.call("People") + c("● ", NPC) + c("the clerk", FG),
				h.call("Things") + c("bell", "#a9d6f2"),
				pad + c("guest book", ITEM) + c(", ", DIM) + c("clock", ITEM),
				"",
				h.call("Party") + c("Maya ", PLAYER, true) + c("Hallway, 2m", DIM),
				pad + c("Sam  ", DIMMER, true) + c("away", DIMMER),
			]))}
		"inventory":
			return {"title": "INVENTORY", "node": label("\n".join([
				c("You carry 4 things", DIM),
				"",
				c("brass key", ITEM) + c("  STAFF", DIM),
				c("guest-book page", ITEM),
				c("matches", ITEM) + c(" ×3", DIM),
				c("room 6 key card", ITEM),
				"",
				c("Worn  ", DIM) + c("wet raincoat", FG),
			]))}
		"clock":
			var box := HBoxContainer.new()
			var face := ClockFace.new()
			face.custom_minimum_size = Vector2(cell.size.y * 6.5, cell.size.y * 6.5)
			face.size_flags_vertical = Control.SIZE_SHRINK_CENTER
			box.add_child(face)
			var t := label("\n".join([
				c("2:47", AMBER, true) + c(" am", DIM),
				"",
				c("Next chime", DIM),
				c("in 13 min", FG),
				"",
				c("Struck 2 times", DIM),
				c("since you arrived", DIM),
			]))
			t.size_flags_horizontal = Control.SIZE_EXPAND_FILL
			box.add_child(t)
			return {"title": "CLOCK", "node": box}
		"room":
			# Only who is here and what you can use; exits sit at the edges.
			var mv := MapView.new()
			mv.font = cell.font
			mv.font_size = int(cell.font_size * 0.75)
			mv.spacing = Vector2(62, 46)
			mv.radius = 8.0
			var nodes := {
				"you": {"at": [1.5, 1]},
				"clerk": {"at": [0.5, 0], "state": "person", "label": "the clerk", "label_side": "up"},
				"bell": {"at": [2.5, 0], "state": "special", "label": "bell", "label_side": "up"},
				"book": {"at": [0.5, 2], "label": "guest book"},
				"clock": {"at": [2.5, 2], "label": "clock"},
				"north": {"at": [1.5, -0.6], "state": "remembered", "label": "north", "label_side": "up"},
				"east": {"at": [3.6, 1], "state": "remembered", "label": "east", "label_side": "up"},
			}
			var edges := [["you", "clerk"], ["you", "bell"], ["you", "book"], ["you", "clock"],
				["you", "north", "fade"], ["you", "east", "fade"]]
			mv.data = {"nodes": nodes, "edges": edges, "here": "you"}
			return {"title": "FOYER", "node": mv}
	return {}


class ClockFace extends Control:
	func _draw() -> void:
		var c := size / 2.0
		var r := minf(size.x, size.y) / 2.0 - 3.0
		var cream := Color("#efe8d4")
		draw_arc(c, r, 0, TAU, 64, cream, 2.2, true)
		for i in 12:
			var a := TAU * i / 12.0
			var d := Vector2(sin(a), -cos(a))
			draw_line(c + d * (r - 6), c + d * (r - (10 if i % 3 == 0 else 3)) , Color("#a39a86"), 2.0 if i % 3 == 0 else 1.0, true)
		# 2:47, as the grandfather clock reads.
		var hour := TAU * (2.0 + 47.0 / 60.0) / 12.0
		var minute := TAU * 47.0 / 60.0
		draw_line(c, c + Vector2(sin(hour), -cos(hour)) * r * 0.5, Color("#f0b429"), 3.0, true)
		draw_line(c, c + Vector2(sin(minute), -cos(minute)) * r * 0.78, Color("#f0b429"), 2.0, true)
		# The next chime, at three, marked in red.
		var chime := TAU * 3.0 / 12.0
		draw_circle(c + Vector2(sin(chime), -cos(chime)) * (r - 14), 3.5, Color("#e5322d"), true, -1.0, true)
		draw_circle(c, 3.0, cream, true, -1.0, true)
