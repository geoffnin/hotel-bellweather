extends SceneTree
## Plays a short scripted session against FakeServer and saves screenshots.
## Needs a display, so run it under Xvfb:
##   xvfb-run -a -s "-screen 0 1280x800x24" godot --path client \
##     --rendering-driver opengl3 --audio-driver Dummy \
##     --script res://tools/screenshot.gd -- OUT_DIR [scenario]
## The "live" scenario plays against a real server instead:
##   ... -- OUT_DIR live ws://127.0.0.1:3000/ws
## The "local" scenario starts the bundled server ($BELLWEATHER_SERVER) and
## plays the "worlds" scenario on it.
## "host" and "guest" play one game on two clients through a relay, each
## with its own bundled server; run host first, then guest, in two processes:
##   ... -- OUT_DIR host http://127.0.0.1:8787
##   ... -- OUT_DIR guest http://127.0.0.1:8787
## The host writes the online code to OUT_DIR/online-code.txt for the guest,
## after deleting any left from an earlier run (start the host first).

var main: Control
var settings: Node
var out_dir := "user://screenshots"


func _initialize() -> void:
	var args := OS.get_cmdline_user_args()
	if args.size() > 0:
		out_dir = args[0]
	var scenario := args[1] if args.size() > 1 else "tour"
	DirAccess.make_dir_recursive_absolute(out_dir)
	settings = root.get_node("Settings")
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
	if scenario == "live":
		main.use_source(NetServer.new(args[2] if args.size() > 2 else "ws://127.0.0.1:3000/ws", "Geoff"))
		await live()
		quit()
		return
	if scenario == "local":
		main.local_server = LocalServer.new()
		main.add_child(main.local_server)
		main.local_server.start()
		main.show_title(LaunchOptions.parse(["--server=local", "--name=Geoff"]))
		await main.local_server.wait_url()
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
		quit()
		return
	if scenario == "worlds":
		main.show_title(LaunchOptions.parse(["--server=" + (args[2] if args.size() > 2 else "ws://127.0.0.1:3000/ws"), "--name=Geoff"]))
		await worlds()
		quit()
		return
	var fake := FakeServer.new()
	fake.ambient = false
	main.use_source(fake)
	await call(scenario, fake)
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


func tour(fake: FakeServer) -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	await wait(1.0)
	await type_line("look")
	await wait(0.8)
	await type_line("examine guest book")
	await wait(0.8)
	await type_line("talk clerk")
	await wait(0.8)
	fake._maya()
	fake._maya()
	await wait(0.6)
	await type_line("use bell")
	await wait(0.9)
	fake._chime()
	await wait(1.0)
	await type_line("say Is anyone else checked in", true)
	await wait(0.7)
	await type_line("xyzzy")
	await wait(1.2)
	await type_line("examine grand", false)
	await shot("01-plain-effects-idle")
	main.input.clear()
	# Near chime mid-pulse, and a pending echo.
	fake.latency_ms = 3000
	fake._chime()
	await type_line("north")
	await wait(0.35)
	await shot("02-near-chime-and-pending-echo")
	await wait(4.0)
	fake.latency_ms = 250
	await type_line("east")
	await wait(0.8)
	await type_line("east")
	await wait(0.5)
	await type_line("west")
	await wait(0.8)
	await type_line("restyle")
	await wait(1.0)
	await type_line("talk cl", false)
	await shot("03-server-restyle")
	main.input.clear()
	await type_line("restyle")
	await wait(0.8)
	settings.screen_shader = true
	settings.changed.emit()
	await type_line("help")
	await wait(1.0)
	await type_line("ask clerk about the vault", false)
	await shot("04-screen-shader")


## Against a real server (the hotel world): log in, start a game, walk.
func live() -> void:
	settings.effects_enabled = true
	settings.screen_shader = false
	settings.changed.emit()
	await wait(1.5)
	await shot("live-lobby")
	await type_line("create")
	var code := ""
	for i in 50:
		await wait(0.1)
		code = str(main.source._view.get("code", ""))
		if code != "":
			break
	if code == "":
		push_error("live: no game code after create; is the server up?")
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


