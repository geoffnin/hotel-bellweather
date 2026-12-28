extends GutTest
## The update screen against a local HTTP server: checks the signed manifest,
## downloads only the packs it lacks, verifies them and installs the build.

const UpdaterScript := preload("res://boot/updater.gd")
const FileServer := preload("res://tests/helpers/file_server.gd")
const ScreenScene := preload("res://scenes/update_screen.tscn")
const DIR := "user://test-screen-updates"

var server: Node
var up: Node
var screen: Control
var private_key: CryptoKey


func before_all():
	private_key = Crypto.new().generate_rsa(2048)


func before_each():
	_clear()
	server = FileServer.new()
	add_child_autofree(server)
	up = UpdaterScript.new()
	up.dir = DIR
	up.base_build = "0.4.0"
	up.key = CryptoKey.new()
	up.key.load_from_string(private_key.save_to_string(true), true)
	add_child_autofree(up)
	screen = ScreenScene.instantiate()
	screen.autostart = false
	screen.client = UpdateClient.new(up)
	screen.client.manifest_urls = PackedStringArray([server.url("/rel/manifest.textproto")])
	add_child_autofree(screen)


func after_all():
	_clear()


func _clear() -> void:
	ServerBundle._remove_tree(DIR)


func _sha(data: PackedByteArray) -> String:
	var h := HashingContext.new()
	h.start(HashingContext.HASH_SHA256)
	h.update(data)
	return h.finish().hex_encode()


## Serves a release: `packs` maps file name -> contents.
## `servers` maps platform -> [file name, zip bytes].
func _publish(build: String, packs: Dictionary, engine := "", sign := true, frozen := UpdaterScript.FROZEN_VERSION, servers := {}) -> void:
	var text := 'build: "%s"\nengine: "%s"\nfrozen_version: %d\nnotes: "Inventory panel"\n' % [build, engine if engine != "" else UpdaterScript.engine_version(), frozen]
	for name in packs:
		var data: PackedByteArray = packs[name].to_utf8_buffer()
		server.files["/rel/" + name] = data
		text += 'packs {\n  file: "%s"\n  sha256: "%s"\n  size: %d\n}\n' % [name, _sha(data), data.size()]
	for platform in servers:
		var file: String = servers[platform][0]
		var data: PackedByteArray = servers[platform][1]
		server.files["/rel/" + file] = data
		text += 'servers {\n  platform: "%s"\n  file: "%s"\n  sha256: "%s"\n  size: %d\n}\n' % [platform, file, _sha(data), data.size()]
	var bytes := text.to_utf8_buffer()
	server.files["/rel/manifest.textproto"] = bytes
	var h := HashingContext.new()
	h.start(HashingContext.HASH_SHA256)
	h.update(bytes)
	var sig := Crypto.new().sign(HashingContext.HASH_SHA256, h.finish(), private_key)
	if sign:
		server.files["/rel/manifest.textproto.sig"] = sig


func test_installs_newer_build_downloading_only_missing_packs():
	_publish("0.4.2", {"fonts-aaa.pck": "fonts", "app-bbb.pck": "app v2"})
	DirAccess.make_dir_recursive_absolute(up.packs_dir())
	FileAccess.open(up.packs_dir().path_join("fonts-aaa.pck"), FileAccess.WRITE).store_string("fonts")
	assert_eq(await screen.run(), "restarting")
	assert_eq(server.hits.get("/rel/fonts-aaa.pck", 0), 0, "fonts already on disk")
	assert_eq(server.hits.get("/rel/app-bbb.pck", 0), 1)
	var st: Dictionary = up.read_state()
	assert_eq(st.current.build, "0.4.2")
	assert_eq(st.current.packs.size(), 2)
	assert_false(st.confirmed)
	assert_eq(FileAccess.get_file_as_string(up.packs_dir().path_join("app-bbb.pck")), "app v2")
	var log: String = screen.text()
	assert_string_contains(log, "==> Upgrading 1 outdated package:")
	assert_string_contains(log, "app-bbb    0.4.0 -> 0.4.2")
	assert_string_contains(log, "fonts-aaa is already up-to-date, skipping")
	assert_string_contains(log, "==> Downloading app-bbb.pck")
	assert_false(log.contains("Downloading fonts"))
	assert_string_contains(log, "#".repeat(screen.BAR_COLS) + " 100.0%")
	assert_string_contains(log, "• Inventory panel")
	assert_string_contains(log, "bells 0.4.2 installed")


