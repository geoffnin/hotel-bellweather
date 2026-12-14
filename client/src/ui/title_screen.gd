class_name TitleScreen
extends Control
## The first screen: the hotel's wordmark, your name, and Start or Join.
## Keyboard first, like the prompt: type to edit your name, Up/Down (or Tab)
## to pick, Enter to go. Join asks for the invite code on its own line;
## Escape goes back. The mouse can pick a menu line too.
##
## The window keeps a 16:10 shape (project stretch: canvas_items, keep), so
## the full wordmark always fits; only a large text size shrinks the title.

## Emitted on Enter. choice is "start" or "join"; code is "" for start.
signal chosen(choice: String, player_name: String, code: String)

## Geoff's wordmark. Every line keeps its spacing; the block is centred.
const ART := [
	"                         .------------<>--------   H   O   T   E   L   --------<>------------.",
	"",
	"",
	"_______   ________  ____      ____      ___   ___   ___ ________       .      _________ ___   ___ ________  _______",
	"\\##   \\   \\##    /  \\##/      \\##/      \\#\\   \\#\\   /   \\##    /      /#\\     /  ###  \\ \\#/   \\#/ \\##    /  \\##   \\",
	" ##    #   ##   '    ##        ##        ##    ##   |    ##   '       /##\\    '  ###  '  ##   ##   ##   '    ##    #",
	" ##    #   ##  /     ##        ##        \\#\\   \\#\\  /    ##  /       /  ##       ###     ##   ##   ##  /     ##    #",
	" ##___/    ##--|     ##        ##         ##  / ## |     ##--|       |  \\#\\      ###     ##---##   ##--|     ##___/",
	" ##   \\    ##  \\     ##        ##         \\#\\ | \\#\\/     ##  \\      /____##      ###     ##   ##   ##  \\     ## \\#\\",
	" ##    #   ##        ##        ##          ##/   ##      ##         |    \\#\\     ###     ##   ##   ##        ##  \\#\\",
	" ##    #   ##    .   ##    .   ##    .     \\#    \\#      ##    .   /      ##     ###     ##   ##   ##    .   ##   \\#\\",
	"/##___/   /##_____\\ /##_____\\ /##_____\\     V     V     /##_____\\ /_\\    /##\\   /###\\   /##\\ /##\\ /##_____\\ /##\\   \\##.",
]
const ITEMS := ["Start Game", "Join Game"]
## Same limits as the server's login and join checks.
const NAME_MAX := 32
const CODE_LEN := 8
const HEX := "0123456789ABCDEF"
## Unicode combining-mark blocks.
const COMBINING := [[0x0300, 0x036F], [0x1AB0, 0x1AFF], [0x1DC0, 0x1DFF], [0x20D0, 0x20FF], [0xFE20, 0xFE2F]]
## Width of the field labels ("Invite code").
const LABEL_W := 11

var player_name := ""
var code := ""
## 0 = Start Game, 1 = Join Game.
var selected := 0
## Typing goes to the invite code instead of the name.
var entering_code := false
var hint := ""
var blink_on := true

var _blink := Timer.new()
## Menu line index -> its rect, for mouse picks.
var _item_rects := {}


func _ready() -> void:
	mouse_filter = Control.MOUSE_FILTER_STOP
	_blink.wait_time = 0.53
	_blink.timeout.connect(func(): blink_on = not blink_on; queue_redraw())
	add_child(_blink)
	_blink.start()
	Cell.changed.connect(queue_redraw)
	resized.connect(queue_redraw)
	# Anchors don't reach a SubViewport's size; follow it by hand.
	get_viewport().size_changed.connect(_fit)
	_fit()


func _fit() -> void:
	position = Vector2.ZERO
	size = get_viewport_rect().size


## Shows the screen with a name already filled in.
func open(default_name: String) -> void:
	player_name = clean_name(default_name)
	code = ""
	selected = 0
	entering_code = false
	hint = ""
	visible = true
	queue_redraw()