## Against a server offering several worlds: Start Game asks which, then
## The King's Road's lobby opens onto the castle at the start.
## wait_for_worlds: wait for the server's world list rather than a fixed time.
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
func small(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.5)
	await type_line("look")
	await wait(0.6)
	await type_line("talk clerk")
	await wait(0.6)
	fake._maya()
	await type_line("examine reception desk")
	await wait(1.0)
	await type_line("north", false)
	await shot("05-small-window")


## Frames for a GIF of the effects, then near vs. distant with effects off.
func effects(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.5)
	await type_line("look")
	await wait(1.0)
	var frames := 0
	fake._chime()
	for i in 14:
		await shot("fx-%03d" % frames); frames += 1
		await wait(0.08)
	await type_line("use bell")
	for i in 30:
		await shot("fx-%03d" % frames); frames += 1
		await wait(0.08)
	fake.room = "hallway"
	fake._chime()
	for i in 20:
		await shot("fx-%03d" % frames); frames += 1
		await wait(0.08)
	await wait(6.0)
	settings.effects_enabled = false
	settings.changed.emit()
	fake.room = "foyer"
	fake._chime()
	fake.room = "hallway"
	fake._chime()
	await wait(0.3)
	await shot("06-effects-off-near-vs-distant")


## Walks a long way down the corridor: frames for a GIF of the map's camera.
func corridor(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	fake.latency_ms = 0
	fake.door_revealed = true
	await wait(0.5)
	var frames := 0
	for cmd in ["north", "east", "east", "east", "east", "east", "east", "east", "east", "east", "east", "east", "east", "west", "west", "west", "east", "east", "east", "east", "east", "east"]:
		main.input.text = cmd
		main._on_submit(cmd)
		for i in 4:
			await wait(0.07)
			await shot("cam-%03d" % frames); frames += 1
	await shot("07-corridor")


func colors(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	fake.latency_ms = 0
	await wait(0.5)
	for cmd in ["east", "west", "use bell", "north", "north", "east", "south"]:
		await type_line(cmd)
		await wait(0.3)
	fake._chime()
	await wait(0.8)
	await shot("08-map-colors")



## Stairs, the cellar hatch, the window and the mirror: ways off the map
## are marks on their room, and taking one switches maps.
func floors(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	fake.latency_ms = 0
	await wait(0.5)
	for cmd in ["east", "west", "north", "north", "climb out the window", "in the window"]:
		await type_line(cmd)
		await wait(0.3)
	await shot("20-ground-floor-marks")
	await type_line("go through the mirror")
	await wait(0.6)
	await shot("21-mirror-world")
	for cmd in ["mirror", "south", "up"]:
		await type_line(cmd)
		await wait(0.3)
	await wait(0.4)
	await shot("22-first-floor")


## Author-picked icons in rooms, beside the exit marks.
func icons(fake: FakeServer) -> void:
	fake.author_icons = true
	settings.screen_shader = false
	settings.changed.emit()
	fake.latency_ms = 0
	await wait(0.5)
	for cmd in ["east", "down"]:
		await type_line(cmd)
		await wait(0.2)
	await wait(0.4)
	await shot("28-icons-cellar")
	for cmd in ["up", "west", "north", "north", "use brass key", "east", "west", "climb out the window", "in the window"]:
		await type_line(cmd)
		await wait(0.2)
	await wait(0.4)
	await shot("24-icons-ground")
	for cmd in ["mirror", "west"]:
		await type_line(cmd)
		await wait(0.2)
	await wait(0.4)
	await shot("25-icons-mirror")
	for cmd in ["east", "mirror", "south", "up", "east"]:
		await type_line(cmd)
		await wait(0.2)
	await wait(0.4)
	await shot("26-icons-first")


## Every default icon in a room box, for checking size and centring.
func icon_sheet(_fake: FakeServer) -> void:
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


## Vehicles and zones: a lift between floors (the floor list on the right,
## the map dims while it moves), the lift away with its door locked until
## called, a parked cart, and the mirror world, a zone with no floors.
func vehicles(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	fake.latency_ms = 0
	await wait(0.5)
	for cmd in ["north", "west"]:
		await type_line(cmd)
		await wait(0.3)
	await shot("30-lift-ground")
	await type_line("press 1")
	await wait(1.0)
	await shot("31-lift-moving")
	await wait(2.5)
	for cmd in ["east", "east"]:
		await type_line(cmd)
		await wait(0.3)
	await shot("32-first-floor")
	# Down the stairs: the lift stays upstairs, so its door is locked.
	for cmd in ["west", "down", "west"]:
		await type_line(cmd)
		await wait(0.3)
	await shot("33-lift-away")
	await type_line("call lift")
	await wait(3.5)
	await shot("34-lift-called")
	fake.staff_unlocked = true
	for cmd in ["north", "east"]:
		await type_line(cmd)
		await wait(0.3)
	await shot("35-parked-cart")
	for cmd in ["west", "go through the mirror"]:
		await type_line(cmd)
		await wait(0.4)
	await shot("36-mirror-zone")


## Starts a game, shares it, and waits for the guest to arrive.
func host() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await press(KEY_ENTER)
	while main.title.worlds.is_empty():
		await wait(0.1)
	await wait(0.5)
	await type_title("start kings-road")
	await press(KEY_ENTER)
	await wait(1.5)
	await type_line("share")
	var code := ""
	while code == "":
		await wait(0.2)
		code = str(main.source._view.get("online", ""))
	# Written whole, then renamed, so the guest never reads half a file.
	var f := FileAccess.open(out_dir.path_join("online-code.tmp"), FileAccess.WRITE)
	f.store_string(code)
	f.close()
	DirAccess.rename_absolute(out_dir.path_join("online-code.tmp"), out_dir.path_join("online-code.txt"))
	await shot("online-host-shared")
	while main.source._view.get("players", []).size() < 2:
		await wait(0.2)
	await wait(1.0)
	await type_line("say Welcome to the castle, Maya!")
	await wait(4.0)
	await shot("online-host-together")
	await wait(3.0)


## Joins the host's game by its online code.
func guest() -> void:
	settings.screen_shader = false
	settings.changed.emit()
	var path := out_dir.path_join("online-code.txt")
	while not FileAccess.file_exists(path):
		await wait(0.2)
	var code := FileAccess.get_file_as_string(path).strip_edges()
	await press(KEY_ENTER)
	await wait(1.0)
	await type_title("join " + code.insert(4, "-").to_lower())
	main.title.blink_on = true
	await shot("online-guest-join")
	await press(KEY_ENTER)
	await wait(3.0)
	await type_line("look")
	await wait(3.0)
	await shot("online-guest-joined")
	await wait(8.0)  # Stay while the host takes its picture.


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
func title(_fake: FakeServer) -> void:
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
func title_small(_fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	main.show_title(LaunchOptions.parse(["--name=Geoff"]))
	await wait(0.6)
	await shot("title-small")


## Esc's game menu over a game, then with leave offered after the end.
func menu(fake: FakeServer) -> void:
	settings.screen_shader = false
	settings.changed.emit()
	await wait(0.5)
	await type_line("look")
	await wait(0.6)
	await type_line("talk clerk")
	await wait(0.8)
	main.menu.finished = false
	main.menu.open()
	await wait(0.2)
	await shot("menu-playing")
	main.menu.close()
	root.get_node("StreamRouter").receive({"type": "report", "won": true, "world": "Hotel Bellweather",
		"summary": "Geoff rings the bell. Room 12 answers at last.", "elapsed_ms": 754000,
		"party_size": 2, "rooms": 9, "carried": 3})
	main.menu.finished = true
	main.menu.open()
	main.menu.selected = 4
	main.menu.queue_redraw()
	await wait(0.2)
	await shot("menu-finished")
