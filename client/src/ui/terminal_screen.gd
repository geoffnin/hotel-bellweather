class_name TerminalScreen
extends Control
## The first screen: a pretend terminal. You log in with your name, then the
## server's worlds are programs in your home directory.
##
##   ls / list            the worlds you can start
##   run WORLD / start WORLD / ./WORLD / WORLD   start a new game of it
##   join CODE            join a friend's game by its invite code
##   help, clear, whoami, logout
##
## Up/Down walk the command history, Tab completes a command or world, Esc
## clears the line. The screen never talks to a server itself: main.gd
## listens to its signals and feeds back worlds and messages.

## Enter on the login line.
signal logged_in(player_name: String)
## run WORLD, with the world's id.
signal run_world(world_id: String, log: bool)
## join CODE, with a full code.
signal join_game(code: String)
## logout: back to the login line.
signal logged_out

const ENGINE_NAME := "Bells"
const COMMANDS := ["clear", "help", "join", "list", "logout", "logs", "ls", "run", "start", "whoami"]
## Same limits as the server's login and join checks.
const NAME_MAX := 32
const CODE_LEN := 8
## A game's own code is hex; an online code (from the relay) uses letters too.
const CODE_CHARS := "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
## Unicode combining-mark blocks.
const COMBINING := [[0x0300, 0x036F], [0x1AB0, 0x1AFF], [0x1DC0, 0x1DFF], [0x20D0, 0x20FF], [0xFE20, 0xFE2F]]
const MAX_LINES := 500
const PAD := 1

const OUT := Color("#d6ccb4")
const DIM := Color("#857c68")
const ERR := Color("#e98a78")
const PROGRAM := Color("#a8d08a")
const HEAD := Color("#f3d48b")

## The command the update screen typed to start the game, with its prompt,
## shown once above the banner so the terminal carries on from there.
static var launched_by := ""
static var launched_by_prompt := ""

## "login" (typing a name) or "shell" (typing commands).
var phase := "login"
var player_name := ""
## The line being typed.
var line := ""
## The host shown in the prompt.
var host := "bells"
## [{id, name}] from the server, or [] while still connecting.
var worlds: Array = []
## Waiting for a game to start or join; typing is held until it answers.
var busy := false
var blink_on := true
## Each line is [[text, color, bold], ...].
var lines: Array = []

var _history: Array[String] = []
var _history_at := 0
var _blink := Timer.new()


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


## Shows the login line with a name already filled in.
func open(default_name: String) -> void:
	lines.clear()
	phase = "login"
	busy = false
	worlds = []
	line = clean_name(default_name)
	if launched_by != "":
		_say([[launched_by_prompt, HEAD, true], [launched_by, OUT, false]])
		launched_by = ""
	_say([["%s %s  tty1" % [ENGINE_NAME, version()], HEAD, true]])
	_say([])
	visible = true
	queue_redraw()


## The client build running: the downloaded one, or the one in the
## executable.
static func version() -> String:
	var up: Node = (Engine.get_main_loop() as SceneTree).root.get_node_or_null("Updater")
	if up != null:
		return up.build()
	return str(ProjectSettings.get_setting("application/config/version", "0.0.0"))


## The prompt before the typed line.
func prompt() -> String:
	if phase == "login":
		return "login: "
	return "%s@%s:~$ " % [player_name.to_lower().replace(" ", "-"), host]


## Prints one plain line (wrapped to the screen when drawn).
func print_line(text: String, color := OUT) -> void:
	for l in text.split("\n"):
		_say([[l, color, false]])


## A message from the server while the terminal is up: system notes and
## errors print; an error also ends a run or join that was waiting.
func show_message(msg: Dictionary) -> void:
	if str(msg.get("stream", "")) != "command":
		return
	var kind := str(msg.get("kind", ""))
	var text := str(msg.get("text", ""))
	if text == "" or not kind in ["system", "error"]:
		return
	print_line(text, ERR if kind == "error" else DIM)
	if kind == "error":
		busy = false
	queue_redraw()


## The server's worlds arrived (or changed).
func set_worlds(list: Array) -> void:
	worlds = list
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
	# (U+0399) but isn't a letter.
	if ch.length() != 1 or ch.to_upper() == ch.to_lower():
		return false
	var c := ch.unicode_at(0)
	for r in COMBINING:
		if c >= r[0] and c <= r[1]:
			return false
	return true


## An invite code as typed ("ab12-cd34") made plain ("AB12CD34"); "" if it
## isn't CODE_LEN letters and digits once dashes and spaces are gone.
static func clean_code(s: String) -> String:
	var c := s.to_upper().replace("-", "").replace(" ", "")
	if c.length() != CODE_LEN:
		return ""
	for ch in c:
		if not ch in CODE_CHARS:
			return ""
	return c


