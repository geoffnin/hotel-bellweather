extends GutTest
## The main scene fed by a stand-in server: routing, rendering, the prompt,
## focus, the panes, the terminal and the menu. The messages are shaped like
## the real server's; what the game does is tested against the real server.

var main: Control
var src: ScriptedSource

const FOYER_MAP := {"type": "map", "map": "ground", "floor": "Ground floor", "here": "foyer",
	"zone": {"id": "hotel", "name": "Hotel"},
	"nodes": {"foyer": {"at": [0, 0], "state": "visited", "name": "Foyer"}, "hallway": {"at": [0, -1], "state": "remembered"}},
	"edges": [["foyer", "hallway", "fade"]]}
const FOYER_ROOM := {"type": "room", "name": "Foyer", "exits": [{"dir": "north"}],
	"people": [{"name": "A clerk"}], "things": [{"name": "reception bell", "usable": true}],
	"party": [{"name": "Geoff", "online": true, "self": true, "where": "Foyer"}]}
const HALLWAY_MAP := {"type": "map", "map": "ground", "floor": "Ground floor", "here": "hallway",
	"nodes": {"foyer": {"at": [0, 0], "state": "visited", "name": "Foyer"}, "hallway": {"at": [0, -1], "state": "visited", "name": "Hallway"}},
	"edges": [["foyer", "hallway"]]}
const HALLWAY_ROOM := {"type": "room", "name": "Hallway", "exits": [{"dir": "south", "to": "Foyer"}],
	"people": [], "things": [], "party": [{"name": "Geoff", "online": true, "self": true, "where": "Hallway"}]}
const VOCAB := {"type": "vocab", "verbs": {"look": "verb", "examine": "verb", "north": "verb", "talk": "verb.social", "say": "verb.social"},
	"targets": {"bare wall": "item", "guest book": "item", "clerk": "name.npc", "north": "exit"}, "speech": ["say", "shout"]}


func before_each():
	StreamRouter.reset()
	Settings.effects_enabled = true
	Settings.screen_shader = false
	main = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	add_child_autofree(main)
	await wait_process_frames(1)
	src = ScriptedSource.new()
	src.replies = {
		"north": [ScriptedSource.room_event("command", "moved", "Hallway", "\nFaded wallpaper runs between numbered doors. The far end is strangely bare.\nExits: south.", {"room": "hallway", "first": true}),
			ScriptedSource.room_event("world", "room", "Hallway", "", {"room": "hallway", "short": true}), HALLWAY_MAP, HALLWAY_ROOM],
		"look": [ScriptedSource.room_event("command", "room", "Foyer", "\nA grandfather clock stands beside reception.\nExits: north.", {"room": "foyer"})],
		"examine guest book": [{"stream": "command", "kind": "examine", "style": "result", "text": "The last line is in your handwriting."}],
		"talk clerk": [{"stream": "command", "kind": "dialogue", "style": "npc", "text": "The clerk says, \"Welcome back.\"", "data": {"npc": "clerk"}}],
		"leave": [{"stream": "command", "kind": "system", "text": "You left the game."}],
	}
	await main.use_source(src)
	src.push({"stream": "command", "kind": "system", "text": "Connected to the test server. Type help for commands."})
	src.push(ScriptedSource.room_event("world", "room", "Foyer", "", {"room": "foyer", "short": true}))
	for m in [FOYER_MAP, FOYER_ROOM, VOCAB]:
		src.push(m)


func chime(near := true) -> void:
	src.push({"stream": "world", "kind": "chime", "style": "chime.near" if near else "chime.distant",
		"text": "The clock chimes." if near else "A clock chimes somewhere.", "data": {"near": near}})


func send(text: String) -> void:
	main.input.text = text
	main._on_submit(text)


func last(stream: String) -> Dictionary:
	var msgs: Array = StreamRouter.messages(stream)
	return msgs[-1]


func world_text() -> String:
	return main.world_log.plain_text()


func command_text() -> String:
	return main.command_log.plain_text()


func test_starts_with_room_in_world_and_greeting_in_command():
	assert_string_contains(world_text(), "Foyer")
	assert_string_contains(command_text(), "Connected to the test server")