func test_up_to_date():
	_publish("0.4.0", {"app-bbb.pck": "app"})
	assert_eq(await screen.run(), "current")
	assert_eq(server.hits.get("/rel/app-bbb.pck", 0), 0)
	assert_string_contains(screen.text(), "Already up-to-date: 0.4.0")


func test_clear_screen_types_clear_then_empties_the_log():
	screen.say([["Already up-to-date", screen.OUT, false]])
	var gone := []
	screen.log_box.child_exiting_tree.connect(func(h):
		gone.append("".join(h.get_children().map(func(l): return l.text))))
	await screen.clear_screen(0.0)
	var p: String = screen.prompt
	assert_eq(gone, [p + "bells update", "Already up-to-date", p + "clear"])
	assert_eq(screen.text(), "")


func test_type_command_types_at_a_fresh_prompt():
	await screen.type_command("bells start", 0.0)
	assert_string_ends_with(screen.text(), screen.prompt + "bells start")


func test_package_names_drop_the_content_hash():
	assert_eq(UpdateClient.package_name("app-1a2b3c4d5e6f.pck"), "app")
	assert_eq(UpdateClient.package_name("server-linux-x86_64-0123456789ab.zip"), "server-linux-x86_64")
	assert_eq(UpdateClient.package_name("app-bbb.pck"), "app-bbb", "no 12-digit hash, nothing dropped")


func test_download_bar():
	assert_eq(screen.bar_text(0, 100), " ".repeat(screen.BAR_COLS) + "   0.0%")
	assert_eq(screen.bar_text(50, 100), "#".repeat(screen.BAR_COLS / 2) + " ".repeat(screen.BAR_COLS / 2) + "  50.0%")


func test_rolled_back_build_is_not_installed_again():
	up.state = {"rejected_build": "0.4.2"}
	_publish("0.4.2", {"app-bbb.pck": "app"})
	assert_eq(await screen.run(), "current")
	assert_eq(server.hits.get("/rel/app-bbb.pck", 0), 0)


func test_build_newer_than_rolled_back_one_installs():
	up.state = {"rejected_build": "0.4.2"}
	_publish("0.4.3", {"app-ccc.pck": "app"})
	assert_eq(await screen.run(), "restarting")


func test_unsigned_manifest_is_refused():
	_publish("0.4.2", {"app-bbb.pck": "app"}, "", false)
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "didn't pass its safety check, so it was skipped (the update isn't signed)")
	assert_false(up.read_state().has("current"))


func test_tampered_manifest_is_refused():
	_publish("0.4.2", {"app-bbb.pck": "app"})
	var m: PackedByteArray = server.files["/rel/manifest.textproto"]
	m[7] = 0x39 # build "0.4.2" -> "9.4.2"
	server.files["/rel/manifest.textproto"] = m
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "signature")


func test_damaged_pack_is_refused():
	_publish("0.4.2", {"app-bbb.pck": "app"})
	server.files["/rel/app-bbb.pck"] = "tampered".to_utf8_buffer()
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "damaged")
	assert_false(FileAccess.file_exists(up.packs_dir().path_join("app-bbb.pck")))


func test_same_size_tampered_pack_is_refused():
	_publish("0.4.2", {"app-bbb.pck": "app"})
	server.files["/rel/app-bbb.pck"] = "apq".to_utf8_buffer()
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "damaged")


func test_oversized_manifest_is_refused():
	server.files["/rel/manifest.textproto"] = ("#".repeat(1024) + "\n").repeat(300).to_utf8_buffer()
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "bigger")


func test_other_engine_needs_new_download():
	_publish("0.5.0", {"app-bbb.pck": "app"}, "9.0.0")
	assert_eq(await screen.run(), "new download")
	assert_eq(server.hits.get("/rel/app-bbb.pck", 0), 0)


func test_other_frozen_version_needs_new_download():
	_publish("0.4.2", {"app-bbb.pck": "app v2"}, "", true, UpdaterScript.FROZEN_VERSION + 1)
	assert_eq(await screen.run(), "new download")


func test_unreachable_server():
	screen.client.manifest_urls = PackedStringArray(["http://127.0.0.1:1/manifest.textproto"])
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "Couldn't reach the update server")


