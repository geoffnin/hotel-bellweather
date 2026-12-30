extends Control
## Wires the model (StreamRouter + a MessageSource) to the widgets and the
## look. Routing never depends on styling: a restyle only re-renders.

## Fraction of the columns given to the world pane (pending decision).
const WORLD_SHARE := 0.55
## Height of the map row, and width of the room pane beside the map, in cells.
const MAP_ROWS := 11
const ROOM_COLS := 31
const SCREEN_SHADER := preload("res://shaders/screen.gdshader")

## Off in tests, which supply their own source and settings.
@export var use_saved_settings := true
@export var autostart := true

var resolver := StyleResolver.new()
var vocab := Vocabulary.new()
var history := CommandHistory.new()
var completer := Completer.new()
var source: MessageSource

@onready var screen: SubViewportContainer = $ScreenContainer
@onready var viewport: SubViewport = $ScreenContainer/SubViewport
@onready var root_box: MarginContainer = $ScreenContainer/SubViewport/Root
@onready var columns: HBoxContainer = $ScreenContainer/SubViewport/Root/Layout/Columns
@onready var world_column: VBoxContainer = $ScreenContainer/SubViewport/Root/Layout/Columns/WorldColumn
@onready var top_row: HBoxContainer = world_column.get_node("Top")
@onready var map_pane: TermFrame = world_column.get_node("Top/MapPane")
@onready var room_pane: TermFrame = world_column.get_node("Top/RoomPane")
@onready var map_view: MapView = map_pane.get_node("Map")
@onready var room_info: RoomPanel = room_pane.get_node("RoomInfo")
@onready var world_pane: TermFrame = world_column.get_node("WorldPane")
@onready var command_pane: TermFrame = $ScreenContainer/SubViewport/Root/Layout/Columns/CommandPane
@onready var divider: Divider = $ScreenContainer/SubViewport/Root/Layout/Columns/Divider
@onready var world_log: StreamView = world_pane.get_node("WorldLog")
@onready var command_log: StreamView = command_pane.get_node("CommandLog")
@onready var status_bar: RichTextLabel = $ScreenContainer/SubViewport/Root/Layout/StatusBar
@onready var input: LineEdit = $InputCapture

var prompt: PromptLine
## What Tab would complete the word at the caret to, under the prompt.
var suggest: SuggestLine
var report := RichTextLabel.new()
## The game is over and its report has arrived; Tab switches views.
var finished := false
## Esc's menu, drawn over everything else.
var menu := GameMenu.new()
## The pretend terminal you log in on and start or join a game from.
var title := TerminalScreen.new()
var _options: LaunchOptions
## The game server bundled with the client, when it plays on this computer.
var local_server: LocalServer
## Counts logins and logouts, so a login still waiting for the bundled
## server is dropped if you log out meanwhile.
var _login_count := 0
var _blink := Timer.new()
var _last_text := ""
var _last_caret := -1
var _shader_material := ShaderMaterial.new()
## A blank line between the last output and the prompt.
var _prompt_gap := Control.new()
## Plays the world's sound cues.
var sound := SoundPlayer.new()


