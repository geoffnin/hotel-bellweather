extends SceneTree
## Plays a short scripted session against the game server and saves
## screenshots. Needs a display, so run it under Xvfb:
##   BELLWEATHER_SERVER=bin/bellweather-server \
##   xvfb-run -a -s "-screen 0 1280x800x24" godot --path client \
##     --rendering-driver opengl3 --audio-driver Dummy \
##     --script res://tools/screenshot.gd -- OUT_DIR [scenario] [ws://URL]
## "tour" (the default), "small", "menu", "hotel", "suggest", "talk", "look", "follow", "speech", "playground" and "glyphs" start the bundled server
## ($BELLWEATHER_SERVER, with worlds/ beside it), or play on the server at
## URL when one is given.
## The "map_glyphs" scenario draws a fixture at native and enlarged size.
## The "local" scenario starts the bundled server ($BELLWEATHER_SERVER) and
## plays the "worlds" scenario on it, through to the report and leaving.
## "leave" starts it too, and has the host leave a game under way; "logs"
## starts it and shows where its games write their logs.
## "host" and "guest" play one game on two clients through a relay; run host
## first, then guest, in two processes:
##   ... -- OUT_DIR host http://127.0.0.1:8787
##   ... -- OUT_DIR guest http://127.0.0.1:8787
## The host writes the online code to OUT_DIR/online-code.txt for the guest,
## after deleting any left from an earlier run (start the host first). The
## host needs a bundled server; the guest joins with or without one. Each
## exits non-zero unless they hear each other (tests/networks runs them on
## networks that can't reach each other).

var main: Control
var settings: Node
var out_dir := "user://screenshots"
## Set when a scenario couldn't play, so the run exits with an error.
var failed := false


func _initialize() -> void:
	var args := OS.get_cmdline_user_args()
	if args.size() > 0:
		out_dir = args[0]
	var scenario := args[1] if args.size() > 1 else "tour"
	DirAccess.make_dir_recursive_absolute(out_dir)
	settings = root.get_node("Settings")
	if scenario == "map_glyphs":
		await map_glyphs()
		quit()
		return
	if scenario == "grid":
		await grid()
		quit()
		return
	if scenario == "small":
		DisplayServer.window_set_size(Vector2i(960, 600))
		root.size = Vector2i(960, 600)
	elif scenario == "title_small":
		DisplayServer.window_set_size(Vector2i(640, 480))
		root.size = Vector2i(640, 480)
	else:
		root.size = Vector2i(1280, 800)
	main = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	root.add_child(main)
	if scenario in ["tour", "live", "small", "menu", "hotel", "suggest", "talk", "look", "follow", "speech", "playground", "glyphs"]:
		var url: String = args[2] if args.size() > 2 else ""
		if url == "":
			var server := LocalServer.new()
			main.add_child(server)
			url = await server.wait_url()
			if url == "":
				push_error("%s Set BELLWEATHER_SERVER, or pass a ws:// URL." % server.error)
				quit(1)
				return
		main.use_source(NetServer.new(url, "Geoff"))
		await call("live" if scenario == "tour" else scenario)
		quit(1 if failed else 0)
		return
	if scenario in ["local", "leave", "logs"]:
		main.local_server = LocalServer.new()
		main.add_child(main.local_server)
		main.local_server.start()
		main.show_title(LaunchOptions.parse(["--server=local", "--name=Geoff"]))
		await main.local_server.wait_url()
		if scenario == "logs":
			await logs()
		elif scenario == "leave":
			await host_leaves()
		else:
			await worlds(true)
		quit()
		return
	if scenario in ["host", "guest"]:
		if scenario == "host":
			# Before anything waits, so a guest can't read a code from an earlier run.
			DirAccess.remove_absolute(out_dir.path_join("online-code.txt"))
		var o := LaunchOptions.parse(["--server=local", "--name=" + ("Geoff" if scenario == "host" else "Maya"), "--relay=" + args[2]])
		main.local_server = LocalServer.new()
		main.local_server.relay = o.relay
		main.add_child(main.local_server)
		main.local_server.start()
		main.show_title(o)
		await main.local_server.wait_url()
		await call(scenario)
		quit(1 if failed else 0)
		return
	if scenario == "worlds":
		main.show_title(LaunchOptions.parse(["--server=" + (args[2] if args.size() > 2 else "ws://127.0.0.1:3000/ws"), "--name=Geoff"]))
		await worlds()
		quit()
		return
	await call(scenario)
	quit()