## Letters, digits, spaces, hyphens and apostrophes; one space
## between words; at most NAME_MAX characters.
static func clean_name(s: String) -> String:
	var out := ""
	for ch in s:
		if allowed_in_name(ch) and not (ch == " " and (out.is_empty() or out.ends_with(" "))):
			out += ch
	return out.strip_edges().left(NAME_MAX)


static func allowed_in_name(ch: String) -> bool:
	# ß has no single-letter upper case here, so it's listed by hand.
	if ch in [" ", "-", "'", "ß"] or (ch >= "0" and ch <= "9"):
		return true
	# A letter has an upper and a lower case. That takes accented Latin,
	# Greek and Cyrillic, and leaves out symbols, marks and invisible
	# characters (and scripts without case, for now).
	# Combining marks are left out by range: U+0345 has an upper case
	# (U+0399) but isn't a letter. (A case round-trip test would also drop
	# real letters such as final sigma and dotless i.)
	if ch.length() != 1 or ch.to_upper() == ch.to_lower():
		return false
	var c := ch.unicode_at(0)
	for r in COMBINING:
		if c >= r[0] and c <= r[1]:
			return false
	return true


## Handles one key; returns true if the title used it.
func handle_key(k: InputEventKey) -> bool:
	if not k.pressed or k.ctrl_pressed or k.alt_pressed or k.meta_pressed:
		return false
	blink_on = true
	_blink.start()
	match k.keycode:
		KEY_UP:
			if not entering_code:
				selected = 0
		KEY_DOWN:
			if not entering_code:
				selected = 1
		KEY_TAB:
			if not entering_code:
				selected = 1 - selected
		KEY_ESCAPE:
			entering_code = false
			code = ""
			hint = ""
		KEY_BACKSPACE:
			if entering_code:
				code = code.left(-1)
			else:
				player_name = player_name.left(-1)
		KEY_ENTER, KEY_KP_ENTER:
			activate()
		_:
			if k.unicode < 32:
				return false
			type_char(String.chr(k.unicode))
	queue_redraw()
	return true


func type_char(ch: String) -> void:
	hint = ""
	if entering_code:
		ch = ch.to_upper()
		if ch in HEX and code.length() < CODE_LEN:
			code += ch
		return
	if player_name.length() >= NAME_MAX or not allowed_in_name(ch):
		return
	if ch == " " and (player_name.is_empty() or player_name.ends_with(" ")):
		return
	player_name += ch


## Pasted text goes into the field being typed into, a character at a time,
## through the same rules as typing.
func paste(text: String) -> void:
	for ch in text.strip_edges():
		type_char(ch)
	queue_redraw()


## The part of value that fits in room cells: its tail, so the end and the
## cursor after it stay on screen.
static func visible_tail(value: String, room: int) -> String:
	return value.right(room) if value.length() > room else value


## Enter: go, or ask for whatever is missing first.
func activate() -> void:
	var n := player_name.strip_edges()
	if n.is_empty():
		hint = "Type your name first."
	elif selected == 0:
		chosen.emit("start", n, "")
	elif not entering_code:
		entering_code = true
		hint = ""
	elif code.length() < CODE_LEN:
		hint = "An invite code is %d letters and digits." % CODE_LEN
	else:
		chosen.emit("join", n, code)
	queue_redraw()


func _gui_input(event: InputEvent) -> void:
	if event is InputEventMouseButton and event.pressed and event.button_index == MOUSE_BUTTON_LEFT:
		for i in _item_rects:
			if _item_rects[i].has_point(event.position):
				if selected != i:
					entering_code = false
				selected = i
				activate()
				accept_event()
				return


## The largest font size, up to the player's text size, at which the whole
## title (the wordmark plus ART.size() + 10 rows) fits in px.
static func fit_font_size(px: Vector2, wanted: int) -> int:
	var width := 0
	for l in ART:
		width = maxi(width, l.length())
	var font: Font = Cell.FONTS.regular
	var fs := wanted
	while fs > 6:
		var cw := font.get_char_size("M".unicode_at(0), fs).x
		var lh := ceilf(font.get_height(fs))
		if cw * (width + 2) <= px.x and lh * (ART.size() + 10) <= px.y:
			break
		fs -= 1
	return fs


