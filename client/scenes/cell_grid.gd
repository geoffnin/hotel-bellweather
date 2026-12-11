extends Control
## Milestone 0 check: an 80x25 grid of characters, each drawn on its own at
## its cell position, framed with box-drawing characters. If the font's cell
## metrics are right, every column lines up and the frame closes exactly.

const COLS := 80
const ROWS := 25


func _ready() -> void:
	Cell.measure(Settings.text_size)
	custom_minimum_size = Cell.size * Vector2(COLS, ROWS)


func _draw() -> void:
	draw_rect(Rect2(Vector2.ZERO, size), DefaultStyle.BACKGROUND)
	var font := Cell.font
	var fs := Cell.font_size
	var asc := font.get_ascent(fs)
	var fill := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ.,;:!?#@[]{}░▒▓█"
	for r in ROWS:
		for c in COLS:
			var ch := ""
			if r == 0:
				ch = "┌" if c == 0 else ("┐" if c == COLS - 1 else "─")
			elif r == ROWS - 1:
				ch = "└" if c == 0 else ("┘" if c == COLS - 1 else "─")
			elif c == 0 or c == COLS - 1:
				ch = "│"
			elif r == 2:
				ch = str((c / 10) % 10) if c % 10 == 0 else ("|" if c % 5 == 0 else "·")
			elif r > 3:
				ch = fill[(r * 7 + c) % fill.length()]
			var col := DefaultStyle.ACCENT if (r == 0 or r == ROWS - 1 or c == 0 or c == COLS - 1) else DefaultStyle.FOREGROUND
			if ch != "":
				draw_char(font, Vector2(c * Cell.size.x, r * Cell.size.y + asc), ch, fs, col)
	# Row 1: the same text drawn as one string. It must end exactly where the
	# per-cell row above ends.
	var label := "│ 80x25 cells of %dx%d px. This row is one string; the rows below are drawn cell by cell." % [Cell.size.x, Cell.size.y]
	draw_string(font, Vector2(0, Cell.size.y + asc), label.substr(0, COLS - 1), HORIZONTAL_ALIGNMENT_LEFT, -1, fs, DefaultStyle.ACCENT)