func wait(seconds: float) -> void:
	await create_timer(seconds).timeout


func shot(file: String) -> void:
	await process_frame
	await RenderingServer.frame_post_draw
	var img := root.get_texture().get_image()
	img.save_png(out_dir.path_join(file + ".png"))
	print("saved ", file)


func type_line(text: String, submit := true) -> void:
	var input: LineEdit = main.input
	for ch in text:
		input.insert_text_at_caret(ch)
		await wait(0.03)
	if submit:
		input.text_submitted.emit(input.text)


## Types create with a world (the hotel by default) and returns the game's code.
func create_game(world := "hotel") -> String:
	await wait(1.0)
	await type_line("create " + world)
	for i in 50:
		await wait(0.1)
		var code := str(main.source._view.get("code", ""))
		if code != "":
			return code
	push_error("no game code after create; is the server up?")
	failed = true
	return ""


## The hotel world: log in, start a game, walk.
func live() -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	await wait(1.5)
	await shot("live-lobby")
	var code := await create_game()
	if code == "":
		return
	# A second player joins with the invite code, off screen.
	var url: String = main.source.url
	var maya := NetServer.new(url, "Maya", code)
	main.add_child(maya)
	maya.start()
	# Ride lines drip in while you wait (a world with a short ride_ms helps).
	await wait(4.0)
	await type_line("look radio")
	await wait(0.4)
	await type_line("use radio")
	await wait(0.4)
	await type_line("open glove compartment")
	await wait(3.0)
	await shot("live-car")
	await type_line("start")
	# The arrival plays out line by line before the foyer (about 12 s in
	# the shipped hotel world).
	await wait(13.0)
	await type_line("look clerk")
	await wait(0.4)
	await type_line("ask clerk where is the lounge")
	await wait(0.6)
	await shot("live-arrived")
	await type_line("north")
	await wait(0.6)
	await type_line("north")
	await wait(0.6)
	await type_line("south")
	await wait(0.6)
	await type_line("south")
	await wait(0.8)
	maya.send_intent(1, "east")
	await wait(0.8)
	await type_line("look at the clock")
	await wait(0.6)
	await shot("live-walked")


## The hotel on the new engine core, played to the end: the elevator
## (the staff key from the lounge, the keyhole, the ride down), the
## exchange, the laundry press, and Maya answering the phone in the
## unnumbered room for the final report. Needs the bell rung first, so the
## unnumbered door is open.
## Completion as you type: a person after talk in gray, nothing yet after
## a bare verb, only what can be used after use, and nothing for what is
## said after the person.
func suggest() -> void:
	settings.effects_enabled = false
	settings.changed.emit()
	var code := await create_game("hotel")
	if code == "":
		return
	await wait(1.0)
	await type_line("start")
	await wait(13.0)
	await type_line("talk cl", false)
	await wait(0.3)
	await shot("suggest-ghost")
	main.input.clear()
	await type_line("look ", false)
	await wait(0.3)
	await shot("suggest-bare")
	main.input.clear()
	await type_line("use b", false)
	await wait(0.3)
	await shot("suggest-use")
	main.input.clear()
	await type_line("ask clerk about the b", false)
	await wait(0.3)
	await shot("suggest-free")


## Talking to the clerk with say and the words for it: asked, told and
## discussed, each heard by the room, and something said to no one.
func talk() -> void:
	settings.effects_enabled = false
	settings.changed.emit()
	var code := await create_game("hotel")
	if code == "":
		return
	await wait(1.0)
	await type_line("start")
	await wait(13.0)
	await type_line("say good evening")
	await type_line("say to clerk where is the lounge?")
	await type_line("ask clerk about the bell")
	await type_line("discuss the hotel with the clerk")
	await type_line("tell clerk your name, please")
	await wait(0.5)
	await shot("talk-say")


## Looking through exits: at the banking hall from the foyer, then, in
## the vault, once use has knocked on box 12, at the cinema it opens.
func look() -> void:
	settings.effects_enabled = false
	settings.changed.emit()
	var code := await create_game("hotel")
	if code == "":
		return
	await wait(1.0)
	await type_line("start")
	await wait(13.0)
	await type_line("look east")
	await type_line("east")
	await type_line("north")
	await type_line("east")
	await type_line("use box 12")
	await type_line("look south")
	await wait(0.5)
	await shot("look-through")


