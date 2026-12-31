extends GutTest
## The terminal screen: logging in, ls, run/start, join, and the name rules.

const WORLDS := [{"id": "hotel", "name": "Hotel Bellweather"}, {"id": "kings-road", "name": "The King's Road"}]

var t: TerminalScreen
var events: Array


func before_each():
	t = TerminalScreen.new()
	add_child_autofree(t)
	t.open("Geoff")
	events = []
	t.logged_in.connect(func(n): events.append(["login", n]))
	t.run_world.connect(func(id, log): events.append(["run", id, "log"] if log else ["run", id]))
	t.join_game.connect(func(code): events.append(["join", code]))


func key(code: Key, unicode := 0, ctrl := false) -> void:
	var k := InputEventKey.new()
	k.pressed = true
	k.keycode = code
	k.unicode = unicode
	k.ctrl_pressed = ctrl
	t.handle_key(k)


func typed(text: String) -> void:
	for ch in text:
		key(KEY_NONE, ch.unicode_at(0))


## Logs in and gets the worlds, as main.gd does once connected.
func shell() -> void:
	key(KEY_ENTER)
	t.set_worlds(WORLDS)
	events.clear()


func command(text: String) -> void:
	typed(text)
	key(KEY_ENTER)


## The screen's text, one string per line.
func screen() -> String:
	var out := []
	for l in t.lines:
		out.append("".join(l.map(func(s): return s[0])))
	return "\n".join(out)


func test_enter_logs_in_with_the_filled_in_name():
	key(KEY_ENTER)
	assert_eq(events, [["login", "Geoff"]])
	assert_eq(t.phase, "shell")
	assert_eq(t.prompt(), "geoff@bells:~$ ")


func test_no_name_no_login():
	t.open("")
	key(KEY_ENTER)
	assert_eq(events, [])
	assert_eq(t.phase, "login")


func test_typing_the_name_skips_symbols():
	key(KEY_BACKSPACE)
	typed(": [x]")
	key(KEY_ENTER)
	assert_eq(events, [["login", "Geof x"]])


func test_ls_and_list_show_the_worlds():
	shell()
	command("ls")
	assert_string_contains(screen(), "hotel ")
	assert_false(screen().contains("*"), "world names are plain, with no * after them")
	assert_string_contains(screen(), "The King's Road")
	t.lines.clear()
	command("list")
	assert_string_contains(screen(), "kings-road")


func test_ls_before_the_worlds_arrive_says_so():
	key(KEY_ENTER)
	command("ls")
	assert_string_contains(screen(), "Still connecting")


func test_run_and_start_start_a_world_by_id_name_or_number():
	shell()
	command("run hotel")
	assert_eq(events, [["run", "hotel"]])
	assert_true(t.busy)
	for line in ["start the king's road", "run 2", "./kings-road", "kings-road"]:
		t.busy = false
		events.clear()
		command(line)
		assert_eq(events, [["run", "kings-road"]], line)


func test_run_with_log_asks_for_a_game_log():
	shell()
	for line in ["run hotel --log", "start --log hotel", "./hotel --log"]:
		t.busy = false
		events.clear()
		command(line)
		assert_eq(events, [["run", "hotel", "log"]], line)
	assert_string_contains(screen(), "with a game log")
	t.busy = false
	events.clear()
	command("run --log")
	assert_eq(events, [])
	assert_string_contains(screen(), "usage: run WORLD [--log]")


func test_unknown_world_and_command():
	shell()
	command("run castle")
	command("rm -rf /")
	command("run")
	assert_eq(events, [])
	assert_string_contains(screen(), "castle: no such world")
	assert_string_contains(screen(), "rm: command not found")
	assert_string_contains(screen(), "usage: run WORLD")


func test_join_takes_a_full_code():
	shell()
	command("join ab12")
	assert_eq(events, [])
	assert_string_contains(screen(), "invite code")
	command("join ab12-cd34")
	assert_eq(events, [["join", "AB12CD34"]])


func test_typing_waits_while_a_game_starts_and_an_error_frees_it():
	shell()
	command("run hotel")
	typed("ls")
	assert_eq(t.line, "")
	t.show_message({"stream": "command", "kind": "error", "text": "No game has that code."})
	assert_false(t.busy)
	assert_string_contains(screen(), "No game has that code.")


