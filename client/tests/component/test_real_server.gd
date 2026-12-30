extends GutTest
## The client against the real game server: everything the panes and
## streams show comes from it. Runs when $BELLWEATHER_SERVER names a server
## binary with worlds/ beside it (the Dockerfile's test stage sets one up):
##   BELLWEATHER_SERVER=/path/server/bellweather-server godot --headless -s addons/gut/gut_cmdln.gd

var main: Control
var server: LocalServer
var net: NetServer


func before_each():
	if LocalServer.find_binary() == "":
		return
	StreamRouter.reset()
	main = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	add_child_autofree(main)
	server = LocalServer.new()
	add_child_autofree(server)
	var url: String = await server.wait_url()
	assert_eq(server.error, "")
	net = NetServer.new(url, "Geoff")
	await main.use_source(net)
	await until(func(): return not net.worlds.is_empty(), "logged in")
	net.create_game_of("hotel")
	await until(func(): return main.room_info.info.get("name", "") != "", "the room pane")


func after_each():
	if server:
		server.stop()


func until(ok: Callable, what: String) -> void:
	var deadline := Time.get_ticks_msec() + 10000
	while not ok.call() and Time.get_ticks_msec() < deadline:
		await get_tree().process_frame
	assert_true(ok.call(), "waited for %s" % what)


func send(text: String) -> void:
	main.input.text = text
	main._on_submit(text)


func command_messages() -> Array:
	return StreamRouter.messages("command")


func test_the_panes_come_from_the_server():
	if not net:
		pending("set BELLWEATHER_SERVER to run this")
		return
	assert_eq(main.room_info.info.name, "The car")
	assert_false(main.map_view.data.is_empty(), "the hotel's rooms are plotted")
	assert_eq(main.vocab.verb_style("ask"), "verb.social")
	assert_eq(main.vocab.verb_style("look"), "verb")
	assert_eq(main.vocab.speech, ["say", "shout", "yell", "ask", "tell", "discuss"])
	# Each verb offers only what it can act on: the radio after use, and
	# nothing after say in the car, where no one answers.
	assert_has(main.vocab.acts_on("use"), "radio")
	assert_does_not_have(main.vocab.acts_on("use"), "windshield")
	assert_eq(main.vocab.acts_on("say"), [])


func test_the_server_says_who_starts():
	if not net:
		pending("set BELLWEATHER_SERVER to run this")
		return
	await until(func(): return command_messages().any(func(m): return m.get("kind") == "lobby"), "the lobby notice")
	var notice: Dictionary = command_messages().filter(func(m): return m.get("kind") == "lobby")[-1]
	assert_string_contains(str(notice.text), "Type start when everyone's in.")


func test_help_arrives_styled():
	if not net:
		pending("set BELLWEATHER_SERVER to run this")
		return
	send("help")
	await until(func(): return command_messages().any(func(m): return m.get("kind") == "help"), "help")
	var help: Dictionary = command_messages().filter(func(m): return m.get("kind") == "help")[-1]
	assert_eq(help.runs[0].style, "panel.heading")
	assert_true(help.runs.any(func(r): return r.get("style") == "verb" and r.text == "look"))


func test_looking_titles_the_room():
	if not net:
		pending("set BELLWEATHER_SERVER to run this")
		return
	send("look")
	var titled := func(m): return m.get("runs") is Array and not m.runs.is_empty() and m.runs[0].get("style") == "room.title"
	await until(func(): return command_messages().any(titled), "the room")
	var room: Dictionary = command_messages().filter(titled)[-1]
	assert_eq(room.runs[0], {"text": "The car", "style": "room.title"})
