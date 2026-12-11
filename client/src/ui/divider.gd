class_name Divider
extends Control
## A 1px vertical rule centered in a one-cell-wide column.

var color := Color("#3a342b")


func _draw() -> void:
	var x := floorf(size.x / 2.0) + 0.5
	draw_line(Vector2(x, 0), Vector2(x, size.y), color, 1.0)
