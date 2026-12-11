extends Node
## Character-cell metrics. Layout is sized in cells, never in raw pixels.

signal changed

const FONTS := {
	"regular": preload("res://fonts/JetBrainsMonoNL-Regular.ttf"),
	"bold": preload("res://fonts/JetBrainsMonoNL-Bold.ttf"),
	"italic": preload("res://fonts/JetBrainsMonoNL-Italic.ttf"),
	"bold_italic": preload("res://fonts/JetBrainsMonoNL-BoldItalic.ttf"),
}

var font: Font = FONTS.regular
var font_size := 17
## Advance width and line height of one character, in pixels.
var size := Vector2.ONE


func _init() -> void:
	measure(font_size)


func measure(new_size: int) -> void:
	font_size = new_size
	size = Vector2(
		font.get_char_size("M".unicode_at(0), font_size).x,
		ceilf(font.get_height(font_size)))
	changed.emit()


func cols_to_px(cols: int) -> float:
	return cols * size.x


func rows_to_px(rows: int) -> float:
	return rows * size.y


func px_to_cols(px: float) -> int:
	return int(floor(px / size.x))


func px_to_rows(px: float) -> int:
	return int(floor(px / size.y))
