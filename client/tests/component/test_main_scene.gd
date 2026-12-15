extends GutTest
## The main scene with FakeServer: routing, rendering, the prompt and focus.

var main: Control
var fake: FakeServer


func before_each():
	StreamRouter.reset()
	Settings.effects_enabled = true
	Settings.screen_shader = false
	main = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	add_child_autofree(main)
	await wait_process_frames(1)
	fake = FakeServer.new()
	fake.latency_ms = 0
	fake.ambient = false
	await main.use_source(fake)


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
	assert_string_contains(command_text(), "Connected to the fake server")


func test_room_description_on_movement_goes_to_world():
	send("north")
	assert_eq(last("world").kind, "room")
	assert_string_contains(world_text(), "Hallway")
	assert_string_contains(command_text(), "You head north.")
	assert_false(command_text().contains("Faded wallpaper"))


func test_explicit_examine_goes_to_command():
	send("examine guest book")
	assert_eq(last("command").kind, "result")
	assert_string_contains(command_text(), "> examine guest book")
	assert_string_contains(command_text(), "your handwriting")
	assert_false(world_text().contains("handwriting"))


func test_speech_and_observations_go_to_world():
	fake._maya_room = "foyer"
	fake._maya()
	assert_eq(last("world").kind, "speech")
	assert_string_contains(world_text(), "Maya says,")
	fake._maya_line = 2
	fake._maya()
	assert_eq(last("world").kind, "observe")


func test_npc_reply_goes_to_command():
	send("talk clerk")
	assert_eq(last("command").kind, "npc")
	assert_string_contains(command_text(), "The clerk says,")


func test_errors_render_in_command():
	send("xyzzy")
	assert_eq(last("command").kind, "error")
	assert_string_contains(command_text(), "I don't know how to")


func test_pending_echo_clears_on_reply():
	fake.latency_ms = 100
	send("look")
	var echo: Dictionary = StreamRouter.messages("command")[-1]
	assert_true(echo.pending)
	send("north")
	assert_eq(StreamRouter.messages("command")[-1].kind, "echo", "can type before the reply")
	fake.tick(1.0)
	assert_false(echo.pending)


func test_prompt_stays_last_after_output():
	for i in 5:
		send("look")
		fake._chime()
	var log: StreamView = main.command_log
	assert_eq(log.get_child(log.get_child_count() - 1), main.prompt)


func test_restyle_rerenders_without_rerouting():
	send("look")
	var before_world: Array = StreamRouter.messages("world").duplicate()
	var before_cmd := StreamRouter.messages("command").size()
	var room: Dictionary = before_world[0]
	var bb_before: String = main.resolver.to_bbcode(room, false)
	var text_before: String = main.world_log.plain_text()
	StreamRouter.receive(FakeServer.SHEETS[1])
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
	main.input.gui_input.emit(tab)
	assert_eq(main.input.text, "examine bare wall")


func test_local_settings_commands():
	send("/effects off")
	assert_false(Settings.effects_enabled)
	assert_string_contains(command_text(), "Effects off.")
	send("/effects on")
	assert_true(Settings.effects_enabled)


func test_effects_off_renders_straight_to_history():
	Settings.set_value("effects_enabled", false)
	fake._chime()
	assert_eq(main.world_log.recent_count(), 0)
	assert_false(main.world_log.history.text.contains("[hb"))
	Settings.set_value("effects_enabled", true)


func test_map_and_room_pane_follow_you():
	assert_eq(main.map_view.data.here, "foyer")
	assert_eq(main.room_pane.title, "FOYER")
	assert_string_contains(main.map_pane.title, "GROUND FLOOR · Foyer")
	assert_eq(main.room_info.info.people[0].name, "the clerk")
	send("north")
	assert_eq(main.map_view.data.here, "hallway")
	assert_eq(main.room_pane.title, "HALLWAY")
	assert_false(main.map_view.data.nodes.foyer.get("mark", false), "no mark until something happens")
	var people: Array = main.room_info.info.people.map(func(p): return p.name)
	assert_false(people.has("the clerk"))
	assert_true(main.room_info.info.exits.any(func(e): return e.dir == "south" and e.get("to") == "Foyer"))


