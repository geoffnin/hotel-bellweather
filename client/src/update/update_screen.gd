extends Control
## The first screen: checks for a newer client build, downloads it, and
## restarts into it. Then the main scene. Patchable, like everything outside
## boot/: a later build can restyle this screen or change the flow.
##
## It looks like a terminal running a package manager: `bells update` prints
## its steps after "==>", lists the outdated packages (the game packs and
## this computer's server), draws a bar of #s for each download and ends with
## the release notes.
##
## Starting up, nothing is lost by restarting, so a newer build always
## installs right away. With updates off (in the editor, or no update key)
## it goes straight to the main scene.

const MAIN_SCENE := "res://main.tscn"
const SCREEN_SHADER := preload("res://shaders/screen.gdshader")
## The terminal's colours (TerminalScreen), plus blue step arrows.
const BG := Color("#100e0b")
const OUT := Color("#d6ccb4")
const DIM := Color("#857c68")
const HEAD := Color("#f3d48b")
const OK_COLOR := Color("#a8d08a")
const ERROR_COLOR := Color("#e98a78")
const ARROW := Color("#7fb0d8")
const FONT_SIZE := 17
const PAD := Vector2(9, 21)
## Characters of a download bar, before its percentage.
const BAR_COLS := 64

## Off in tests: stay on this screen instead of changing scene or restarting.
@export var autostart := true

## Made in _ready unless a test sets one first.
var client: UpdateClient
## One HBoxContainer of labels per printed line.
var log_box := VBoxContainer.new()
## "checking", "current", "downloading", "restarting", "failed", "new download"
var phase := ""
var _font: Font = load("res://fonts/JetBrainsMonoNL-Regular.ttf")
var _bold: Font = load("res://fonts/JetBrainsMonoNL-Bold.ttf")
## The bar of the file downloading now.
var _bar: Label
## The shell prompt before a typed command.
var prompt := "guest@bells:~$ "
## Bytes downloaded by this run, for the summary line.
var _downloaded := 0


func _ready() -> void:
	set_anchors_preset(Control.PRESET_FULL_RECT)
	if client == null:
		client = UpdateClient.new()
	add_child(client)
	if autostart and not client.updater.enabled():
		print("Updates off: %s" % client.updater.disabled_reason)
		_go_main.call_deferred()
		return
	_build_ui()
	client.fetching.connect(_on_fetching)
	client.file_progress.connect(_on_file_progress)
	client.verified.connect(_on_verified)
	client.unpacking.connect(func(_file): step("Installing server"))
	if autostart:
		run()


## The whole flow. Returns the phase it ended in.
func run() -> String:
	phase = "checking"
	step("Checking for updates")
	var checked := await client.check()
	if checked.has("error"):
		return await _fail(check_failure(checked.error))
	var m: Dictionary = checked.manifest
	show_checked(m)
	if not client.is_newer(m):
		phase = "current"
		say([["Already up-to-date: ", OUT, false], [client.updater.build(), HEAD, true]])
		if autostart:
			await get_tree().create_timer(0.6).timeout
			await start_game()
		return phase
	show_update(m)
	if client.needs_new_download(m):
		phase = "new download"
		say([["Error: ", ERROR_COLOR, true], ["%s needs a new download of the client." % m.build, OUT, false]])
		say([["Press Enter to open the download page, or Esc to play %s." % client.updater.build(), DIM, false]])
		return phase
	phase = "downloading"
	var err := await client.download(m)
	if err != "":
		return await _fail("Couldn't download the update: %s." % err)
	if not client.updater.install(m):
		return await _fail("Couldn't save the update in the user data folder.")
	show_notes(m)
	phase = "restarting"
	step("Restarting into %s" % m.build)
	say([["✓ ", OK_COLOR, true], ["bells %s installed" % m.build, OUT, true], [" (%s downloaded)" % megabytes(_downloaded), DIM, false]])
	if autostart:
		await get_tree().create_timer(1.2).timeout
		var args := OS.get_cmdline_args()
		var user_args := OS.get_cmdline_user_args()
		if not user_args.is_empty():
			args += PackedStringArray(["--"]) + user_args
		OS.set_restart_on_exit(true, args)
		get_tree().quit()
	return phase