func _ready() -> void:
	if use_saved_settings:
		Settings.load_from_disk()
	_shader_material.shader = SCREEN_SHADER
	world_log.resolver = resolver
	command_log.resolver = resolver
	prompt = PromptLine.new()
	prompt.resolver = resolver
	world_log.bottom_up = true
	# A faint mark where the kind of thing you perceive changes, and a beat
	# of space before each room you enter.
	world_log.gutter = {"room": "▸", "speech": "❝", "event": "!", "chime": "♪"}
	world_log.gap_kinds = ["room"]
	command_log.gap_kinds = ["echo"]
	_prompt_gap.name = "PromptGap"
	command_log.add_child(_prompt_gap)
	command_log.add_child(prompt)
	suggest = SuggestLine.new()
	suggest.resolver = resolver
	# The history above gives up what the suggestions take (StreamView
	# watches its children's sizes).
	command_log.add_child(suggest)
	room_info.resolver = resolver
	world_log.attention.connect(func(_m): world_pane.pulse())
	command_log.attention.connect(func(_m): command_pane.pulse(0.6))

	StreamRouter.message_added.connect(_on_message_added)
	StreamRouter.message_updated.connect(_on_message_updated)
	StreamRouter.styles_received.connect(_on_styles)
	StreamRouter.vocab_received.connect(_on_vocab)
	StreamRouter.map_received.connect(_on_map)
	StreamRouter.icons_received.connect(func(m): MapView.set_server_icons(m.get("icons", {})); map_view.queue_redraw())
	StreamRouter.room_received.connect(_on_room)
	sound.name = "Sound"
	add_child(sound)
	StreamRouter.sound_received.connect(sound.cue)
	Settings.changed.connect(_apply_settings)

	input.focus_mode = Control.FOCUS_ALL
	input.focus_next = input.get_path()
	input.focus_previous = input.get_path()
	if "keep_editing_on_text_submit" in input:
		input.set("keep_editing_on_text_submit", true)
	input.text_submitted.connect(_on_submit)
	input.gui_input.connect(_on_input_key)

	_blink.wait_time = 0.53
	_blink.timeout.connect(func(): prompt.set_blink(not prompt.blink_on))
	add_child(_blink)
	_blink.start()

	resized.connect(_layout)
	_apply_settings()
	input.grab_focus()
	title.name = "Title"
	title.visible = false
	title.logged_in.connect(_on_logged_in)
	title.run_world.connect(_on_run_world)
	title.join_game.connect(_on_join_game)
	title.logged_out.connect(_on_logged_out)
	viewport.add_child(title)
	report.hide()
	viewport.add_child(report)
	report.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	report.offset_left = 24
	report.offset_right = -24
	StreamRouter.report_received.connect(_on_report)
	viewport.add_child(menu)
	menu.chosen.connect(_on_menu)
	if autostart:
		var o := LaunchOptions.from_os()
		if o.is_local():
			# Start it now, so it's ready by the time you've logged in.
			local_server = LocalServer.new()
			local_server.name = "LocalServer"
			local_server.relay = o.relay
			add_child(local_server)
			local_server.start()
		if o.join != "":
			if not o.name_given and Settings.player_name != "":
				o.name = Settings.player_name
			await _resolve_local(o)
			var src := source_from_flags(o)  # --join skips the title
			if src is NetServer:
				src.join_failed.connect(func(why: String):
					# Back to the terminal, which says why.
					var code := o.join
					o.join = ""
					source.queue_free()
					source = null
					show_title(o)
					title.print_line("join: couldn't join %s (%s)." % [code, why.trim_suffix(".")], TerminalScreen.ERR))
				if o.is_online():
					src.game_left.connect(_back_home.bind(o), CONNECT_DEFERRED)
			use_source(src)
		else:
			show_title(o)
	# The update loaded at start (if any) got this far, so keep it.
	Updater.confirm()
	print("%s client ready" % TerminalScreen.ENGINE_NAME)


## The source the launch flags ask for: the bundled server (the default),
## another server (--server=HOST), or a friend's game through the relay.
static func source_from_flags(o: LaunchOptions, create := false) -> MessageSource:
	var src: MessageSource
	if o.join != "" and o.is_online():
		# A friend's game, hosted on their computer: through the relay.
		src = NetServer.new(LaunchOptions.play_url(o.relay, o.join), o.name, o.join, false)
		src.name = "NetServer"
	else:
		src = NetServer.new(o.url, o.name, o.join, create)
		src.name = "NetServer"
	for a in o.unknown:
		push_warning("unknown flag %s (try --server=HOST, --name=NAME, --join=CODE)" % a)
	return src


## Shows the terminal; logging in there connects, and run or join there
## picks the game. A name given with --name wins over the one saved last
## time.
func show_title(o: LaunchOptions) -> void:
	if not is_node_ready():
		await ready
	_options = o
	root_box.visible = false
	# The login line starts with --name, else the name used last time, else
	# empty: never the computer's account name.
	title.open(o.name if o.name_given else Settings.player_name)


