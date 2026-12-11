@tool
class_name TermFrame
extends Container
## Draws box characters around its child, with the title set into the top
## border: ┌─┤ WORLD ├───┐. Everything snaps to whole character cells.

@export var title := "":
	set(v):
		title = v
		queue_redraw()
@export var color := Color("#5d5546"):
	set(v):
		color = v
		queue_redraw()
@export var title_color := Color("#f0c95e"):
	set(v):
		title_color = v
		queue_redraw()
## Brightness added by pulse(), fading to zero.
var glow := 0.0:
	set(v):
		glow = v
		queue_redraw()

var font: Font
var font_size := 17
var cell := Vector2(10, 20)
var _tween: Tween


func set_metrics(f: Font, fsize: int, cell_size: Vector2) -> void:
	font = f
	font_size = fsize
	cell = cell_size
	queue_sort()
	queue_redraw()


## Brief flash of the border, for event feedback.
func pulse(strength := 1.0) -> void:
	if _tween:
		_tween.kill()
	glow = clampf(strength, 0.0, 1.0)
	_tween = create_tween()
	_tween.tween_property(self, "glow", 0.0, 0.9).set_trans(Tween.TRANS_SINE)


func cols() -> int:
	return int(floor(size.x / cell.x))


func rows() -> int:
	return int(floor(size.y / cell.y))


func inner_rect() -> Rect2:
	return Rect2(cell.x * 2, cell.y, maxf((cols() - 4) * cell.x, 0), maxf((rows() - 2) * cell.y, 0))


func _notification(what: int) -> void:
	match what:
		NOTIFICATION_SORT_CHILDREN:
			for c in get_children():
				if c is Control:
					fit_child_in_rect(c, inner_rect())
		NOTIFICATION_RESIZED:
			queue_redraw()


func _get_minimum_size() -> Vector2:
	return cell * Vector2(8, 4)


func _draw() -> void:
	if font == null:
		return
	var c := cols()
	var r := rows()
	if c < 4 or r < 2:
		return
	# 1px rules through the middle of the outer cells, so the frame lines up
	# with the character grid and has no gaps between rows.
	var col := color.lerp(title_color, glow * 0.8)
	var half := (cell / 2.0).floor() + Vector2(0.5, 0.5)
	var right := (c - 1) * cell.x + half.x
	var bottom := (r - 1) * cell.y + half.y
	var tl := Vector2(half.x, half.y)
	draw_polyline(PackedVector2Array([tl, Vector2(right, half.y), Vector2(right, bottom), Vector2(half.x, bottom), tl]), col, 1.0)
	if title == "":
		return
	# The title sits in the top border, between two short ticks: ┤ WORLD ├.
	# A title too long for the frame is shortened with an ellipsis.
	var t := title
	var room := c - 7
	if t.length() > room:
		t = t.substr(0, maxi(room - 1, 0)) + "…"
	var label := " %s " % t
	var x0 := cell.x * 2
	var x1 := x0 + cell.x * (label.length() + 1)
	var bg := DefaultStyle.BACKGROUND
	draw_rect(Rect2(x0 + half.x - 0.5, 0, x1 - x0, cell.y), bg)
	var tick := cell.y * 0.3
	for x in [x0 + half.x, x1 + half.x]:
		draw_line(Vector2(x, half.y - tick), Vector2(x, half.y + tick), col, 1.0)
	draw_string(font, Vector2(x0 + cell.x, font.get_ascent(font_size)), label,
		HORIZONTAL_ALIGNMENT_LEFT, -1, font_size, title_color.lerp(Color.WHITE, glow * 0.5))