## Following another player: Geoff follows Maya, who walks two rooms
## (off screen), so he walks with her; then he stops.
func follow() -> void:
	settings.effects_enabled = false
	settings.changed.emit()
	var code := await create_game("hotel")
	if code == "":
		return
	var maya := NetServer.new(main.source.url, "Maya", code)
	main.add_child(maya)
	maya.start()
	await wait(1.5)
	await type_line("start")
	await wait(13.0)
	await type_line("follow maya")
	await wait(0.6)
	maya.send_intent(1, "north")
	await wait(0.8)
	maya.send_intent(2, "north")
	await wait(0.8)
	await type_line("unfollow")
	await wait(0.6)
	await shot("follow")


## Three players talk in the foyer, among what happens around them: each
## player's words in a colour of their own, apart from the narration.
func speech() -> void:
	settings.effects_enabled = false
	settings.changed.emit()
	var code := await create_game("hotel")
	if code == "":
		return
	var url: String = main.source.url
	var maya := NetServer.new(url, "Maya", code)
	var bo := NetServer.new(url, "Bo", code)
	for p in [maya, bo]:
		main.add_child(p)
		p.start()
	await wait(2.0)
	await type_line("start")
	await wait(13.0)
	maya.send_intent(1, "say is anyone else hearing that bell?")
	await wait(0.6)
	bo.send_intent(1, "look at the clock")
	await wait(0.6)
	bo.send_intent(2, "say only when I stand by the stairs")
	await wait(0.6)
	await type_line("say then let's ask the clerk")
	await wait(0.6)
	maya.send_intent(2, "ask clerk about the bell")
	await wait(0.8)
	bo.send_intent(3, "north")
	await wait(0.6)
	bo.send_intent(4, "shout the lounge is through here")
	await wait(0.6)
	await type_line("say to clerk thank you")
	await wait(0.8)
	await shot("speech")


func hotel() -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	var code := await create_game("hotel")
	if code == "":
		return
	var maya := NetServer.new(main.source.url, "Maya", code)
	main.add_child(maya)
	maya.start()
	await wait(1.5)
	await type_line("start")
	# Four arrival lines, three seconds apart.
	await wait(13.0)
	await type_line("use bell")
	await wait(0.5)
	await type_line("ask clerk about the bell")
	await wait(0.6)
	await shot("hotel-bell")
	# The staff key is in the lounge, west through the lobby.
	for dir in ["west", "west"]:
		await type_line(dir)
		await wait(0.4)
	await type_line("take key")
	await wait(0.4)
	# Through the back hall into the long gallery, and west to the
	# service elevator.
	for dir in ["east", "north", "north", "west", "west"]:
		await type_line(dir)
		await wait(0.4)
	# The car is in the basement: the shaft west of the service passage is
	# a dotted outline, on a ground floor that reads like the building.
	await shot("hotel-ground")
	await type_line("press button")
	await wait(4.6)
	await type_line("west")
	await wait(0.5)
	await type_line("use keyhole")
	await wait(0.4)
	# In the car: its grille opens east onto the service passage.
	await shot("hotel-car")
	await type_line("press b")
	await wait(1.0)
	await shot("hotel-lift")
	await wait(4.2)
	# Arrived in the basement: the grille opens east onto the exchange.
	await shot("hotel-car-cellar")
	await type_line("east")
	await wait(0.5)
	await type_line("use moon")
	await wait(0.4)
	await type_line("use crown")
	await wait(0.4)
	await type_line("use lever")
	await wait(0.6)
	await shot("hotel-exchange")
	# A full command pane with gray text: the prompt stays on screen, and
	# the history gives up the room.
	await type_line("read l", false)
	await wait(0.4)
	await shot("hotel-full")
	main.input.clear()
	await type_line("west")
	await wait(0.5)
	await type_line("press g")
	await wait(4.6)
	# Kit's tag is in the cellar, down the kitchen stairs, and the press in
	# the laundry west of it.
	for dir in ["east", "north", "west"]:
		await type_line(dir)
		await wait(0.4)
	await type_line("take tag")
	await wait(0.4)
	await type_line("west")
	await wait(0.5)
	await type_line("use press")
	await wait(0.8)
	await shot("hotel-cellar")
	for dir in ["east", "east", "south", "west"]:
		await type_line(dir)
		await wait(0.4)
	await type_line("press b")
	await wait(4.6)
	await type_line("east")
	await wait(0.5)
	await type_line("use lever")
	await wait(1.0)
	# The staff key also takes the car to the closed second floor, where
	# the back stair down is bolted on this side.
	await type_line("west")
	await wait(0.5)
	await type_line("press 2")
	await wait(12.8)
	for dir in ["east", "north", "north"]:
		await type_line(dir)
		await wait(0.4)
	await type_line("open bolt")
	await wait(0.5)
	await shot("hotel-second")
	# Down the back stair, and round the first floor's U of numbered doors.
	for dir in ["west", "south", "south", "south", "east", "east", "east", "east", "east", "north", "north"]:
		await type_line(dir)
		await wait(0.4)
	await shot("hotel-first")
	var id := 1
	for dir in ["north", "north", "west", "south"]:
		maya.send_intent(id, dir)
		id += 1
		await wait(0.4)
	maya.send_intent(id, "use phone")
	await wait(1.5)
	await shot("hotel-report")