## Logged in on the terminal: connect, so its ls can list the server's
## worlds.
func _on_logged_in(player_name: String) -> void:
	Settings.set_value("player_name", player_name)
	if use_saved_settings:
		Settings.save_to_disk()
	_options.name = player_name
	_options.join = ""
	_login_count += 1
	var login := _login_count
	var resolved := await _resolve_local(_options)
	if login != _login_count:
		return  # Logged out (or in again) while the server was starting.
	if not resolved:
		var why := local_server.error if local_server else "The game server isn't running."
		var can := "You can still join a friend's game with join CODE." if _options.is_online() else "Start the client with --server=HOST, or set BELLWEATHER_SERVER to a server binary."
		title.print_line("%s %s" % [why, can], TerminalScreen.ERR)
		return
	var src := source_from_flags(_options) as NetServer
	var h := src.host().get_slice(":", 0)
	title.host = "local" if _options.is_local() else (h if h.is_valid_ip_address() else h.get_slice(".", 0))
	src.quiet_login = true
	src.worlds_changed.connect(func(): title.set_worlds(src.worlds))
	src.game_joined.connect(_leave_terminal)
	src.game_left.connect(_back_to_terminal, CONNECT_DEFERRED)
	use_source(src)


## Fills in the bundled server's URL once it's ready. Returns false if it
## couldn't start.
func _resolve_local(o: LaunchOptions) -> bool:
	if not o.is_local() or o.url != "":
		return true
	var url := await local_server.wait_url() if local_server else ""
	if url == "":
		return false
	o.url = url
	return true


func _on_run_world(world_id: String) -> void:
	if source:
		source.create_game_of(world_id)


func _on_join_game(code: String) -> void:
	if _options and _options.is_online():
		# Before the check for this computer's server below: a friend's game
		# needs only the relay, so it joins even while the server here is
		# still starting, or when it couldn't start at all.
		# Games on this computer are only yours, so a code is a friend's
		# online one: connect to their game through the relay.
		var o := LaunchOptions.new()
		o.server = _options.server
		o.relay = _options.relay
		o.name = _options.name
		o.join = code
		var src := source_from_flags(o)
		title.host = "online"
		src.worlds_changed.connect(func(): title.set_worlds(src.worlds))
		src.game_joined.connect(_leave_terminal)
		src.join_failed.connect(func(why: String):
			# No such game, or its host is offline: back to this computer.
			title.print_line("join: couldn't join %s (%s). Is your friend's game open, and did they type share?" % [code, why.trim_suffix(".")], TerminalScreen.ERR)
			title.busy = false
			_on_logged_in(_options.name))
		src.game_left.connect(_back_home.bind(o), CONNECT_DEFERRED)
		use_source(src)
	elif not source:
		title.print_line("join: still starting the game server; try again in a moment.", TerminalScreen.ERR)
		title.busy = false
	else:
		source.join_game(code)


## Left a friend's game: the relay connection can only reach that friend's
## computer, so go back to the terminal on this one (create there would be
## refused, and another code would go to the same friend).
func _back_home(o: LaunchOptions) -> void:
	o.join = ""
	sound.stop_all()
	if title.phase == "shell":
		_options = o
		title.visible = true
		root_box.visible = false
		title.busy = false
		title.print_line("You left your friend's game.", TerminalScreen.DIM)
		_on_logged_in(o.name)
	else:
		# Joined with --join, so never logged in here.
		if source:
			source.queue_free()
			source = null
		show_title(o)
		title.print_line("You left your friend's game.", TerminalScreen.DIM)


## Left a game on this computer: back to the terminal, still logged in,
## to run another world or join one.
func _back_to_terminal() -> void:
	if title.visible:
		return
	menu.close()
	_close_report()
	sound.stop_all()
	title.visible = true
	root_box.visible = false
	title.busy = false
	title.print_line("You left the game.", TerminalScreen.DIM)


## logout on the terminal: drop the connection so the next login is fresh.
func _on_logged_out() -> void:
	_login_count += 1
	if source:
		source.queue_free()
		source = null


