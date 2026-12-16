extends GutTest
## Starts the real bundled server. Runs only when $BELLWEATHER_SERVER names
## one (with worlds/ beside it), since the client's own build has no Go:
##   BELLWEATHER_SERVER=/path/server/bellweather-server godot --headless -s addons/gut/gut_cmdln.gd


func test_starts_reports_its_url_and_stops():
	if LocalServer.find_binary() == "":
		pending("set BELLWEATHER_SERVER to run this")
		return
	var server := LocalServer.new()
	add_child_autofree(server)
	var url: String = await server.wait_url()
	assert_eq(server.error, "")
	assert_string_starts_with(url, "ws://127.0.0.1:")
	var ws := WebSocketPeer.new()
	assert_eq(ws.connect_to_url(url), OK)
	var deadline := Time.get_ticks_msec() + 5000
	while ws.get_ready_state() != WebSocketPeer.STATE_OPEN and Time.get_ticks_msec() < deadline:
		ws.poll()
		await get_tree().process_frame
	assert_eq(ws.get_ready_state(), WebSocketPeer.STATE_OPEN)
	ws.close()
	var pid := server._pid
	server.stop()
	# The engine reaps the process once stopped, so ask the system instead.
	assert_ne(OS.execute("kill", ["-0", str(pid)]), 0, "the server process is gone")


func test_a_missing_server_fails_cleanly():
	var server := LocalServer.new()
	add_child_autofree(server)
	if LocalServer.find_binary() != "":
		pending("only without BELLWEATHER_SERVER")
		return
	assert_eq(await server.wait_url(), "")
	assert_string_contains(server.error, "isn't bundled")


func test_the_bundled_server_is_beside_the_executable_or_in_mac_resources():
	assert_eq(LocalServer.bundled_dir_for("/opt/bells/bells.x86_64", "Linux"), "/opt/bells/server")
	assert_eq(LocalServer.bundled_dir_for("C:/Games/Bells/bells.exe", "Windows"), "C:/Games/Bells/server")
	assert_eq(LocalServer.bundled_dir_for("/Applications/Bells.app/Contents/MacOS/Bells", "macOS"),
		"/Applications/Bells.app/Contents/Resources/server")