## Handles one key; returns true if the terminal used it.
func handle_key(k: InputEventKey) -> bool:
	if not k.pressed or k.alt_pressed or k.meta_pressed:
		return false
	if k.ctrl_pressed:
		match k.keycode:
			KEY_L:
				if phase == "shell":
					lines.clear()
			KEY_U, KEY_C:
				line = ""
			_:
				return false
		queue_redraw()
		return true
	blink_on = true
	_blink.start()
	match k.keycode:
		KEY_ESCAPE:
			line = ""
		KEY_BACKSPACE:
			line = line.left(-1)
		KEY_UP:
			_walk_history(-1)
		KEY_DOWN:
			_walk_history(1)
		KEY_TAB:
			line = complete(line)
		KEY_ENTER, KEY_KP_ENTER:
			enter()
		_:
			if k.unicode < 32:
				return false
			type_char(String.chr(k.unicode))
	queue_redraw()
	return true


func type_char(ch: String) -> void:
	if busy:
		return
	if phase == "login":
		if line.length() >= NAME_MAX or not allowed_in_name(ch):
			return
		if ch == " " and (line.is_empty() or line.ends_with(" ")):
			return
	elif line.length() >= 200:
		return
	line += ch


## Pasted text goes into the line a character at a time, through the same
## rules as typing.
func paste(text: String) -> void:
	for ch in text.strip_edges():
		if ch != "\n" and ch != "\r":
			type_char(ch)
	queue_redraw()


func _walk_history(step: int) -> void:
	if phase != "shell" or _history.is_empty():
		return
	_history_at = clampi(_history_at + step, 0, _history.size())
	line = _history[_history_at] if _history_at < _history.size() else ""


## Completes the first word as a command, or a run/start word as a world.
func complete(text: String) -> String:
	if phase != "shell":
		return text
	var parts := text.split(" ")
	if parts.size() == 1:
		var m := _only_match(parts[0], COMMANDS + _world_ids())
		return m + " " if m != "" else text
	if parts.size() == 2 and parts[0].to_lower() in ["run", "start"]:
		var m := _only_match(parts[1], _world_ids())
		return parts[0] + " " + m if m != "" else text
	return text


func _world_ids() -> Array:
	return worlds.map(func(w): return str(w.get("id", "")))


static func _only_match(prefix: String, options: Array) -> String:
	if prefix == "":
		return ""
	var found := ""
	for o in options:
		if str(o).begins_with(prefix.to_lower()):
			if found != "":
				return ""
			found = str(o)
	return found


## Enter: log in, or run the typed command.
func enter() -> void:
	if busy:
		return
	if phase == "login":
		var n := line.strip_edges()
		_say([["login: ", OUT, false], [n, OUT, false]])
		if n.is_empty():
			return
		player_name = n
		line = ""
		phase = "shell"
		print_line("Welcome, %s." % n)
		print_line("Your worlds are programs here. ls lists them, run NAME starts one, join CODE joins a friend's game.", DIM)
		print_line("")
		logged_in.emit(n)
		return
	var text := line.strip_edges()
	_say([[prompt(), HEAD, true], [line, OUT, false]])
	line = ""
	if text != "" and (_history.is_empty() or _history[-1] != text):
		_history.append(text)
	_history_at = _history.size()
	run_command(text)


## Runs one command line.
func run_command(text: String) -> void:
	var words := text.split(" ", false)
	if words.is_empty():
		return
	var verb := words[0].to_lower()
	var rest := text.substr(text.find(words[0]) + words[0].length()).strip_edges()
	match verb:
		"ls", "list", "dir":
			_list()
		"run", "start":
			if rest == "":
				print_line("usage: %s WORLD [--log]   (ls lists them)" % verb, ERR)
			else:
				_run(verb, rest)
		"join":
			_join(rest)
		"help", "?":
			_help()
		"clear", "cls":
			lines.clear()
		"whoami":
			print_line(player_name)
		"logs":
			_logs()
		"logout", "exit":
			logged_out.emit()
			open(player_name)
		_:
			# A world's own name runs it, like a program: hotel or ./hotel.
			if NetServer.pick_world(worlds, verb.trim_prefix("./")) != "" and not verb.is_valid_int():
				_run("run", text.trim_prefix("./"))
			elif verb.begins_with("./"):
				print_line("%s: no such file or directory" % verb, ERR)
			else:
				print_line("%s: command not found  (try help)" % verb, ERR)


func _list() -> void:
	if worlds.is_empty():
		print_line("Still connecting to %s…" % host, DIM)
		return
	var w := 0
	for x in worlds:
		w = maxi(w, str(x.get("id", "")).length())
	for x in worlds:
		var id := str(x.get("id", ""))
		_say([[id.rpad(w + 4), PROGRAM, true], [str(x.get("name", id)), DIM, false]])


