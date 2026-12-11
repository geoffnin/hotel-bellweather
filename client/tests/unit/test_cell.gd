extends GutTest
## Milestone 0: the font is monospace across letters and box-drawing
## characters, so an 80x25 grid lines up exactly.

const CellScript := preload("res://src/core/cell.gd")


func test_every_grid_character_has_the_cell_advance():
	var cell: Node = autofree(CellScript.new())
	cell.measure(17)
	var chars := "ABCabc0123 .,;:!?@#[]{}─│┌┐└┘├┤┬┴┼═║╔╗╚╝░▒▓█"
	for ch in chars:
		var adv: float = cell.font.get_char_size(ch.unicode_at(0), 17).x
		assert_almost_eq(adv, cell.size.x, 0.01, "advance of %s" % ch)


func test_80_columns_measure_80_cells():
	var cell: Node = autofree(CellScript.new())
	for fsize in [12, 17, 24]:
		cell.measure(fsize)
		var line := "┌" + "─".repeat(78) + "┐"
		var w: float = cell.font.get_string_size(line, HORIZONTAL_ALIGNMENT_LEFT, -1, fsize).x
		assert_almost_eq(w, cell.cols_to_px(80), 0.5)
		assert_eq(cell.px_to_cols(cell.cols_to_px(80)), 80)
		assert_eq(cell.px_to_rows(cell.rows_to_px(25)), 25)
