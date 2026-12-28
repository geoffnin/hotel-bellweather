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


## A zip laid out like the one the Windows build carries inside its pack.
func _server_zip(path: String) -> void:
	var zip := ZIPPacker.new()
	assert_eq(zip.open(path), OK)
	zip.start_file(ServerBundle.binary_name())
	zip.write_file("not really a server".to_utf8_buffer())
	zip.close_file()
	zip.start_file("worlds/hotel/world.textproto")
	zip.write_file("# a world".to_utf8_buffer())
	zip.close_file()
	zip.close()


func test_a_server_inside_the_pack_is_unpacked_once_per_build():
	var dir := "user://test-embedded-server"
	ServerBundle._remove_tree(dir)
	DirAccess.make_dir_recursive_absolute(dir)
	var zip := dir.path_join("bundled.zip")
	_server_zip(zip)
	var into := dir.path_join("unpacked")
	var first := LocalServer.unpack_embedded(zip, into, "0.5.1")
	assert_eq(first, ProjectSettings.globalize_path(into.path_join("servers/0.5.1").path_join(ServerBundle.binary_name())))
	assert_true(FileAccess.file_exists(first))
	assert_true(FileAccess.file_exists(into.path_join("servers/0.5.1/worlds/hotel/world.textproto")), "its worlds beside it")
	assert_eq(LocalServer.unpack_embedded(zip, into, "0.5.1"), first, "the same build uses the copy it has")
	var second := LocalServer.unpack_embedded(zip, into, "0.5.2")
	assert_true(FileAccess.file_exists(second))
	assert_false(DirAccess.dir_exists_absolute(into.path_join("servers/0.5.1")), "an older build's copy is removed")
	assert_eq(LocalServer.unpack_embedded(dir.path_join("none.zip"), into, "0.5.2"), "", "no zip, no server")
	var bad := dir.path_join("bad.zip")
	var f := FileAccess.open(bad, FileAccess.WRITE)
	f.store_string("not a zip")
	f.close()
	assert_eq(LocalServer.unpack_embedded(bad, into, "0.5.3"), "")
	assert_string_contains(LocalServer.unpack_error, "isn't a zip", "says why")
	ServerBundle._remove_tree(dir)