## run WORLD starts a game; run WORLD --log starts one that writes a log
## of everything that happens in it (see logs).
func _run(verb: String, rest: String) -> void:
	var words := Array(rest.split(" ", false))
	var log := words.has("--log")
	words.erase("--log")
	var name := " ".join(words)
	if name == "":
		print_line("usage: %s WORLD [--log]   (ls lists them)" % verb, ERR)
		return
	if worlds.is_empty():
		print_line("%s: still connecting to %s…" % [verb, host], ERR)
		return
	var id := NetServer.pick_world(worlds, name.trim_prefix("./"))
	if id == "":
		print_line("%s: %s: no such world  (ls lists them)" % [verb, name], ERR)
		return
	for x in worlds:
		if str(x.get("id", "")) == id:
			print_line(("Starting %s, with a game log…" if log else "Starting %s…") % str(x.get("name", id)), DIM)
	busy = true
	run_world.emit(id, log)


func _join(rest: String) -> void:
	if rest == "":
		print_line("usage: join CODE   (the invite code from your host)", ERR)
		return
	var code := clean_code(rest)
	if code == "":
		print_line("join: an invite code is %d letters and digits, like 3FA9C210" % CODE_LEN, ERR)
		return
	print_line("Joining game %s…" % code, DIM)
	busy = true
	join_game.emit(code)


## Shows where games on this computer write their logs, and opens the
## folder, so a log can be sent on after a game.
func _logs() -> void:
	var dir := LocalServer.log_dir()
	DirAccess.make_dir_recursive_absolute(dir)
	print_line("Game logs are in %s" % dir)
	print_line("A game this computer hosts, started with run WORLD --log, writes one file there.", DIM)
	print_line("A game on another server keeps its log on that server.", DIM)
	if OS.has_feature("pc") and DisplayServer.get_name() != "headless":
		OS.shell_open(dir)


func _help() -> void:
	for row in [
		["ls, list", "list the worlds"],
		["run WORLD", "start a new game of a world (or start WORLD, or ./WORLD)"],
		["  --log", "and have the game write a log (see logs)"],
		["join CODE", "join a friend's game with their invite code"],
		["whoami", "your name"],
		["logs", "open the folder of game logs"],
		["clear", "clear the screen"],
		["logout", "change your name"],
	]:
		_say([[row[0].rpad(12), PROGRAM, true], [row[1], DIM, false]])


func _say(segs: Array) -> void:
	lines.append(segs)
	if lines.size() > MAX_LINES:
		lines = lines.slice(lines.size() - MAX_LINES)
	queue_redraw()


## Splits a line's segments into rows of at most cols characters.
static func wrap_line(segs: Array, cols: int) -> Array:
	var rows: Array = [[]]
	var used := 0
	for s in segs:
		var text: String = s[0]
		while true:
			var room := cols - used
			if text.length() <= room:
				if text != "":
					rows[-1].append([text, s[1], s[2]])
				used += text.length()
				break
			rows[-1].append([text.left(room), s[1], s[2]])
			text = text.substr(room)
			rows.append([])
			used = 0
	return rows


func _draw() -> void:
	var font: Font = Cell.FONTS.regular
	var bold: Font = Cell.FONTS.bold
	var fsize := Cell.font_size
	var cell := Cell.size
	var cols := maxi(int(floor(size.x / cell.x)) - PAD * 2, 10)
	var rows := maxi(int(floor(size.y / cell.y)) - PAD * 2, 3)
	draw_rect(Rect2(Vector2.ZERO, size), DefaultStyle.BACKGROUND)
	var screen: Array = []
	for l in lines:
		screen.append_array(wrap_line(l, cols))
	var typed: Array = wrap_line([[prompt(), HEAD if phase == "shell" else OUT, phase == "shell"], [line, OUT, false]], cols)
	if busy:
		typed = []
	var cursor_row: int = screen.size() + typed.size() - 1
	screen.append_array(typed)
	var first := maxi(screen.size() - rows, 0)
	var ascent := font.get_ascent(fsize)
	for r in range(first, screen.size()):
		var col := 0
		var y := (r - first + PAD) * cell.y
		for s in screen[r]:
			draw_string(bold if s[2] else font, Vector2((col + PAD) * cell.x, y + ascent), s[0],
				HORIZONTAL_ALIGNMENT_LEFT, -1, fsize, s[1])
			col += s[0].length()
		if r == cursor_row and blink_on and not busy:
			draw_rect(Rect2((col + PAD) * cell.x, y, cell.x, cell.y), DefaultStyle.ACCENT)