func test_room_description_on_movement_goes_to_world():
	send("north")
	assert_eq(last("world").kind, "room")
	assert_string_contains(world_text(), "Hallway")
	assert_string_contains(command_text(), "Faded wallpaper")
	assert_false(world_text().contains("Faded wallpaper"), "the world stream gets the server's short note")


func test_explicit_examine_goes_to_command():
	send("examine guest book")
	assert_eq(last("command").kind, "examine")
	assert_string_contains(command_text(), "> examine guest book")
	assert_string_contains(command_text(), "your handwriting")
	assert_false(world_text().contains("handwriting"))


func test_speech_and_observations_go_to_world():
	src.push({"stream": "world", "kind": "speech", "text": "Maya says, \"Over here.\""})
	assert_eq(last("world").kind, "speech")
	assert_string_contains(world_text(), "Maya says,")
	src.push({"stream": "world", "kind": "movement", "style": "observe", "text": "Maya heads north."})
	assert_eq(last("world").kind, "movement")


func test_npc_reply_goes_to_command():
	send("talk clerk")
	assert_eq(last("command").kind, "dialogue")
	assert_string_contains(command_text(), "The clerk says,")


func test_errors_render_in_command():
	send("xyzzy")
	assert_eq(last("command").kind, "error")
	assert_string_contains(command_text(), "Unknown command")


func test_pending_echo_clears_on_reply():
	src.hold = true
	send("look")
	var echo: Dictionary = StreamRouter.messages("command")[-1]
	assert_true(echo.pending)
	send("north")
	assert_eq(StreamRouter.messages("command")[-1].kind, "echo", "can type before the reply")
	src.flush()
	assert_false(echo.pending)


func test_prompt_stays_last_after_output():
	for i in 5:
		send("look")
		chime()
	var log: StreamView = main.command_log
	# The suggestions under it are the only thing below the prompt.
	assert_eq(log.get_child(log.get_child_count() - 2), main.prompt)
	assert_eq(log.get_child(log.get_child_count() - 1), main.suggest)


## A full command pane keeps the prompt and the suggestions under it on
## screen, also when the suggestions appear after the last line came in.
func test_a_full_command_pane_keeps_the_prompt_on_screen():
	for i in 30:
		send("look")
	await wait_seconds(2.0)  # Lines settle out of Recent.
	var pane: Rect2 = main.command_pane.get_global_rect()
	main.input.text = "examine "
	main.input.caret_column = 8
	main._process(0.0)
	assert_true(main.suggest.visible, "something to suggest")
	await wait_process_frames(3)
	assert_true(main.suggest.get_global_rect().end.y <= pane.end.y + 1.0,
		"the suggestions end at %.0f, below the pane's %.0f" % [main.suggest.get_global_rect().end.y, pane.end.y])
	assert_true(main.prompt.get_global_rect().end.y <= pane.end.y + 1.0, "the prompt is inside the pane")

func test_restyle_rerenders_without_rerouting():
	send("look")
	var before_world: Array = StreamRouter.messages("world").duplicate()
	var before_cmd := StreamRouter.messages("command").size()
	var room: Dictionary = before_world[0]
	var bb_before: String = main.resolver.to_bbcode(room, false)
	var text_before: String = main.world_log.plain_text()
	StreamRouter.receive({"type": "styles", "version": 1, "rules": {"base": {"color": "#7fe39a"}, "room": {"color": "#9ff0b2"}, "room.title": {"color": "#d2ffd9"}}})
	assert_eq(StreamRouter.messages("world"), before_world)
	assert_eq(StreamRouter.messages("command").size(), before_cmd)
	assert_ne(main.resolver.to_bbcode(room, false), bb_before, "colors changed")
	assert_eq(main.world_log.plain_text(), text_before, "same lines, re-rendered")
	assert_eq(main.resolver.message_style({"kind": "room"}).color, "#9ff0b2")


func test_focus_recovers_after_click_on_output_pane():
	main.input.release_focus()
	assert_false(main.input.has_focus())
	var click := InputEventMouseButton.new()
	click.button_index = MOUSE_BUTTON_LEFT
	click.position = main.world_pane.get_global_rect().get_center()
	click.pressed = true
	main.get_viewport().push_input(click)
	click = click.duplicate()
	click.pressed = false
	main.get_viewport().push_input(click)
	await wait_process_frames(2)
	assert_true(main.input.has_focus())