## The Bellweather Annex, the playground for the new engine core: the
## desk bell, the floor plan, the glass cabinet, the wet paint, the secret stair, the dark
## cellar and the lift. A second player rings the bell from the lobby.
func playground() -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	var code := await create_game("playground")
	if code == "":
		return
	var maya := NetServer.new(main.source.url, "Maya", code)
	main.add_child(maya)
	maya.start()
	await wait(1.5)
	await type_line("ring bell")
	await wait(0.5)
	# The plan puts the first floor on this player's map, not Maya's.
	await type_line("read plan")
	await wait(0.5)
	await type_line("west")
	await wait(0.5)
	await type_line("look cabinet")
	await wait(0.4)
	await type_line("take key")
	await wait(0.4)
	await type_line("take umbrella")
	await wait(0.4)
	await type_line("inventory")
	await wait(0.6)
	await shot("playground-cabinet")
	await type_line("east")
	await wait(0.5)
	maya.send_intent(1, "ring bell")
	await wait(0.4)
	await type_line("north")
	await wait(0.5)
	await type_line("north")
	await wait(0.5)
	await type_line("pull candlestick")
	await wait(0.5)
	await type_line("take lamp")
	await wait(0.4)
	await type_line("down")
	await wait(0.6)
	await shot("playground-dark")
	await type_line("light lamp")
	await wait(0.4)
	await type_line("look")
	await wait(0.4)
	await shot("playground-lit")
	await type_line("take bottle")
	await wait(0.4)
	await type_line("south")
	await wait(0.5)
	await type_line("wash")
	await wait(0.5)
	await type_line("press button")
	# The car comes down one floor, three seconds a floor.
	await wait(3.6)
	await type_line("east")
	await wait(0.5)
	await type_line("press 1")
	await wait(6.6)
	await type_line("go out")
	await wait(0.8)
	await shot("playground-lift")


## The playground's map drawn from its glyph library: the key shows in
## the lost-property room until it's taken, the wet corridor carries a
## green dot, and the door of Room 101 is barred until it's unlocked.
func glyphs() -> void:
	settings.effects_enabled = false
	settings.screen_shader = false
	settings.changed.emit()
	var code := await create_game("playground")
	if code == "":
		return
	await wait(1.5)
	await type_line("west")
	await wait(0.5)
	await type_line("look cabinet")
	await wait(0.4)
	await type_line("east")
	await wait(0.4)
	await type_line("north")
	await wait(0.6)
	await shot("glyphs-key")
	await type_line("south")
	await wait(0.4)
	await type_line("west")
	await wait(0.4)
	await type_line("take key")
	await wait(0.4)
	await type_line("east")
	await wait(0.4)
	await type_line("north")
	await wait(0.4)
	await type_line("up")
	await wait(0.5)
	await type_line("south")
	await wait(0.6)
	await shot("glyphs-locked")
	await type_line("unlock door")
	await wait(0.6)
	await shot("glyphs-unlocked")
	await type_line("north")
	await wait(0.4)
	await type_line("down")
	await wait(0.4)
	await type_line("north")
	await wait(0.6)
	await shot("glyphs-secret")
	await type_line("tilt candlestick")
	await wait(0.6)
	await shot("glyphs-secret-found")