## Says where the signed manifest of `m` came from.
func show_checked(m: Dictionary) -> void:
	var host := client.manifest_url.get_slice("://", 1).get_slice("/", 0)
	say([["✓ ", OK_COLOR, true], ["signed manifest for %s from %s" % [m.build, host], DIM, false]])


## Lists the packages of `m`: the outdated ones with old and new build, then
## the ones already on disk.
func show_update(m: Dictionary) -> void:
	var pkgs := client.packages(m)
	var outdated := pkgs.filter(func(p): return not p.have)
	var width := 0
	for p in pkgs:
		width = maxi(width, p.name.length())
	if not outdated.is_empty():
		step("Upgrading %d outdated package%s:" % [outdated.size(), "" if outdated.size() == 1 else "s"])
		for p in outdated:
			say([[p.name.rpad(width + 2), OUT, true], [client.updater.build(), DIM, false], [" -> ", OUT, false], [str(m.build), OK_COLOR, true], ["  %s" % megabytes(p.size) + ("  " + ServerBundle.platform() if p.name == "server" else ""), DIM, false]])
	for p in pkgs:
		if p.have:
			say([["Notice: ", ARROW, true], ["%s is already up-to-date, skipping" % p.name, DIM, false]])


## Prints what's new in `m`.
func show_notes(m: Dictionary) -> void:
	if m.notes.is_empty():
		return
	step("Release notes for %s" % m.build)
	for n in m.notes:
		say([["  • ", HEAD, false], [str(n), OUT, false]])


## Prints a "==> title" step line.
func step(title: String) -> void:
	say([["==> ", ARROW, true], [title, OUT, true]])


## Prints one line of [text, color, bold] segments.
func say(segments: Array) -> HBoxContainer:
	var h := HBoxContainer.new()
	h.add_theme_constant_override("separation", 0)
	var last: Label
	for seg in segments:
		last = _label(seg[0], seg[1], _bold if seg[2] else _font, h)
	# Long notes and errors wrap under themselves.
	if last != null:
		last.size_flags_horizontal = Control.SIZE_EXPAND_FILL
		last.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	log_box.add_child(h)
	return h


## Everything printed so far, one line per printed line.
func text() -> String:
	var out := PackedStringArray()
	for h in log_box.get_children():
		var line := ""
		for l in h.get_children():
			line += (l as Label).text
		out.append(line)
	return "\n".join(out)


static func megabytes(n: int) -> String:
	if n < 1048576:
		return "%.1f KB" % (n / 1024.0)
	return "%.1f MB" % (n / 1048576.0)


## A download bar of #s: "######        42.0%".
static func bar_text(done: int, total: int) -> String:
	var f := 1.0 if total <= 0 else clampf(float(done) / total, 0.0, 1.0)
	var n := int(round(f * BAR_COLS))
	return "#".repeat(n) + " ".repeat(BAR_COLS - n) + " %5.1f%%" % (f * 100.0)


func _on_fetching(file: String, size: int) -> void:
	step("Downloading %s" % file)
	_bar = say([["", OUT, false]]).get_child(0)
	_on_file_progress(0, size)


func _on_file_progress(done: int, total: int) -> void:
	if _bar != null:
		_bar.text = bar_text(done, total)


func _on_verified(_file: String, sha256: String, size: int) -> void:
	_downloaded += size
	say([["✓ ", OK_COLOR, true], ["sha256 %s… %s" % [sha256.left(12), megabytes(size)], DIM, false]])