func test_world_text_from_the_server_stays_off_the_terminal():
	shell()
	t.show_message({"stream": "world", "kind": "room", "text": "The lobby"})
	assert_false(screen().contains("The lobby"))


func test_tab_completes_commands_and_worlds():
	shell()
	typed("wh")
	key(KEY_TAB)
	assert_eq(t.line, "whoami ")
	t.line = "run k"
	key(KEY_TAB)
	assert_eq(t.line, "run kings-road")
	t.line = "l"  # ls, list, logout: no single match
	key(KEY_TAB)
	assert_eq(t.line, "l")


func test_history_and_clear():
	shell()
	command("whoami")
	command("ls")
	key(KEY_UP)
	assert_eq(t.line, "ls")
	key(KEY_UP)
	assert_eq(t.line, "whoami")
	key(KEY_DOWN)
	key(KEY_DOWN)
	assert_eq(t.line, "")
	command("clear")
	assert_eq(t.lines, [])


func test_logs_names_the_folder_of_game_logs():
	shell()
	command("logs")
	assert_string_contains(screen(), "Game logs are in %s" % LocalServer.log_dir())
	assert_string_ends_with(LocalServer.log_dir(), "game-logs")
	assert_true(DirAccess.dir_exists_absolute(LocalServer.log_dir()), "the folder is made if it isn't there")


func test_logout_goes_back_to_the_login_line():
	shell()
	command("logout")
	assert_eq(t.phase, "login")
	assert_eq(t.line, "Geoff")


func test_long_lines_wrap():
	var rows := TerminalScreen.wrap_line([["abcdef", Color.WHITE, false], ["ghij", Color.RED, true]], 4)
	assert_eq(rows.size(), 3)
	assert_eq(rows[1], [["ef", Color.WHITE, false], ["gh", Color.RED, true]])


func test_paste_goes_through_the_line_rules():
	t.open("")
	t.paste("  Maya: [hi]\n")
	assert_eq(t.line, "Maya hi")


func test_codes_are_cleaned():
	assert_eq(TerminalScreen.clean_code("3fa9 c210"), "3FA9C210")
	assert_eq(TerminalScreen.clean_code("3fa9-c21"), "")
	assert_eq(TerminalScreen.clean_code("3fa9c21!"), "")
	assert_eq(TerminalScreen.clean_code("bell-7kq9"), "BELL7KQ9", "online codes use letters")


func test_names_keep_letters_digits_spaces_hyphens_apostrophes():
	assert_eq(TerminalScreen.clean_name("  Zoë  O'Neil-2 "), "Zoë O'Neil-2")
	assert_eq(TerminalScreen.clean_name("Maya says: [b]hi[/b]"), "Maya says bhib")
	var sneaky := "a" + String.chr(0x202e) + "b" + String.chr(0x200b) + "c"
	assert_eq(TerminalScreen.clean_name(sneaky), "abc")
	assert_eq(TerminalScreen.clean_name("x".repeat(40)).length(), TerminalScreen.NAME_MAX)


func test_letters_by_script_and_no_combining_marks():
	for ch in ["a", "Z", "é", "Ñ", "ß", "λ", "Ω", "ς", "ı", "ж", "Я"]:
		assert_true(TerminalScreen.allowed_in_name(ch), ch)
	for cp in [0x0345, 0x0301, 0x200B, 0x202E, 0x5B, 0x3A]:
		assert_false(TerminalScreen.allowed_in_name(String.chr(cp)), "U+%04X" % cp)
	assert_eq(TerminalScreen.clean_name("A" + String.chr(0x0345)), "A")


func _line(i: int) -> String:
	return "".join(t.lines[i].map(func(seg): return seg[0]))


func test_banner_shows_the_running_build():
	assert_eq(_line(0), "Bells %s  tty1" % TerminalScreen.version())


func test_the_command_that_started_the_game_shows_once_above_the_banner():
	TerminalScreen.launched_by_prompt = "geoff@bells:~$ "
	TerminalScreen.launched_by = "bells start"
	t.open("Geoff")
	assert_eq(_line(0), "geoff@bells:~$ bells start")
	assert_string_starts_with(_line(1), "Bells ")
	t.open("Geoff")
	assert_string_starts_with(_line(0), "Bells ", "not again after a logout")