func test_a_thousand_room_corridor_keeps_the_map_light():
	fake.door_revealed = true
	send("north")
	send("east")
	for i in 60:
		send("east")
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
	assert_string_contains(main.command_log.plain_text(), "commands.")


func test_world_gutter_marks_only_where_the_kind_changes():
	var marks := []
	fake._maya_room = "foyer"
	fake._maya_line = 0
	fake._maya()  # speech
	fake._maya()  # speech again: no new mark
	fake._next_scenery = 0.0
	fake.tick(0.01)  # scenery: never marked
	var world: Array = StreamRouter.messages("world")
	for m in world:
		marks.append([m.kind, m.get("_mark", "")])
	assert_eq(marks[0], ["room", "▸"])
	var speech := marks.filter(func(x): return x[0] == "speech")
	assert_eq(speech.map(func(x): return x[1]), ["❝", ""])
	assert_true(marks.filter(func(x): return x[0] == "scenery").all(func(x): return x[1] == ""))
	assert_string_contains(main.world_log.history.text + main.world_log.recent.text, "[table=2]")
	assert_false((main.command_log.history.text + main.command_log.recent.text).contains("[table="), "the command stream has no gutter")


func test_world_gets_a_short_room_note_and_look_the_full_one():
	send("north")
	assert_string_contains(world_text(), "Faded wallpaper runs between numbered doors.")
	assert_false(world_text().contains("strangely bare"), "only the first sentence")
	assert_false(world_text().contains("Exits:"))
	send("look")
	assert_string_contains(command_text(), "strangely bare")
	assert_string_contains(command_text(), "Exits:")


func test_a_new_source_drops_the_old_servers_icons():
	MapView.set_server_icons({"bed": "B"})
	var fake := FakeServer.new()
	fake.ambient = false
	main.use_source(fake)
	await wait_frames(1)
	assert_ne(MapView.resolve("bed"), "B")


func test_terminal_hides_the_game_until_a_world_runs():
	main.show_title(LaunchOptions.parse(["--name=Zoe"]))
	await wait_process_frames(1)
	assert_true(main.title.visible)
	assert_false(main.root_box.visible)
	assert_eq(main.title.line, "Zoe")
	main.title.enter()
	assert_eq(Settings.player_name, "Zoe")
	assert_eq(main.title.worlds.size(), 1)
	main.title.run_command("run hotel")
	await wait_process_frames(2)
	assert_false(main.title.visible)
	assert_true(main.root_box.visible)
	assert_true(main.source is FakeServer)


func test_join_on_the_offline_demo_stays_on_the_terminal():
	main.show_title(LaunchOptions.parse(["--name=Zoe"]))
	await wait_process_frames(1)
	main.title.enter()
	main.title.run_command("join 3fa9c210")
	assert_true(main.title.visible)
	assert_false(main.title.busy)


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
	main.title.enter()
	main.title.run_command("run hotel")
	await wait_process_frames(2)
	assert_eq(main.input.text, "")


func test_final_report():
	for won in [true, false]:
		StreamRouter.receive({"type": "report", "won": won, "world": "Castle",
			"summary": "The seal breaks.", "elapsed_ms": 65000, "rooms": 4})
		assert_true(main.report.visible)
		assert_false(main.input.editable)
		var text: String = main.report.get_parsed_text()
		assert_string_contains(text, "VICTORY" if won else "DEFEAT")
		assert_string_contains(text, "The seal breaks.")
		assert_string_contains(text, "01:05")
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
	assert_string_contains(text, "when the game ends")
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


func test_leave_is_only_offered_once_the_game_is_over():
	await _key(KEY_ESCAPE)
	for i in 6:
		await _key(KEY_DOWN)
	assert_ne(main.menu.items[main.menu.selected].id, "leave", "skipped while disabled")
	await _key(KEY_ESCAPE)
	StreamRouter.receive({"type": "report", "won": true, "world": "Castle", "summary": "Done."})
	await _key(KEY_ESCAPE)
	assert_true(main.menu.visible)
	assert_false(_menu_text().contains("when the game ends"))
	main.menu.selected = 4
	await _key(KEY_ENTER)
	assert_false(main.menu.visible)
	var echoes := StreamRouter.messages("command").filter(func(m): return m.get("kind") == "echo")
	assert_string_contains(str(echoes[-1]), "leave", "the menu sends leave")