## A game started or was joined: show it.
func _leave_terminal() -> void:
	if not title.visible:
		return
	title.visible = false
	root_box.visible = true
	input.clear()
	_refocus()


## Swaps the message source.
func use_source(src: MessageSource) -> void:
	if not is_node_ready():
		await ready
	_close_report()
	if source:
		source.queue_free()
	# A new server sends its own icons; drop the old one's.
	MapView.set_server_icons({})
	map_view.queue_redraw()
	source = src
	source.status_changed.connect(_update_status)
	source.message_received.connect(func(m):
		if title.visible:
			title.show_message(m))
	if source.get_parent() == null:
		add_child(source)
	StreamRouter.attach(source)
	_update_status()
	source.start()


func _process(_delta: float) -> void:
	if input.text != _last_text or input.caret_column != _last_caret:
		if input.text != _last_text:
			completer.reset()
		_last_text = input.text
		_last_caret = input.caret_column
		prompt.blink_on = true
		_blink.start()
		_render_prompt()


func _render_prompt() -> void:
	prompt.show_line(input.text, input.caret_column, PromptTokenizer.tokenize(input.text, vocab),
		completer.ghost(input.text, input.caret_column, vocab))
	var s := completer.suggestions(input.text, input.caret_column, vocab)
	suggest.show_items(s.items, s.selected, s.styles)


func _on_submit(text: String) -> void:
	input.clear()
	history.push(text)
	completer.reset()
	command_log.page(1 << 20)
	if text.begins_with("/"):
		_local_command(text)
	elif not text.strip_edges().is_empty():
		StreamRouter.submit(text, PromptTokenizer.tokenize(text, vocab))
	input.edit()
	_render_prompt()


func _on_input_key(event: InputEvent) -> void:
	if not (event is InputEventKey and event.pressed):
		return
	var k := event as InputEventKey
	match k.keycode:
		KEY_UP, KEY_DOWN:
			# Up and Down choose among the suggestions when there are
			# several, else walk the history.
			var d := -1 if k.keycode == KEY_UP else 1
			var r = completer.move(d, input.text, input.caret_column, vocab)
			if r == null:
				_set_line(history.up(input.text) if d < 0 else history.down(input.text))
			elif not r.is_empty():
				_take_completion(r)
			else:
				_render_prompt()
		KEY_TAB:
			_take_completion(completer.complete(input.text, input.caret_column, vocab))
		KEY_RIGHT:
			# At the end of the line, Right takes the gray suggestion.
			if input.caret_column < input.text.length() or completer.ghost(input.text, input.caret_column, vocab).is_empty():
				return
			_take_completion(completer.complete(input.text, input.caret_column, vocab))
		KEY_PAGEUP:
			(world_log if k.shift_pressed else command_log).page(-1)
		KEY_PAGEDOWN:
			(world_log if k.shift_pressed else command_log).page(1)
		_:
			return
	input.accept_event()


## Puts a completed line on the prompt without ending the Tab cycle.
func _take_completion(r: Dictionary) -> void:
	input.text = r.text
	input.caret_column = r.caret
	_last_text = r.text
	_last_caret = r.caret
	_render_prompt()


func _set_line(t: String) -> void:
	input.text = t
	input.caret_column = t.length()


