@tool
class_name TermFrame
extends Container
## A pane: a title in its top row and, instead of a box, a single rule on
## the sides that face another pane. Everything snaps to whole character
## cells.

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
## Draw a dividing rule down the right edge / along the bottom edge.
@export var rule_right := false:
	set(v):
		rule_right = v
		queue_redraw()
@export var rule_bottom := false:
	set(v):
		rule_bottom = v
		queue_redraw()
## Pixels the bottom rule runs past the right edge, to meet a divider.
var rule_bleed := 0.0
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


## Brief flash of the title and rules, for event feedback.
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
	return Rect2(cell.x, cell.y, maxf((cols() - 2) * cell.x, 0), maxf((rows() - 2) * cell.y, 0))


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
	# No box: a 1px rule through the middle of the outer cell on the sides
	# that face another pane, matching the column divider.
	var col := color.lerp(title_color, glow * 0.8)
	var half := (cell / 2.0).floor() + Vector2(0.5, 0.5)
	var right := (c - 1) * cell.x + half.x
	var bottom := (r - 1) * cell.y + half.y
	if rule_right:
		draw_line(Vector2(right, 0), Vector2(right, bottom if rule_bottom else size.y), col, 1.0)
	if rule_bottom:
		draw_line(Vector2(0, bottom), Vector2(size.x + rule_bleed, bottom), col, 1.0)
	if title == "":
		return
	# The title is a quiet heading in the top row. One too long for the pane
	# is shortened with an ellipsis.
	var t := title
	var room := c - 3
	if t.length() > room:
		t = t.substr(0, maxi(room - 1, 0)) + "…"
	draw_string(font, Vector2(cell.x, font.get_ascent(font_size)), t,
		HORIZONTAL_ALIGNMENT_LEFT, -1, font_size, title_color.lerp(Color.WHITE, glow * 0.5))