func test_falls_back_when_the_first_address_is_unreachable():
	_publish("0.4.2", {"app-bbb.pck": "app v2"})
	screen.client.manifest_urls = PackedStringArray(["http://127.0.0.1:1/manifest.textproto", server.url("/rel/manifest.textproto")])
	assert_eq(await screen.run(), "restarting")
	assert_eq(server.hits.get("/rel/app-bbb.pck", 0), 1, "packs come from beside the manifest that worked")


func test_falls_back_when_the_first_copy_is_unsigned():
	_publish("0.4.2", {"app-bbb.pck": "app v2"})
	server.files["/stale/manifest.textproto"] = server.files["/rel/manifest.textproto"]
	screen.client.manifest_urls = PackedStringArray([server.url("/stale/manifest.textproto"), server.url("/rel/manifest.textproto")])
	assert_eq(await screen.run(), "restarting")
	assert_eq(up.read_state().current.build, "0.4.2")


func test_reports_the_first_address_error_when_all_fail():
	screen.client.manifest_urls = PackedStringArray(["http://127.0.0.1:1/manifest.textproto", server.url("/none/manifest.textproto")])
	assert_eq(await screen.run(), "failed")
	assert_string_contains(screen.text(), "Couldn't reach the update server")


func test_default_addresses_try_the_relay_first():
	assert_string_contains(UpdateClient.MANIFEST_URLS[0], LaunchOptions.DEFAULT_RELAY)
	assert_string_contains(UpdateClient.MANIFEST_URLS[1], "github.com")


func test_manifest_with_unsafe_file_name_is_refused():
	var r := UpdateClient.parse_manifest('build: "1" engine: "4.7.2" packs { file: "../x.pck" sha256: "%s" }' % "a".repeat(64))
	assert_true(r.has("error"))


## A zip holding `files` (name -> text).
func _zip(files: Dictionary) -> PackedByteArray:
	var path := DIR + "-zip.zip"
	var z := ZIPPacker.new()
	z.open(path)
	for name in files:
		z.start_file(name)
		z.write_file(files[name].to_utf8_buffer())
		z.close_file()
	z.close()
	var data := FileAccess.get_file_as_bytes(path)
	DirAccess.remove_absolute(path)
	return data


func test_installs_the_game_server_for_this_platform():
	var bin := ServerBundle.binary_name()
	var zip := _zip({bin: "#!/bin/sh\n", "worlds/hotel/world.textproto": "name: \"Hotel\""})
	_publish("0.4.2", {"app-bbb.pck": "app v2"}, "", true, UpdaterScript.FROZEN_VERSION,
		{ServerBundle.platform(): ["server-ccc.zip", zip], "plan9-mips": ["server-ddd.zip", PackedByteArray([1])]})
	assert_eq(await screen.run(), "restarting")
	assert_string_contains(screen.text(), "==> Upgrading 2 outdated packages:")
	assert_string_contains(screen.text(), "==> Installing server")
	assert_eq(server.hits.get("/rel/server-ccc.zip", 0), 1)
	assert_eq(server.hits.get("/rel/server-ddd.zip", 0), 0, "only this platform's server")
	var path := ServerBundle.binary_for(DIR, "0.4.2")
	assert_ne(path, "")
	assert_true(FileAccess.file_exists(DIR.path_join("servers/server-ccc/worlds/hotel/world.textproto")))
	assert_false(FileAccess.file_exists(DIR.path_join("servers/server-ccc.zip")), "the zip is removed once unpacked")
	if OS.get_name() != "Windows":
		assert_true(FileAccess.get_unix_permissions(path) & 64 != 0, "executable")
	assert_eq(ServerBundle.binary_for(DIR, "0.4.0"), "", "other builds keep their own server")


func test_a_server_zip_with_an_unsafe_path_is_refused():
	var zip := _zip({ServerBundle.binary_name(): "x", "../evil": "x"})
	_publish("0.4.2", {"app-bbb.pck": "app v2"}, "", true, UpdaterScript.FROZEN_VERSION,
		{ServerBundle.platform(): ["server-ccc.zip", zip]})
	assert_eq(await screen.run(), "failed")
	assert_eq(ServerBundle.binary_for(DIR, "0.4.2"), "")
	assert_false(FileAccess.file_exists(DIR.path_join("evil")))
