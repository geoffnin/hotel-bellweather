extends GutTest
## The title screen: name rules, picking Start or Join, and the invite code.

var t: TitleScreen
var picks: Array


func before_each():
	t = TitleScreen.new()
	add_child_autofree(t)
	t.open("Geoff")
	picks = []
	t.chosen.connect(func(choice, n, code): picks.append([choice, n, code]))


func key(code: Key, unicode := 0) -> void:
	var k := InputEventKey.new()
	k.pressed = true
	k.keycode = code
	k.unicode = unicode
	t.handle_key(k)


func typed(text: String) -> void:
	for ch in text:
		key(KEY_NONE, ch.unicode_at(0))


func test_names_keep_letters_digits_spaces_hyphens_apostrophes():
	assert_eq(TitleScreen.clean_name("  Zoë  O'Neil-2 "), "Zoë O'Neil-2")
	assert_eq(TitleScreen.clean_name("Maya says: [b]hi[/b]"), "Maya says bhib")
	var sneaky := "a" + String.chr(0x202e) + "b" + String.chr(0x200b) + "c"
	assert_eq(TitleScreen.clean_name(sneaky), "abc")
	assert_eq(TitleScreen.clean_name("x".repeat(40)).length(), TitleScreen.NAME_MAX)


func test_typing_edits_the_name_and_skips_symbols():
	key(KEY_BACKSPACE)
	typed(": [x]")
	assert_eq(t.player_name, "Geof x")


func test_enter_starts_with_the_name():
	key(KEY_ENTER)
	assert_eq(picks, [["start", "Geoff", ""]])


func test_no_name_no_start():
	t.open("")
	key(KEY_ENTER)
	assert_eq(picks, [])
	assert_string_contains(t.hint, "name")


func test_join_asks_for_a_full_code():
	key(KEY_DOWN)
	key(KEY_ENTER)
	assert_true(t.entering_code)
	typed("ab12-zz")
	assert_eq(t.code, "AB12")
	key(KEY_ENTER)
	assert_eq(picks, [])
	typed("cd34")
	key(KEY_ENTER)
	assert_eq(picks, [["join", "Geoff", "AB12CD34"]])


func test_escape_leaves_the_code():
	key(KEY_DOWN)
	key(KEY_ENTER)
	typed("ab")
	key(KEY_ESCAPE)
	assert_false(t.entering_code)
	assert_eq(t.code, "")


func test_the_full_wordmark_always_fits():
	var view := Vector2(1280, 800)
	assert_eq(TitleScreen.fit_font_size(view, 17), 17)
	var big := TitleScreen.fit_font_size(view, 200)
	assert_lt(big, 200)
	var width := 0
	for l in TitleScreen.ART:
		width = maxi(width, l.length())
	var font: Font = Cell.FONTS.regular
	assert_lte(font.get_char_size("M".unicode_at(0), big).x * (width + 2), view.x)


func test_a_long_name_scrolls_to_keep_the_cursor_visible():
	t.size = Vector2(Cell.cols_to_px(40), Cell.rows_to_px(14))
	t.open("x".repeat(31) + "y")
	t.queue_redraw()
	await wait_process_frames(1)
	assert_eq(t.player_name.length(), 32)  # the value itself is kept whole
	var shown := TitleScreen.visible_tail(t.player_name, 26)
	assert_eq(shown.length(), 26)
	assert_true(shown.ends_with("y"))
	assert_eq(TitleScreen.visible_tail("Geoff", 26), "Geoff")


func test_paste_goes_through_the_field_rules():
	t.open("")
	t.paste("  Maya: [hi]\n")
	assert_eq(t.player_name, "Maya hi")
	key(KEY_DOWN)
	key(KEY_ENTER)
	t.paste("ab12cd34ef")
	assert_eq(t.code, "AB12CD34")


func test_letters_by_script_and_no_combining_marks():
	for ch in ["a", "Z", "é", "Ñ", "ß", "λ", "Ω", "ς", "ı", "ж", "Я"]:
		assert_true(TitleScreen.allowed_in_name(ch), ch)
	for cp in [0x0345, 0x0301, 0x200B, 0x202E, 0x5B, 0x3A]:
		assert_false(TitleScreen.allowed_in_name(String.chr(cp)), "U+%04X" % cp)
	assert_eq(TitleScreen.clean_name("A" + String.chr(0x0345)), "A")
	assert_eq(TitleScreen.clean_name("Νίκος"), "Νίκος")