func _input(event: InputEvent) -> void:
	if menu.visible and event is InputEventKey:
		menu.handle_key(event)
		get_viewport().set_input_as_handled()
		return
	if not title.visible and event is InputEventKey and event.pressed and not event.echo \
			and event.keycode == KEY_ESCAPE:
		menu.finished = finished
		menu.hosting = source != null and source.hosting()
		menu.open()
		get_viewport().set_input_as_handled()
		return
	if finished and event is InputEventKey and event.keycode == KEY_TAB:
		if event.pressed and not event.echo:
			_show_report(not report.visible)
		get_viewport().set_input_as_handled()
		return
	if title.visible and event is InputEventKey:
		var k := event as InputEventKey
		if title.handle_key(k):
			get_viewport().set_input_as_handled()
			return
		if k.pressed and k.keycode == KEY_V and (k.ctrl_pressed or k.meta_pressed):
			title.paste(DisplayServer.clipboard_get())
			get_viewport().set_input_as_handled()
			return
		# Only the display keys (F2, F3, Ctrl +/-) go on; everything else,
		# releases included, stops here so the hidden prompt never sees it.
		var size_key := k.ctrl_pressed and k.keycode in [KEY_EQUAL, KEY_PLUS, KEY_KP_ADD, KEY_MINUS, KEY_KP_SUBTRACT]
		if not (k.pressed and (k.keycode in [KEY_F2, KEY_F3] or size_key)):
			get_viewport().set_input_as_handled()
			return
	if event is InputEventKey and event.pressed:
		match event.keycode:
			KEY_F2:
				Settings.set_value("effects_enabled", not Settings.effects_enabled)
				get_viewport().set_input_as_handled()
				return
			KEY_F3:
				Settings.set_value("screen_shader", not Settings.screen_shader)
				get_viewport().set_input_as_handled()
				return
			KEY_EQUAL, KEY_PLUS, KEY_KP_ADD:
				if event.ctrl_pressed:
					Settings.set_value("text_size", Settings.text_size + 1)
					get_viewport().set_input_as_handled()
					return
			KEY_MINUS, KEY_KP_SUBTRACT:
				if event.ctrl_pressed:
					Settings.set_value("text_size", Settings.text_size - 1)
					get_viewport().set_input_as_handled()
					return
		# Stray keys always reach the prompt.
		if not input.has_focus():
			input.grab_focus()
			input.edit()
	elif event is InputEventMouseButton and not event.pressed:
		_refocus.call_deferred()


func _refocus() -> void:
	if not input.has_focus():
		input.grab_focus()
	input.edit()


func _notification(what: int) -> void:
	match what:
		NOTIFICATION_APPLICATION_FOCUS_OUT:
			if prompt:
				prompt.set_window_focused(false)
		NOTIFICATION_APPLICATION_FOCUS_IN:
			if prompt:
				prompt.set_window_focused(true)
		NOTIFICATION_WM_CLOSE_REQUEST:
			if use_saved_settings:
				Settings.save_to_disk()


func _local_command(text: String) -> void:
	StreamRouter.local("command", "echo", "> " + text)
	var parts := text.substr(1).split(" ", false)
	var cmd := parts[0].to_lower() if parts.size() > 0 else ""
	var arg := parts[1].to_lower() if parts.size() > 1 else ""
	match cmd:
		"effects":
			Settings.set_value("effects_enabled", arg != "off" if arg != "" else not Settings.effects_enabled)
			StreamRouter.local("command", "system", "Effects %s." % ("on" if Settings.effects_enabled else "off"))
		"screen":
			Settings.set_value("screen_shader", arg != "off" if arg != "" else not Settings.screen_shader)
			StreamRouter.local("command", "system", "Screen look %s." % ("on" if Settings.screen_shader else "off"))
		"size":
			if arg.is_valid_int():
				Settings.set_value("text_size", int(arg))
			StreamRouter.local("command", "system", "Text size %d." % Settings.text_size)
		"sound":
			if arg.is_valid_int():
				Settings.set_value("sound_volume", int(arg) / 100.0)
				Settings.set_value("sound_enabled", int(arg) > 0)
			else:
				Settings.set_value("sound_enabled", arg != "off" if arg != "" else not Settings.sound_enabled)
			StreamRouter.local("command", "system", _sound_text())
		_:
			StreamRouter.local("command", "system",
				"Client commands: /effects on|off, /screen on|off, /size N, /sound on|off|0-100. Keys: Esc menu, F2 effects, F3 screen, Ctrl+/- size, PgUp/PgDn scroll.")
	if use_saved_settings:
		Settings.save_to_disk()


func _on_message_added(stream: String, msg: Dictionary) -> void:
	(world_log if stream == "world" else command_log).add(msg)


