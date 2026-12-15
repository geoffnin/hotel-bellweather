extends GutTest


func test_defaults_to_the_fake_server():
	var o := LaunchOptions.parse(PackedStringArray())
	assert_true(o.is_fake())
	assert_eq(o.server, "fake")


func test_a_host_becomes_a_secure_websocket_url():
	var o := LaunchOptions.parse(PackedStringArray(["--server=play.hotelbellweather.com", "--name=Geoff"]))
	assert_eq(o.url, "wss://play.hotelbellweather.com/ws")
	assert_eq(o.name, "Geoff")
	assert_false(o.is_fake())


func test_separate_values_and_join_code():
	var o := LaunchOptions.parse(PackedStringArray(["--server", "dev.hotelbellweather.com", "--join", "ab12cd34"]))
	assert_eq(o.url, "wss://dev.hotelbellweather.com/ws")
	assert_eq(o.join, "AB12CD34")


func test_local_servers_use_plain_websocket():
	assert_eq(LaunchOptions.to_url("localhost:3000"), "ws://localhost:3000/ws")
	assert_eq(LaunchOptions.to_url("127.0.0.1:3000"), "ws://127.0.0.1:3000/ws")


func test_full_urls_are_kept():
	assert_eq(LaunchOptions.to_url("ws://10.0.0.5:3000/slot/a/ws"), "ws://10.0.0.5:3000/slot/a/ws")
	assert_eq(LaunchOptions.to_url("fake"), "")


func test_unknown_flags_are_reported():
	var o := LaunchOptions.parse(PackedStringArray(["--sever=x"]))
	assert_eq(o.unknown, ["--sever=x"] as Array[String])
	assert_true(o.is_fake())


func test_a_flag_without_a_value_does_not_eat_the_next_flag():
	var o := LaunchOptions.parse(PackedStringArray(["--server", "--name=Geoff"]))
	assert_true(o.is_fake())
	assert_eq(o.name, "Geoff")
	assert_eq(o.unknown, ["--server (missing a value)"] as Array[String])
	o = LaunchOptions.parse(PackedStringArray(["--join"]))
	assert_eq(o.unknown, ["--join (missing a value)"] as Array[String])


func test_update_flags_are_not_unknown():
	var o := LaunchOptions.parse(PackedStringArray(["--no-update", "--update-url=http://127.0.0.1:8000/manifest.textproto"]))
	assert_eq(o.unknown, [] as Array[String])


func test_name_flag_is_marked_as_given():
	assert_true(LaunchOptions.parse(["--name=Zoe"]).name_given)
	assert_false(LaunchOptions.parse(["--server=fake"]).name_given)


func test_local_means_the_bundled_server():
	var o := LaunchOptions.parse(PackedStringArray(["--server=local"]))
	assert_true(o.is_local())
	assert_false(o.is_fake())
	assert_eq(o.url, "")
	assert_true(o.server_given)
	assert_false(LaunchOptions.parse(PackedStringArray()).server_given)
