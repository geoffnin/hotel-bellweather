class_name GameMenu
extends Control
## The game menu: a box of text drawn over the dimmed game, opened with Esc.
##
## Up/Down (or W/S) pick a line, Enter or a click runs it, Left/Right
## change a setting in place, Esc closes. The menu only says what was
## picked: main.gd does it.

## A line was run: "resume", "effects", "screen", "size", "sound", "leave"
## or "quit". For "size" and "sound", step is -1 or +1 from the arrows;
## otherwise 0.
signal chosen(id: String, step: int)

const TITLE := "GAME MENU"
const WIDTH := 42
const OUT := Color("#d6ccb4")
const DIM := Color("#857c68")
const HEAD := Color("#f3d48b")
const SHADE := Color(0.04, 0.035, 0.03, 0.78)

## [{id, label, value, enabled, hint}], rebuilt by refresh().
var items: Array = []
var selected := 0
## Whether the game has ended.
var finished := false
## Whether this player hosts the game: leaving before the end ends it.
var hosting := false

var _box := Rect2()


func _ready() -> void:
	mouse_filter = Control.MOUSE_FILTER_STOP
	hide()
	Cell.changed.connect(queue_redraw)
	Settings.changed.connect(refresh)
	# Anchors don't reach a SubViewport's size; follow it by hand.
	get_viewport().size_changed.connect(_fit)
	_fit()


func _fit() -> void:
	position = Vector2.ZERO
	size = get_viewport_rect().size
	queue_redraw()


func open() -> void:
	selected = 0
	refresh()
	show()


func close() -> void:
	hide()


func refresh() -> void:
	var on := func(b: bool) -> String: return "on" if b else "off"
	items = [
		{"id": "resume", "label": "Back to the game", "value": "Esc"},
		{"id": "effects", "label": "Text effects", "value": on.call(Settings.effects_enabled)},
		{"id": "screen", "label": "Screen effect", "value": on.call(Settings.screen_shader)},
		{"id": "size", "label": "Text size", "value": "◂ %d ▸" % Settings.text_size},
		{"id": "sound", "label": "Sound",
			"value": "◂ %d%% ▸" % roundi(Settings.sound_volume * 100) if Settings.sound_enabled else "◂ off ▸"},
		{"id": "leave", "label": "Leave game",
			"hint": "ends it for everyone" if hosting and not finished else ""},
		{"id": "quit", "label": "Quit"},
	]
	queue_redraw()


## Handles one key; true when the menu used it (it uses every key while open).
func handle_key(k: InputEventKey) -> bool:
	if not visible:
		return false
	if not k.pressed:
		return true
	match k.keycode:
		KEY_ESCAPE:
			chosen.emit("resume", 0)
		KEY_UP, KEY_W:
			_move(-1)
		KEY_DOWN, KEY_S:
			_move(1)
		KEY_LEFT, KEY_A:
			_step(-1)
		KEY_RIGHT, KEY_D:
			_step(1)
		KEY_ENTER, KEY_KP_ENTER, KEY_SPACE:
			activate(selected)
	return true


func activate(i: int) -> void:
	if i < 0 or i >= items.size() or not items[i].get("enabled", true):
		return
	chosen.emit(items[i].id, 1 if items[i].id == "size" else 0)


func _move(d: int) -> void:
	for n in items.size():
		selected = posmod(selected + d, items.size())
		if items[selected].get("enabled", true):
			break
	queue_redraw()


func _step(d: int) -> void:
	var id: String = items[selected].id
	if id == "size" or id == "sound":
		chosen.emit(id, d)
	elif id in ["effects", "screen"]:
		chosen.emit(id, 0)


## The menu's text: one row per entry, each [[text, color], ...], box
## included. Public so tests can read what is drawn.
func rows() -> Array:
	var inner := WIDTH - 2
	var out: Array = []
	var top := "╔" + "═".repeat(inner) + "╗"
	var t := " %s " % TITLE
	var at := (top.length() - t.length()) / 2
	out.append([[top.left(at), DIM], [t, HEAD], [top.substr(at + t.length()), DIM]])
	out.append([["║" + " ".repeat(inner) + "║", DIM]])
	for i in items.size():
		var item: Dictionary = items[i]
		var enabled: bool = item.get("enabled", true)
		var mark := "▸ " if i == selected else "  "
		var left := mark + str(item.label)
		var right := str(item.get("value", item.get("hint", "")))
		var gap := maxi(inner - 2 - left.length() - right.length(), 1)
		var color := HEAD if i == selected else (OUT if enabled else DIM)
		out.append([["║ ", DIM], [left, color], [" ".repeat(gap), color],
			[right, DIM if not enabled or i != selected else color], [" ║", DIM]])
		if item.id in ["resume", "sound"]:
			out.append([["╟" + "─".repeat(inner) + "╢", DIM]])
	out.append([["║" + " ".repeat(inner) + "║", DIM]])
	var keys := " ↑↓ pick · ↵ choose · Esc close "
	var bottom := "╚" + "═".repeat(inner) + "╝"
	at = (bottom.length() - keys.length()) / 2
	out.append([[bottom.left(at), DIM], [keys, DIM], [bottom.substr(at + keys.length()), DIM]])
	return out


## The menu row of each item, counted from the box's top line.
func _item_row(i: int) -> int:
	var row := 2 + i
	for j in i:
		if items[j].id in ["resume", "sound"]:
			row += 1
	return row


func _gui_input(event: InputEvent) -> void:
	var cell := Cell.size
	if event is InputEventMouseMotion or (event is InputEventMouseButton and event.pressed):
		var row := int(floor((event.position.y - _box.position.y) / cell.y))
		var hit := -1
		if _box.has_point(event.position):
			for i in items.size():
				if _item_row(i) == row:
					hit = i
		if hit >= 0 and items[hit].get("enabled", true):
			if selected != hit:
				selected = hit
				queue_redraw()
			if event is InputEventMouseButton and event.button_index == MOUSE_BUTTON_LEFT:
				activate(hit)
	accept_event()


func _draw() -> void:
	draw_rect(Rect2(Vector2.ZERO, size), SHADE)
	var font: Font = Cell.FONTS.regular
	var fsize := Cell.font_size
	var cell := Cell.size
	var lines := rows()
	var box_size := Vector2(WIDTH * cell.x, lines.size() * cell.y)
	var origin := ((size - box_size) / 2.0 / cell).floor() * cell
	_box = Rect2(origin, box_size)
	draw_rect(_box, DefaultStyle.BACKGROUND)
	var ascent := font.get_ascent(fsize)
	for r in lines.size():
		var col := 0
		for s in lines[r]:
			draw_string(font, origin + Vector2(col * cell.x, r * cell.y + ascent), s[0],
				HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, s[1])
			col += s[0].length()