func _on_message_updated(stream: String, msg: Dictionary) -> void:
	(world_log if stream == "world" else command_log).refresh(msg)


func _on_styles(sheet: Dictionary) -> void:
	resolver.set_sheet(sheet)
	_rebuild()


func _on_vocab(v: Dictionary) -> void:
	vocab.apply(v)
	_render_prompt()


func _on_map(m: Dictionary) -> void:
	map_view.set_data(m)
	_update_map_title()


func _on_room(r: Dictionary) -> void:
	room_info.show_info(r)
	room_pane.title = str(r.get("name", "Here")).to_upper()


func _update_map_title() -> void:
	var m := map_view.data
	var parts := []
	if str(m.get("floor", "")) != "":
		parts.append(str(m.floor).to_upper())
	var here: Variant = m.get("here")
	if here != null and m.get("nodes", {}).has(here):
		parts.append(str(m.nodes[here].get("name", "")))
	map_pane.title = " · ".join(parts) if not parts.is_empty() else "MAP"


func _rebuild() -> void:
	world_log.rebuild(StreamRouter.messages("world"))
	command_log.rebuild(StreamRouter.messages("command"))
	room_info.render()
	_render_prompt()


func _sound_text() -> String:
	if not Settings.sound_enabled:
		return "Sound off."
	return "Sound on, volume %d." % roundi(Settings.sound_volume * 100)


## Sound acts on the master bus, so loops keep their place while muted.
func _apply_sound() -> void:
	AudioServer.set_bus_mute(0, not Settings.sound_enabled or Settings.sound_volume <= 0.0)
	AudioServer.set_bus_volume_db(0, linear_to_db(maxf(Settings.sound_volume, 0.001)))


func _apply_settings() -> void:
	_apply_sound()
	resolver.effects_enabled = Settings.effects_enabled
	resolver.effects_intensity = Settings.effects_intensity
	resolver.base_font_size = Settings.text_size
	world_log.arrival = Settings.effects_enabled
	command_log.arrival = Settings.effects_enabled
	Cell.measure(Settings.text_size)
	var t := _build_theme()
	theme = t
	root_box.theme = t
	report.theme = t
	for frame in [world_pane, command_pane, map_pane, room_pane]:
		frame.set_metrics(Cell.font, Cell.font_size, Cell.size)
		frame.color = DefaultStyle.FRAME
	if Settings.screen_shader and Settings.screen_intensity > 0.0:
		_shader_material.set_shader_parameter("strength", Settings.screen_intensity)
		screen.material = _shader_material
	else:
		screen.material = null
	_update_status()
	_layout()
	_rebuild()


func _build_theme() -> Theme:
	var t := Theme.new()
	t.default_font = Cell.FONTS.regular
	t.default_font_size = Cell.font_size
	t.set_font("normal_font", "RichTextLabel", Cell.FONTS.regular)
	t.set_font("bold_font", "RichTextLabel", Cell.FONTS.bold)
	t.set_font("italics_font", "RichTextLabel", Cell.FONTS.italic)
	t.set_font("bold_italics_font", "RichTextLabel", Cell.FONTS.bold_italic)
	t.set_font("mono_font", "RichTextLabel", Cell.FONTS.regular)
	for f in ["normal_font_size", "bold_font_size", "italics_font_size", "bold_italics_font_size", "mono_font_size"]:
		t.set_font_size(f, "RichTextLabel", Cell.font_size)
	t.set_color("default_color", "RichTextLabel", DefaultStyle.FOREGROUND)
	t.set_constant("line_separation", "RichTextLabel", 0)
	t.set_constant("separation", "VBoxContainer", 0)
	return t


func _update_status() -> void:
	var on := func(b: bool) -> String: return "on" if b else "off"
	var parts := [
		source.status() if source else "",
		"F2 effects %s" % on.call(Settings.effects_enabled),
		"F3 screen %s" % on.call(Settings.screen_shader),
		"Ctrl± size %d" % Settings.text_size,
		"Esc menu",
		"/help",
	]
	status_bar.text = "[color=#%s]%s[/color]" % [DefaultStyle.FRAME.lightened(0.15).to_html(false), "  ·  ".join(parts.filter(func(p): return p != ""))]