## Against a server offering several worlds: Start Game asks which, then
## The King's Road's lobby opens onto the castle at the start, and sealing
## the pardon with the signet ring ends it in the final report.
## wait_for_worlds: wait for the server's world list rather than a fixed time.
## The terminal's logs command, on the bundled server.
func logs() -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.3)
	await press(KEY_ENTER)
	await wait(1.5)
	await type_title("help")
	await press(KEY_ENTER)
	await type_title("logs")
	await press(KEY_ENTER)
	main.title.blink_on = true
	await shot("terminal-logs")


func worlds(wait_for_worlds := false) -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.3)
	await press(KEY_ENTER)
	await wait(1.5)
	var deadline := Time.get_ticks_msec() + 10000
	while wait_for_worlds and main.title.worlds.is_empty() and Time.get_ticks_msec() < deadline:
		await wait(0.1)
	if wait_for_worlds and main.title.worlds.is_empty():
		push_error("no world list from the server after 10 s; stopping")
		quit(1)
		await process_frame
		return
	await type_title("ls")
	await press(KEY_ENTER)
	await type_title("start kings")
	await press(KEY_TAB)
	main.title.blink_on = true
	await shot("worlds-pick")
	await press(KEY_ENTER)
	await wait(1.5)
	await type_line("look tree")
	await wait(0.4)
	await type_line("east")
	await wait(0.6)
	await type_line("north")
	await wait(0.6)
	await shot("worlds-lobby")
	await type_line("start")
	await wait(10.0)
	await type_line("north")
	await wait(0.6)
	await type_line("north")
	await wait(0.6)
	await type_line("look steward")
	await wait(0.4)
	await type_line("ask steward who are you")
	await wait(0.6)
	await type_line("look")
	await wait(0.6)
	await shot("worlds-castle")
	# Under the kitchen flagstone to the ring, and back up to seal the pardon.
	await type_line("west")
	await wait(0.6)
	await type_line("open flagstone")
	await wait(0.6)
	await type_line("down")
	await wait(0.6)
	await type_line("west")
	await wait(0.6)
	await type_line("take ring")
	await wait(0.6)
	await type_line("up")
	await wait(0.6)
	await type_line("east")
	await wait(0.6)
	await type_line("seal pardon")
	await wait(0.6)
	await wait(1.0)
	await shot("worlds-report")
	await leave_by_menu("worlds-menu-leave")
	await shot("worlds-left")


## Esc, then Leave game: back to the terminal.
func leave_by_menu(file: String) -> void:
	await game_key(KEY_ESCAPE)
	main.menu.selected = main.menu.items.map(func(i): return i.id).find("leave")
	main.menu.queue_redraw()
	await wait(0.3)
	await shot(file)
	await game_key(KEY_ENTER)
	await wait(1.5)


## A key pressed in the game, where the menu and the prompt take it.
func game_key(keycode: Key) -> void:
	var k := InputEventKey.new()
	k.pressed = true
	k.keycode = keycode
	root.push_input(k)
	await wait(0.05)


## The host leaves a game under way from the terminal's start: the menu
## warns that it ends the game for everyone, and leaving goes back to the
## terminal.
func host_leaves() -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.3)
	await press(KEY_ENTER)
	var deadline := Time.get_ticks_msec() + 10000
	while main.title.worlds.is_empty() and Time.get_ticks_msec() < deadline:
		await wait(0.1)
	await type_title("start hotel")
	await press(KEY_ENTER)
	await wait(1.5)
	await type_line("look")
	await wait(0.6)
	await leave_by_menu("host-menu-leave")
	await shot("host-left")
	# And straight into another game.
	await type_title("start kings-road")
	await press(KEY_ENTER)
	await wait(1.5)
	await shot("host-again")


func grid() -> void:
	DisplayServer.window_set_size(Vector2i(1280, 800))
	root.size = Vector2i(1280, 800)
	var bg := ColorRect.new()
	bg.color = DefaultStyle.BACKGROUND
	bg.size = Vector2(1280, 800)
	root.add_child(bg)
	var g: Control = load("res://scenes/cell_grid.tscn").instantiate()
	g.position = Vector2(20, 20)
	root.add_child(g)
	await wait(0.3)
	await shot("00-cell-grid")


