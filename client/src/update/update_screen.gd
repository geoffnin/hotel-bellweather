extends Control
## The first screen: checks for a newer client build, downloads it, and
## restarts into it. Then the main scene. Patchable, like everything outside
## boot/: a later build can restyle this screen or change the flow.
##
## Starting up, nothing is lost by restarting, so a newer build always
## installs right away. With updates off (in the editor, or no update key)
## it goes straight to the main scene.

const MAIN_SCENE := "res://main.tscn"
const BG := Color("#100e0b")
const FG := Color("#d6ccb4")
const ACCENT := Color("#f0c95e")
const FRAME := Color("#5d5546")
const DIM := Color("#857c68")
const OK_COLOR := Color("#a8b48a")
const ERROR_COLOR := Color("#e98a78")
const NOTE_COLOR := Color("#9cc4e4")
const WIDTH := 600.0

## Off in tests: stay on this screen instead of changing scene or restarting.
@export var autostart := true

## Made in _ready unless a test sets one first.
var client: UpdateClient
var box := VBoxContainer.new()
var status_row: Label
var status_mark: Label
var detail: Label
var bar_fill := ColorRect.new()
var bar := ColorRect.new()
## "checking", "current", "downloading", "restarting", "failed", "new download"
var phase := ""
var _font: Font = load("res://fonts/JetBrainsMonoNL-Regular.ttf")
var _bold: Font = load("res://fonts/JetBrainsMonoNL-Bold.ttf")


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
	client.progress.connect(_on_progress)
	if autostart:
		run()


func _draw() -> void:
	draw_rect(Rect2(Vector2.ZERO, size), BG)


## The whole flow. Returns the phase it ended in.
func run() -> String:
	_set_phase("checking", "Checking for updates", "", FG)
	var checked := await client.check()
	if checked.has("error"):
		return await _fail("Couldn't check for updates: %s." % checked.error)
	var m: Dictionary = checked.manifest
	if not client.is_newer(m):
		_set_phase("current", "Up to date", "✓", OK_COLOR)
		_go_main()
		return phase
	show_update(m)
	if client.needs_new_download(m):
		_set_phase("new download", "Build %s needs a new download" % m.build, "", ACCENT)
		detail.text = "It needs a newer client download. Press Enter to open the download page, or Esc to play %s." % client.updater.build()
		return phase
	_set_phase("downloading", "Downloading update", "", FG)
	var err := await client.download(m)
	if err != "":
		return await _fail("Couldn't download the update: %s." % err)
	if not client.updater.install(m):
		return await _fail("Couldn't save the update in the user data folder.")
	_set_phase("restarting", "Restarting the client…", "", ACCENT)
	_on_progress(1, 1)
	detail.text = "Downloaded and checked."
	if autostart:
		await get_tree().create_timer(0.4).timeout
		var args := OS.get_cmdline_args()
		var user_args := OS.get_cmdline_user_args()
		if not user_args.is_empty():
			args += PackedStringArray(["--"]) + user_args
		OS.set_restart_on_exit(true, args)
		get_tree().quit()
	return phase


## Shows the versions and what's new for `m`.
func show_update(m: Dictionary) -> void:
	box.move_child(_row("Your client", client.updater.build(), FG), 2)
	box.move_child(_row("Newest client", m.build, ACCENT), 3)
	var gap := _space()
	box.move_child(gap, 4)
	var size_mb := client.download_size(m) / 1048576.0
	detail.text = "%.1f MB to download" % size_mb
	if not m.notes.is_empty():
		_space()
		_label("WHAT'S NEW", ACCENT, _bold, 15)
		for n in m.notes:
			_label("▸ " + str(n), NOTE_COLOR, _font, 15).autowrap_mode = TextServer.AUTOWRAP_WORD_SMART


func _fail(message: String) -> String:
	push_warning(message)
	_set_phase("failed", message, "", ERROR_COLOR)
	detail.text = "Playing %s." % client.updater.build()
	if autostart:
		await get_tree().create_timer(2.0).timeout
		_go_main()
	return phase


func _unhandled_input(event: InputEvent) -> void:
	if phase != "new download" or not event.is_pressed():
		return
	if event.is_action("ui_accept"):
		OS.shell_open(ProjectSettings.get_setting("bellweather/updates/download_page", ""))
	if event.is_action("ui_accept") or event.is_action("ui_cancel"):
		_go_main()


func _go_main() -> void:
	if autostart:
		get_tree().change_scene_to_file(MAIN_SCENE)


func _set_phase(p: String, text: String, mark: String, color: Color) -> void:
	phase = p
	status_row.text = text
	status_row.add_theme_color_override("font_color", color)
	status_mark.text = mark
	bar.visible = p in ["downloading", "restarting"]


func _on_progress(done: int, total: int) -> void:
	var f := 1.0 if total <= 0 else clampf(float(done) / total, 0.0, 1.0)
	bar_fill.size = Vector2(WIDTH * f, bar.custom_minimum_size.y)
	if phase == "downloading" and total > 0:
		detail.text = "%.1f of %.1f MB" % [done / 1048576.0, total / 1048576.0]


func _build_ui() -> void:
	var center := CenterContainer.new()
	center.set_anchors_preset(Control.PRESET_FULL_RECT)
	add_child(center)
	box.custom_minimum_size = Vector2(WIDTH, 0)
	box.add_theme_constant_override("separation", 10)
	center.add_child(box)
	_label("HOTEL BELLWEATHER", ACCENT, _bold, 26)
	var rule := ColorRect.new()
	rule.color = FRAME
	rule.custom_minimum_size = Vector2(WIDTH, 1)
	box.add_child(rule)
	var row := HBoxContainer.new()
	box.add_child(row)
	status_row = _label("", FG, _bold, 18, row)
	status_row.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	status_row.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	status_mark = _label("", OK_COLOR, _bold, 18, row)
	bar.color = Color("#2a251d")
	bar.custom_minimum_size = Vector2(WIDTH, 10)
	bar_fill.color = ACCENT
	bar.add_child(bar_fill)
	box.add_child(bar)
	detail = _label("", DIM, _font, 15)
	detail.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	_on_progress(0, 1)


func _row(a: String, b: String, color: Color) -> HBoxContainer:
	var h := HBoxContainer.new()
	box.add_child(h)
	_label(a, FG, _font, 17, h).size_flags_horizontal = Control.SIZE_EXPAND_FILL
	_label(b, color, _bold, 17, h)
	return h


func _space() -> Control:
	var s := Control.new()
	s.custom_minimum_size = Vector2(0, 6)
	box.add_child(s)
	return s


func _label(text: String, color: Color, font: Font, font_size: int, parent: Control = box) -> Label:
	var l := Label.new()
	l.text = text
	l.add_theme_font_override("font", font)
	l.add_theme_font_size_override("font_size", font_size)
	l.add_theme_color_override("font_color", color)
	parent.add_child(l)
	return l