func _draw() -> void:
	# The title always shows the full wordmark: if the player's text size
	# is too big for it, the title alone draws smaller.
	var font: Font = Cell.FONTS.regular
	var bold: Font = Cell.FONTS.bold
	var fsize := fit_font_size(size, Cell.font_size)
	var cell := Vector2(font.get_char_size("M".unicode_at(0), fsize).x, ceilf(font.get_height(fsize)))
	var cols := int(floor(size.x / cell.x))
	var rows := int(floor(size.y / cell.y))
	draw_rect(Rect2(Vector2.ZERO, size), DefaultStyle.BACKGROUND)
	var art := ART
	var art_w := 0
	for l in art:
		art_w = maxi(art_w, l.length())
	# Art, gap, two menu lines with a blank between, gap, name, code, hint.
	var gap := clampi((rows - art.size() - 8) / 3, 1, 4)
	var block_h := art.size() + gap + 3 + 2 + 3
	var top := maxi((rows - block_h) / 2, 0)
	var ascent := font.get_ascent(fsize)
	var at := func(col: int, row: int) -> Vector2:
		return Vector2(col * cell.x, row * cell.y + ascent)
	var line := func(text: String, row: int, color: Color, f: Font = font) -> void:
		var col := maxi((cols - text.length()) / 2, 0)
		draw_string(f, at.call(col, row), text, HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, color)

	var art_col := maxi((cols - art_w) / 2, 0)
	var head := DefaultStyle.FRAME.lightened(0.35)
	for i in art.size():
		var color: Color = head if i == 0 else Color("#f3d48b")
		draw_string(font, at.call(art_col, top + i), art[i], HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, color)

	var row := top + art.size() + gap
	_item_rects.clear()
	for i in ITEMS.size():
		var label: String = ITEMS[i]
		var text := ("> %s <" % label) if i == selected else label
		line.call(text, row, DefaultStyle.ACCENT if i == selected else DefaultStyle.FOREGROUND,
			bold if i == selected else font)
		var w := (label.length() + 4) * cell.x
		_item_rects[i] = Rect2((cols * cell.x - w) / 2.0, row * cell.y, w, cell.y)
		row += 2
	row += 1

	# The field being typed into gets the block cursor.
	var label_color := Color("#857c68")
	var name_w := maxi(clampi(cols - 16, 8, 20), player_name.length() + 1)
	var field_col := maxi((cols - (LABEL_W + 2 + name_w)) / 2, 0)
	# Lambdas capture by value, so the row is passed in.
	var field := func(label: String, value: String, width: int, active: bool, row: int) -> void:
		# A long value scrolls so its end and the cursor stay on screen.
		var room := maxi(cols - (field_col + LABEL_W + 2) - 1, 1)
		width = mini(width, room)
		var shown := visible_tail(value, room)
		# Labels right-aligned, values in one column under each other.
		var col := field_col
		draw_string(font, at.call(col + LABEL_W - label.length(), row), label, HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, label_color)
		var vcol := col + LABEL_W + 2
		draw_string(font, at.call(vcol, row), shown, HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, DefaultStyle.FOREGROUND)
		var rest := width - shown.length()
		if rest > 0:
			draw_string(font, at.call(vcol + shown.length(), row), "_".repeat(rest),
				HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, DefaultStyle.FRAME)
		if active and blink_on:
			var r := Rect2((vcol + shown.length()) * cell.x, row * cell.y, cell.x, cell.y)
			draw_rect(r, DefaultStyle.ACCENT)
	field.call("Your name", player_name, name_w, not entering_code, row)
	row += 1
	if entering_code:
		field.call("Invite code", code, CODE_LEN, true, row)
	row += 2
	var tip := hint
	if tip == "":
		tip = "Type the code from your host  ·  Enter to join  ·  Esc back" if entering_code \
			else "Type your name  ·  ↑↓ choose  ·  Enter"
	line.call(tip.left(cols), row, DefaultStyle.ACCENT if hint != "" else Color("#5f584a"))
