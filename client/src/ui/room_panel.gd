class_name RoomPanel
extends RichTextLabel
## Lists what matters in the room you're in: exits, people, things you can
## interact with, and the rest of your party with where you last saw them.
##
## info = {"type": "room", "name": String,
##   "exits": [{"dir": "north", "to": "Hallway"}],
##   "people": [{"name": "the clerk"}],
##   "things": [{"name": "bell", "usable": true}],
##   "party": [{"name": "Maya", "where": "Hallway", "seen_s": 120, "online": true, "self": false}]}

const LABEL_WIDTH := 8

var resolver: StyleResolver
var info := {}


func _init() -> void:
	bbcode_enabled = true
	scroll_active = false
	focus_mode = Control.FOCUS_NONE
	mouse_filter = Control.MOUSE_FILTER_IGNORE
	# One line per entry; long names are shortened to fit instead of wrapping.
	autowrap_mode = TextServer.AUTOWRAP_OFF
	clip_contents = true
	resized.connect(render)


func show_info(i: Dictionary) -> void:
	info = i
	render()


func render() -> void:
	if resolver == null:
		return
	var lines := PackedStringArray()
	var exits: Array = info.get("exits", [])
	var room := _cols() - LABEL_WIDTH
	_section(lines, "Exits", exits.map(func(e):
		var dir := str(e.get("dir", ""))
		var to := (" → " + str(e.to)) if e.has("to") else ""
		return _span(dir, "exit") + _span(fit(to, room - dir.length()), "system.plain")))
	_section(lines, "People", info.get("people", []).map(func(p):
		return _span("● ", {"color": "#e5322d"}) + _span(fit(str(p.get("name", "")), room - 2), "name.npc")))
	var things: Array = info.get("things", [])
	var usable := things.filter(func(t): return t.get("usable", false))
	var plain := things.filter(func(t): return not t.get("usable", false))
	var thing_lines := usable.map(func(t): return _span(fit(str(t.name), room), "item.usable"))
	thing_lines.append_array(plain.map(func(t): return _span(fit(str(t.name), room), "item")))
	_section(lines, "Things", thing_lines)
	var party: Array = info.get("party", []).filter(func(p): return not p.get("self", false))
	var spare := _rows() - lines.size() - party.size()
	if spare < 0 and thing_lines.size() > 1:
		# Too tall for the pane even without the gap: things give way first,
		# ending in "+N more", so the party stays in view.
		var keep := maxi(thing_lines.size() + spare - 1, 1)
		lines.resize(lines.size() - thing_lines.size() + keep)
		lines.append(" ".repeat(LABEL_WIDTH)
			+ _span("+%d more" % (thing_lines.size() - keep), "system.plain", {"dim": true}))
		spare = _rows() - lines.size() - party.size()
	if not party.is_empty():
		if spare >= 1:
			lines.append("")
		var width := 0
		for p in party:
			width = maxi(width, str(p.get("name", "")).length())
		width = clampi(width, 1, maxi(room - 5, 1))  # leave room for " away"
		_section(lines, "Party", party.map(func(p): return _member(p, width, room)))
	text = "\n".join(lines)


func _section(lines: PackedStringArray, title: String, items: Array) -> void:
	if items.is_empty():
		return
	for i in items.size():
		var head := title.rpad(LABEL_WIDTH) if i == 0 else " ".repeat(LABEL_WIDTH)
		lines.append(_span(head, "panel.heading") + items[i])


func _member(p: Dictionary, width: int, room: int) -> String:
	var name := fit(str(p.get("name", "")), width).rpad(width + 1)
	if not p.get("online", true):
		return _span(name + fit("away", room - name.length()), "system.plain", {"dim": true})
	var where := str(p.get("where", "?"))
	var seen := int(p.get("seen_s", 0))
	if seen > 0:
		where += ", " + _ago(seen)
	return _span(name, "name.player") + _span(fit(where, room - name.length()), "system.plain")


## Shortens text to at most n characters, ending in an ellipsis.
static func fit(t: String, n: int) -> String:
	if n <= 0:
		return ""
	if t.length() <= n:
		return t
	return t.substr(0, n - 1) + "…"


func _rows() -> int:
	var f := get_theme_font("normal_font")
	var h := f.get_height(get_theme_font_size("normal_font_size")) if f else 16.0
	h += get_theme_constant("line_separation")
	return maxi(int(size.y / maxf(h, 1.0)), 1) if size.y > 0 else 999


func _cols() -> int:
	var f := get_theme_font("normal_font")
	var w := f.get_char_size("M".unicode_at(0), get_theme_font_size("normal_font_size")).x if f else 10.0
	return maxi(int(size.x / maxf(w, 1.0)), LABEL_WIDTH + 4) if size.x > 0 else 999


static func _ago(s: int) -> String:
	if s < 60:
		return "%ds" % s
	if s < 3600:
		return "%dm" % (s / 60)
	return "%dh" % (s / 3600)


func _span(t: String, style: Variant, extra := {}) -> String:
	var run := {"text": t, "style": style}
	if not extra.is_empty():
		var st: Dictionary = resolver.rule(style) if style is String else style
		st = st.duplicate()
		st.merge(extra, true)
		run.style = st
	return resolver.to_bbcode({"kind": "panel", "runs": [run]}, false)