func test_stray_key_goes_to_prompt():
	main.input.release_focus()
	var key := InputEventKey.new()
	key.keycode = KEY_L
	key.unicode = "l".unicode_at(0)
	key.pressed = true
	main.get_viewport().push_input(key)
	await wait_process_frames(1)
	assert_true(main.input.has_focus())
	assert_eq(main.input.text, "l")


func test_history_and_completion_keys():
	send("look")
	send("north")
	var up := InputEventKey.new()
	up.keycode = KEY_UP
	up.pressed = true
	main.input.gui_input.emit(up)
	assert_eq(main.input.text, "north")
	main.input.text = "examine wall"
	main.input.caret_column = 12
	var tab := InputEventKey.new()
	tab.keycode = KEY_TAB
	tab.pressed = true
	main.input.text = "examine bare"
	main.input.caret_column = 12
	main._process(0.0)
	assert_string_contains(main.prompt.get_parsed_text(), "examine bare wall", "the rest shows as gray text")
	main.input.gui_input.emit(tab)
	assert_eq(main.input.text, "examine bare wall")
	main._process(0.0)
	assert_false(main.suggest.visible, "nothing left to offer")


func test_local_settings_commands():
	send("/effects off")
	assert_false(Settings.effects_enabled)
	assert_string_contains(command_text(), "Effects off.")
	send("/effects on")
	assert_true(Settings.effects_enabled)


func test_effects_off_renders_straight_to_history():
	Settings.set_value("effects_enabled", false)
	chime()
	assert_eq(main.world_log.recent_count(), 0)
	assert_false(main.world_log.history.text.contains("[hb"))
	Settings.set_value("effects_enabled", true)


func test_map_and_room_pane_follow_you():
	assert_eq(main.map_view.data.here, "foyer")
	assert_eq(main.room_pane.title, "FOYER")
	assert_string_contains(main.map_pane.title, "GROUND FLOOR · Foyer")
	assert_eq(main.room_info.info.people[0].name, "A clerk")
	send("north")
	assert_eq(main.map_view.data.here, "hallway")
	assert_eq(main.room_pane.title, "HALLWAY")
	assert_false(main.map_view.data.nodes.foyer.get("mark", false), "no mark until something happens")
	var people: Array = main.room_info.info.people.map(func(p): return p.name)
	assert_false(people.has("A clerk"))
	assert_true(main.room_info.info.exits.any(func(e): return e.dir == "south" and e.get("to") == "Foyer"))


func test_a_thousand_room_corridor_keeps_the_map_light():
	var nodes := {}
	var edges := []
	for i in 1000:
		nodes["corr%d" % i] = {"at": [i, 0], "state": "visited", "name": "Corridor %d" % i}
		if i > 0:
			edges.append(["corr%d" % (i - 1), "corr%d" % i])
	src.push({"type": "map", "map": "corridor", "floor": "Corridor", "here": "corr60", "nodes": nodes, "edges": edges})
	assert_eq(main.map_view.data.here, "corr60")
	main.map_view.queue_redraw()
	await wait_process_frames(2)
	assert_lt(main.map_view.drawn_nodes, 30)


func test_world_log_grows_from_the_bottom():
	assert_true(main.world_log.bottom_up)
	assert_eq(main.world_log.get_child(0).name, "Spacer")


func test_commands_get_breathing_room():
	send("look")
	var gap: Control = main.command_log.get_node("PromptGap")
	assert_gt(gap.custom_minimum_size.y, 0.0)
	assert_eq(gap.get_index(), main.prompt.get_index() - 1)
	assert_string_contains(main.command_log.plain_text(), "Type help for commands.")


func test_world_gutter_marks_only_where_the_kind_changes():
	var marks := []
	src.push({"stream": "world", "kind": "speech", "text": "Maya says, \"Hello.\""})
	src.push({"stream": "world", "kind": "speech", "text": "Maya says, \"Again.\""})  # no new mark
	src.push({"stream": "world", "kind": "travel", "style": "scenery", "text": "Rain taps the windows."})  # never marked
	var world: Array = StreamRouter.messages("world")
	for m in world:
		marks.append([m.kind, m.get("_mark", "")])
	assert_eq(marks[0], ["room", "▸"])
	var speech := marks.filter(func(x): return x[0] == "speech")
	assert_eq(speech.map(func(x): return x[1]), ["❝", ""])
	assert_true(marks.filter(func(x): return x[0] == "travel").all(func(x): return x[1] == ""))
	assert_string_contains(main.world_log.history.text + main.world_log.recent.text, "[table=2]")
	assert_false((main.command_log.history.text + main.command_log.recent.text).contains("[table="), "the command stream has no gutter")