## The same session in a smaller window: panes re-flow in whole cells.
func small() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await create_game()
	await type_line("look")
	await wait(0.6)
	await type_line("help")
	await wait(0.6)
	await type_line("look radio")
	await wait(1.0)
	await type_line("north", false)
	await shot("05-small-window")


## A fixture for the locked doorway and lift glyphs at native resolution
## and enlarged. Both orientations use the same upright lock, and the lift
## is shown with and without the current-room fill.
func map_glyphs() -> void:
	DisplayServer.window_set_size(Vector2i(1280, 800))
	root.size = Vector2i(1280, 800)
	var bg := ColorRect.new()
	bg.color = MapView.BG
	bg.size = Vector2(1280, 800)
	root.add_child(bg)
	var nodes := {
		"car": {"at": [0, 0], "state": "visited", "glyphs": [{"shape": "box"}, {"shape": "icon", "symbol": "lift"}, {"shape": "doorway", "side": "e"}]},
		"hall": {"at": [1, 0], "state": "visited", "glyphs": [{"shape": "box"}, {"shape": "doorway", "side": "w"}, {"shape": "locked", "side": "e"}, {"shape": "locked", "side": "n"}, {"shape": "doorway", "side": "s"}]},
		"east": {"at": [2, 0], "state": "remembered", "glyphs": [{"shape": "box"}, {"shape": "locked", "side": "w"}]},
		"north": {"at": [1, -1], "state": "remembered", "glyphs": [{"shape": "box"}, {"shape": "locked", "side": "s"}]},
		"south": {"at": [1, 1], "state": "visited", "glyphs": [{"shape": "box"}, {"shape": "doorway", "side": "n"}]},
	}
	for i in 2:
		var here := "car" if i == 0 else "south"
		var y := 40.0 + i * 380.0
		for zoom in [1, 3]:
			var x := 80.0 if zoom == 1 else 480.0
			var title := Label.new()
			title.text = ("In elevator" if i == 0 else "Outside elevator") + (" — native size" if zoom == 1 else " — enlarged 3×")
			title.position = Vector2(x, y)
			title.add_theme_color_override("font_color", MapView.VISITED)
			root.add_child(title)
			var m := MapView.new()
			m.follow_speed = 0.0
			m.position = Vector2(x, y + 30)
			m.size = Vector2(220, 110)
			m.scale = Vector2.ONE * zoom
			root.add_child(m)
			m.set_data({"nodes": nodes, "edges": [], "here": here, "glyphs": true})
			m.camera = m.node_pos("hall")
			m.camera_drawn = m.camera
			m.queue_redraw()
	await wait(0.3)
	await shot("padlock-arrows")


## Every default icon in a room box, for checking size and centring.
func icon_sheet() -> void:
	main.visible = false
	var bg := ColorRect.new()
	bg.color = MapView.BG
	bg.size = Vector2(1280, 800)
	root.add_child(bg)
	var m := MapView.new()
	m.follow_speed = 0.0
	m.size = Vector2(1280, 200)
	root.add_child(m)
	var nodes := {}
	var i := 0
	for k in MapView.ICONS:
		nodes[k] = {"at": [i % 12 * 2, i / 12 * 2], "state": "visited", "icon": k}
		i += 1
	nodes["here"] = {"at": [-4, 0], "state": "visited", "icon": "bed"}
	m.set_data({"nodes": nodes, "edges": [], "here": "here"})
	await wait(0.3)
	await shot("29-icon-sheet")


## Waits up to `secs` for `ready` to be true. If it never is, says what
## didn't come and quits with an error, so a run never hangs.
func until(ready: Callable, what: String, secs := 60.0) -> bool:
	var deadline := Time.get_ticks_msec() + int(secs * 1000)
	while not ready.call():
		if Time.get_ticks_msec() > deadline:
			push_error("no %s after %d s; stopping" % [what, secs])
			quit(1)
			await process_frame
			return false
		await wait(0.2)
	return true