func _layout() -> void:
	if not is_node_ready():
		return
	var cell := Cell.size
	for side in ["left", "right"]:
		root_box.add_theme_constant_override("margin_" + side, int(cell.x))
	root_box.add_theme_constant_override("margin_top", int(cell.y * 0.5))
	root_box.add_theme_constant_override("margin_bottom", int(cell.y * 0.25))
	var total := Cell.px_to_cols(size.x - cell.x * 2)
	var world_cols := int(round((total - 1) * WORLD_SHARE))
	world_column.custom_minimum_size.x = Cell.cols_to_px(world_cols)
	top_row.custom_minimum_size.y = Cell.rows_to_px(MAP_ROWS)
	# The room pane takes up to ROOM_COLS, but never more than half the
	# column, so the map keeps room in a small window.
	room_pane.custom_minimum_size.x = Cell.cols_to_px(mini(clampi(world_cols / 2, 18, ROOM_COLS), world_cols / 2))
	_prompt_gap.custom_minimum_size.y = cell.y
	divider.custom_minimum_size.x = cell.x
	divider.color = DefaultStyle.FRAME.darkened(0.3)
	for f in [map_pane, room_pane, world_pane, command_pane]:
		f.color = divider.color
	map_pane.rule_right = true
	map_pane.rule_bottom = true
	room_pane.rule_bottom = true
	room_pane.rule_bleed = floorf(cell.x / 2.0) + 0.5  # meets the column divider


func _on_menu(id: String, step: int) -> void:
	match id:
		"resume":
			menu.close()
			_refocus()
		"effects":
			Settings.set_value("effects_enabled", not Settings.effects_enabled)
		"screen":
			Settings.set_value("screen_shader", not Settings.screen_shader)
		"size":
			Settings.set_value("text_size", Settings.text_size + step)
		"sound":
			if step == 0:
				Settings.set_value("sound_enabled", not Settings.sound_enabled)
			else:
				Settings.set_value("sound_volume", Settings.sound_volume + 0.1 * step)
				Settings.set_value("sound_enabled", Settings.sound_volume > 0.0)
		"leave":
			menu.close()
			StreamRouter.submit("leave", PromptTokenizer.tokenize("leave", vocab))
		"quit":
			if use_saved_settings:
				Settings.save_to_disk()
			get_tree().quit()


## Shows the final report, or the transcript, where the prompt still takes
## the few commands a finished game allows (look, say, leave…).
func _show_report(on: bool) -> void:
	report.visible = on
	root_box.visible = not on
	input.editable = not on
	if not on:
		_refocus()


func _close_report() -> void:
	finished = false
	report.clear()
	report.hide()
	root_box.visible = not title.visible
	input.editable = true


## A report without an outcome means the player left the game.
func _on_report(data: Dictionary) -> void:
	if not data.has("won"):
		sound.stop_all()
		_close_report()
		return
	finished = true
	_show_report(true)
	report.clear()
	var won := bool(data.get("won", false))
	report.push_paragraph(HORIZONTAL_ALIGNMENT_CENTER)
	report.add_text("\n\n%s   /   FINAL REPORT\n\n" % data.get("world", ""))
	report.push_color(Color("#9ff0b2") if won else Color("#ff988a"))
	report.push_font_size(Cell.font_size * 2)
	report.add_text(str(data.get("title", "")).to_upper())
	report.pop()
	report.pop()
	report.add_text("\n\n%s\n\n" % data.get("summary", ""))
	# The figures the world's report system chose, two to a line.
	var stats: Array = data.get("stats", []) if data.get("stats") is Array else []
	for i in range(0, stats.size(), 2):
		report.add_text("     •     ".join(stats.slice(i, i + 2).map(func(x): return str(x))) + "\n")
	report.add_text("\n[Tab]  Switch between report and transcript\n")
	report.add_text("[Esc]  Menu, to leave the game")
	report.pop()