func test_a_new_source_drops_the_old_servers_icons():
	MapView.set_server_icons({"bed": "B"})
	main.use_source(ScriptedSource.new())
	await wait_frames(1)
	assert_ne(MapView.resolve("bed"), "B")


func test_without_a_game_server_the_terminal_says_how_to_get_one():
	main.source = null
	main.show_title(LaunchOptions.parse(["--name=Zoe", "--relay=none"]))
	await wait_process_frames(1)
	assert_true(main.title.visible)
	assert_false(main.root_box.visible)
	assert_eq(main.title.line, "Zoe")
	main.title.enter()
	await wait_process_frames(2)
	assert_eq(Settings.player_name, "Zoe")
	assert_true(main.title.visible, "no offline demo to fall back on")
	var shown := "\n".join(main.title.lines.map(func(l): return "".join(l.map(func(r): return r[0]))))
	assert_string_contains(shown, "BELLWEATHER_SERVER")
	main.title.run_command("join 3fa9c210")
	assert_true(main.title.visible)
	assert_false(main.title.busy)


func test_without_a_game_server_a_friends_game_still_joins_through_the_relay():
	main.source = null
	main.show_title(LaunchOptions.parse(["--name=Zoe", "--relay=http://127.0.0.1:9"]))
	await wait_process_frames(1)
	main.title.enter()
	await wait_process_frames(2)
	var shown := "\n".join(main.title.lines.map(func(l): return "".join(l.map(func(r): return r[0]))))
	assert_string_contains(shown, "You can still join a friend's game with join CODE.")
	main.title.run_command("join 3fa9c210")
	assert_true(main.source is NetServer, "joining through the relay")
	if main.source is NetServer:
		assert_eq(main.source.url, "ws://127.0.0.1:9/v1/play/3FA9C210")

func test_keys_on_the_title_never_reach_the_prompt():
	main.show_title(LaunchOptions.parse(["--name=Zoe"]))
	await wait_process_frames(1)
	main.input.text = "leftover words"
	main.input.caret_column = main.input.text.length()
	main.input.grab_focus()
	main.input.edit()
	# Keys the title doesn't use itself: Ctrl+Backspace (deletes a word in a
	# LineEdit), F4, and a release.
	for spec in [[KEY_BACKSPACE, true, true], [KEY_F4, false, true], [KEY_A, false, false]]:
		var k := InputEventKey.new()
		k.keycode = spec[0]
		k.ctrl_pressed = spec[1]
		k.pressed = spec[2]
		get_viewport().push_input(k)
	await wait_process_frames(1)
	assert_eq(main.input.text, "leftover words")


func test_final_report():
	for won in [true, false]:
		StreamRouter.receive({"type": "report", "won": won, "world": "Castle", "title": "Victory" if won else "Game over",
			"summary": "The seal breaks.", "stats": ["Party size   2", "Time   01:05", "Rooms on your map   4"]})
		assert_true(main.report.visible)
		assert_false(main.input.editable)
		var text: String = main.report.get_parsed_text()
		assert_string_contains(text, "VICTORY" if won else "GAME OVER")
		assert_string_contains(text, "The seal breaks.")
		assert_string_contains(text, "Party size   2     •     Time   01:05")
		assert_string_contains(text, "Rooms on your map   4")


func test_tab_switches_to_the_transcript_and_leaving_closes_the_report():
	StreamRouter.receive({"type": "report", "won": true, "world": "Castle", "summary": "Done."})
	var tab := InputEventKey.new()
	tab.keycode = KEY_TAB
	tab.pressed = true
	main.get_viewport().push_input(tab)
	await wait_process_frames(1)
	assert_false(main.report.visible)
	assert_true(main.root_box.visible)
	assert_true(main.input.editable, "a finished game still takes look, say and leave")
	main.get_viewport().push_input(tab)
	await wait_process_frames(1)
	assert_true(main.report.visible)
	assert_false(main.input.editable)
	# Leaving the game sends an empty report.
	StreamRouter.receive({"type": "report"})
	assert_false(main.finished)
	assert_false(main.report.visible)
	assert_true(main.root_box.visible)
	assert_true(main.input.editable)