## What a failed check means to a player. Network trouble says so; any
## other error means the update itself didn't check out, so it's skipped,
## with the reason after it in brackets.
static func check_failure(error: String) -> String:
	if error.begins_with("couldn't reach") or error.begins_with("no update"):
		return error.left(1).to_upper() + error.substr(1) + "."
	return "This update didn't pass its safety check, so it was skipped (%s)." % error


func _fail(message: String) -> String:
	push_warning(message)
	phase = "failed"
	say([["Error: ", ERROR_COLOR, true], [message, OUT, false]])
	say([["Playing %s." % client.updater.build(), DIM, false]])
	if autostart:
		await get_tree().create_timer(2.0).timeout
		await start_game()
	return phase


func _unhandled_input(event: InputEvent) -> void:
	if phase != "new download" or not event.is_pressed():
		return
	if event.is_action("ui_accept"):
		OS.shell_open(ProjectSettings.get_setting("bellweather/updates/download_page", ""))
	if event.is_action("ui_accept") or event.is_action("ui_cancel"):
		_go_main()


## Types `clear` at a fresh prompt and empties the screen, as you would
## before starting something in a terminal.
func clear_screen(key_delay := 0.07) -> void:
	await type_command("clear", key_delay)
	for h in log_box.get_children():
		log_box.remove_child(h)
		h.queue_free()
	await get_tree().create_timer(0.2).timeout


## Types `command` at a fresh prompt, a key at a time, then waits a beat as
## if Enter was pressed.
func type_command(command: String, key_delay := 0.07) -> void:
	var line := say([[prompt, HEAD, true], ["", OUT, false]])
	var typed: Label = line.get_child(1)
	await get_tree().create_timer(0.35).timeout
	for ch in command:
		typed.text += ch
		await get_tree().create_timer(key_delay).timeout
	await get_tree().create_timer(0.25).timeout


## Clears the screen and starts the game with `bells start`. The game's
## terminal opens with that line on top, then its banner and login.
func start_game() -> void:
	await clear_screen()
	await type_command("bells start")
	TerminalScreen.launched_by_prompt = prompt
	TerminalScreen.launched_by = "bells start"
	_go_main()


func _go_main() -> void:
	if autostart:
		get_tree().change_scene_to_file(MAIN_SCENE)


## The terminal: a screen-shaded viewport like the main scene's, with the
## log at its top left, starting with the typed command.
func _build_ui() -> void:
	var settings := get_node_or_null("/root/Settings")
	var frame := SubViewportContainer.new()
	frame.set_anchors_preset(Control.PRESET_FULL_RECT)
	frame.stretch = true
	if settings == null or settings.screen_shader:
		var mat := ShaderMaterial.new()
		mat.shader = SCREEN_SHADER
		mat.set_shader_parameter("strength", 0.6 if settings == null else settings.screen_intensity)
		frame.material = mat
	add_child(frame)
	var view := SubViewport.new()
	frame.add_child(view)
	var bg := ColorRect.new()
	bg.color = BG
	bg.set_anchors_preset(Control.PRESET_FULL_RECT)
	view.add_child(bg)
	var margin := MarginContainer.new()
	margin.set_anchors_preset(Control.PRESET_FULL_RECT)
	margin.add_theme_constant_override("margin_left", int(PAD.x))
	margin.add_theme_constant_override("margin_top", int(PAD.y))
	margin.add_theme_constant_override("margin_right", int(PAD.x))
	bg.add_child(margin)
	log_box.add_theme_constant_override("separation", 3)
	margin.add_child(log_box)
	var who := "guest"
	if settings != null and str(settings.player_name) != "":
		who = str(settings.player_name).to_lower().replace(" ", "-")
	prompt = "%s@bells:~$ " % who
	say([[prompt, HEAD, true], ["bells update", OUT, false]])


func _label(text: String, color: Color, font: Font, parent: Control) -> Label:
	var l := Label.new()
	l.text = text
	l.add_theme_font_override("font", font)
	l.add_theme_font_size_override("font_size", FONT_SIZE)
	l.add_theme_color_override("font_color", color)
	parent.add_child(l)
	return l