## Starts a game, shares it, and waits for the guest to arrive.
func host() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await press(KEY_ENTER)
	if not await until(func(): return not main.title.worlds.is_empty(), "the world list"):
		return
	await wait(0.5)
	await type_title("start kings-road")
	await press(KEY_ENTER)
	await wait(1.5)
	await type_line("share")
	if not await until(func(): return str(main.source._view.get("online", "")) != "", "an online code"):
		return
	var code := str(main.source._view.get("online", ""))
	# Written whole, then renamed, so the guest never reads half a file.
	var f := FileAccess.open(out_dir.path_join("online-code.tmp"), FileAccess.WRITE)
	f.store_string(code)
	f.close()
	DirAccess.rename_absolute(out_dir.path_join("online-code.tmp"), out_dir.path_join("online-code.txt"))
	await shot("online-host-shared")
	# The game view only changes on our own requests, so listen for the
	# server's word that the guest arrived.
	var arrived := [false]
	main.source.message_received.connect(func(m: Dictionary):
		if "Maya" in str(m.get("text", "")):
			arrived[0] = true)
	if not await until(func(): return arrived[0], "the guest"):
		return
	await wait(1.0)
	await type_line("say Welcome to the castle, Maya!")
	if not await until(func(): return heard("Thanks, Geoff"), "reply from the guest"):
		return
	await wait(1.0)
	await shot("online-host-together")
	await wait(3.0)


## Joins the host's game by its online code.
func guest() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	var path := out_dir.path_join("online-code.txt")
	if not await until(func(): return FileAccess.file_exists(path), "the host's online code"):
		return
	var code := FileAccess.get_file_as_string(path).strip_edges()
	await press(KEY_ENTER)
	await wait(1.0)
	await type_title("join " + code.insert(4, "-").to_lower())
	main.title.blink_on = true
	await shot("online-guest-join")
	await press(KEY_ENTER)
	if not await until(func(): return not main.title.visible, "game joined through the relay"):
		return
	if not await until(func(): return heard("Welcome to the castle"), "welcome from the host"):
		return
	await type_line("say Thanks, Geoff!")
	await wait(2.0)
	await shot("online-guest-joined")
	await wait(8.0)  # Stay while the host takes its picture.


## Whether any stream has a message containing `text`.
func heard(text: String) -> bool:
	var router: Node = root.get_node("StreamRouter")
	for stream in router.lists:
		for m in router.messages(stream):
			if text in str(m.get("text", "")):
				return true
	return false


func press(keycode: Key, unicode := 0) -> void:
	var k := InputEventKey.new()
	k.pressed = true
	k.keycode = keycode
	k.unicode = unicode
	main.title.handle_key(k)
	await wait(0.05)


func type_title(text: String) -> void:
	for ch in text:
		await press(KEY_NONE, ch.unicode_at(0))


## The terminal: the login line, then ls, help and a mistyped world.
func title() -> void:
	settings.screen_shader = true
	settings.changed.emit()
	main.show_title(LaunchOptions.parse(["--name=Geoff"]))
	await wait(0.6)
	main.title.blink_on = true
	await shot("title-login")
	await press(KEY_ENTER)
	main.title.set_worlds([{"id": "hotel", "name": "Hotel Bellweather"}, {"id": "kings-road", "name": "The King's Road"}])
	for cmd in ["ls", "run castle", "help"]:
		await type_title(cmd)
		await press(KEY_ENTER)
	await type_title("run ki")
	await press(KEY_TAB)
	await wait(0.3)
	await shot("title-shell")
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.3)
	await shot("title-plain")


## A small window scales the whole 16:10 screen down; nothing re-lays out.
func title_small() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	main.show_title(LaunchOptions.parse(["--name=Geoff"]))
	await wait(0.6)
	await shot("title-small")


## Esc's game menu over a game, then with leave offered after the end.
func menu() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await create_game()
	await type_line("look")
	await wait(0.8)
	main.menu.finished = false
	main.menu.open()
	await wait(0.2)
	await shot("menu-playing")
	main.menu.close()
	root.get_node("StreamRouter").receive({"type": "report", "won": true, "world": "Hotel Bellweather",
		"title": "Victory", "summary": "Geoff rings the bell. Room 12 answers at last.",
		"stats": ["Party size   2", "Time   12:34", "Rooms on your map   9", "Items carried   3"]})
	main.menu.finished = true
	main.menu.open()
	main.menu.selected = 4
	main.menu.queue_redraw()
	await wait(0.2)
	await shot("menu-finished")