func _key(code: Key) -> void:
	var k := InputEventKey.new()
	k.keycode = code
	k.pressed = true
	main.get_viewport().push_input(k)
	await wait_process_frames(1)


func _menu_text() -> String:
	var lines := []
	for row in main.menu.rows():
		lines.append("".join(row.map(func(s): return s[0])))
	return "\n".join(lines)


func test_escape_opens_the_game_menu_over_the_game():
	await _key(KEY_ESCAPE)
	assert_true(main.menu.visible)
	assert_true(main.root_box.visible, "the game stays drawn under the menu")
	var text := _menu_text()
	assert_string_contains(text, "GAME MENU")
	assert_string_contains(text, "Leave game")
	assert_false(text.contains("ends it for everyone"), "a guest's leaving ends nothing")
	# Keys go to the menu, not the prompt.
	await _key(KEY_S)
	assert_eq(main.input.text, "")
	assert_eq(main.menu.selected, 1)
	await _key(KEY_ESCAPE)
	assert_false(main.menu.visible)


func test_menu_changes_settings_in_place():
	var effects: bool = Settings.effects_enabled
	var size: int = Settings.text_size
	await _key(KEY_ESCAPE)
	await _key(KEY_DOWN)
	await _key(KEY_ENTER)
	assert_eq(Settings.effects_enabled, not effects)
	assert_string_contains(_menu_text(), "Text effects")
	await _key(KEY_DOWN)
	await _key(KEY_DOWN)
	await _key(KEY_RIGHT)
	assert_eq(Settings.text_size, size + 1)
	await _key(KEY_LEFT)
	assert_eq(Settings.text_size, size)
	Settings.set_value("effects_enabled", effects)
	await _key(KEY_ESCAPE)


func test_menu_sets_the_sound():
	var on: bool = Settings.sound_enabled
	var volume: float = Settings.sound_volume
	await _key(KEY_ESCAPE)
	main.menu.selected = main.menu.items.map(func(i): return i.id).find("sound")
	await _key(KEY_ENTER)
	assert_eq(Settings.sound_enabled, not on)
	assert_eq(AudioServer.is_bus_mute(0), on, "the master bus follows")
	Settings.set_value("sound_enabled", true)
	await _key(KEY_LEFT)
	assert_almost_eq(Settings.sound_volume, volume - 0.1, 0.001)
	assert_string_contains(_menu_text(), "%d%%" % roundi(Settings.sound_volume * 100))
	Settings.set_value("sound_enabled", on)
	Settings.set_value("sound_volume", volume)
	await _key(KEY_ESCAPE)


func test_sound_cues_reach_the_player():
	StreamRouter.receive({"type": "sound", "sound": "rain-glass", "loop": true})
	assert_true(main.sound.loops.has("rain-glass"))
	StreamRouter.receive({"type": "report"})
	assert_false(main.sound.loops.has("rain-glass"), "leaving stops every sound")


func test_leave_is_offered_at_any_time_and_warns_the_host():
	src.host = true
	await _key(KEY_ESCAPE)
	assert_true(main.menu.visible)
	assert_string_contains(_menu_text(), "ends it for everyone")
	await _key(KEY_ESCAPE)
	StreamRouter.receive({"type": "report", "won": true, "world": "Castle", "title": "Victory", "summary": "Done."})
	await _key(KEY_ESCAPE)
	assert_false(_menu_text().contains("ends it for everyone"), "the game is over already")
	main.menu.selected = main.menu.items.map(func(i): return i.id).find("leave")
	assert_eq(main.menu.items[main.menu.selected].id, "leave")
	await _key(KEY_ENTER)
	assert_false(main.menu.visible)
	var echoes := StreamRouter.messages("command").filter(func(m): return m.get("kind") == "echo")
	assert_string_contains(str(echoes[-1]), "leave", "the menu sends leave")