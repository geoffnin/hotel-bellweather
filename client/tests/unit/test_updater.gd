extends GutTest
## The frozen updater: which build loads at start, falling back from a build
## that never reaches the main screen, installing, and signatures.

const UpdaterScript := preload("res://boot/updater.gd")
const DIR := "user://test-updates"

var up: Node


func before_each():
	_clear(DIR)
	up = UpdaterScript.new()
	up.dir = DIR
	up.base_build = "0.4.0"
	add_child_autofree(up)


func after_all():
	_clear(DIR)


func _clear(path: String) -> void:
	if not DirAccess.dir_exists_absolute(path):
		return
	for f in DirAccess.get_files_at(path.path_join("packs")) if DirAccess.dir_exists_absolute(path.path_join("packs")) else []:
		DirAccess.remove_absolute(path.path_join("packs").path_join(f))
	DirAccess.remove_absolute(path.path_join("packs"))
	for f in DirAccess.get_files_at(path):
		DirAccess.remove_absolute(path.path_join(f))
	DirAccess.remove_absolute(path)


## Writes a real resource pack holding one small text file and returns its
## Pack entry.
func _pack(name: String) -> Dictionary:
	DirAccess.make_dir_recursive_absolute(up.packs_dir())
	var src := DIR.path_join("marker.txt")
	FileAccess.open(src, FileAccess.WRITE).store_string(name)
	var path: String = up.packs_dir().path_join(name)
	var packer := PCKPacker.new()
	packer.pck_start(path)
	packer.add_file("res://tests/_pack_marker_%s.txt" % name.get_basename(), src)
	packer.flush()
	return _entry(name)


## Writes a file that isn't a pack (but has the right hash).
func _not_a_pack(name: String) -> Dictionary:
	DirAccess.make_dir_recursive_absolute(up.packs_dir())
	FileAccess.open(up.packs_dir().path_join(name), FileAccess.WRITE).store_string("not a pack")
	return _entry(name)


func _entry(name: String) -> Dictionary:
	var path: String = up.packs_dir().path_join(name)
	return {"file": name, "sha256": FileAccess.get_sha256(path), "size": FileAccess.get_file_as_bytes(path).size()}


func _install(build: String, packs: Array, engine := "") -> Dictionary:
	return {
		"build": build, "engine": engine if engine != "" else UpdaterScript.engine_version(),
		"packs": packs, "frozen_version": UpdaterScript.FROZEN_VERSION,
	}


func test_in_the_editor_updates_are_off():
	assert_false(up.enabled())
	assert_eq(up.build(), "0.4.0")


func test_compare():
	assert_eq(UpdaterScript.compare("0.4.2", "0.4.10"), -1)
	assert_eq(UpdaterScript.compare("1.0", "1.0.0"), 0)
	assert_eq(UpdaterScript.compare("2", "1.9.9"), 1)


func test_nothing_installed_runs_built_in():
	var st := {}
	assert_eq(up.start(st), "")


func test_newer_build_loads_and_counts_an_unconfirmed_start():
	var st := {"current": _install("0.4.1", [_pack("app.pck")]), "confirmed": false}
	assert_eq(up.start(st), "0.4.1")
	assert_eq(up.build(), "0.4.1")
	assert_eq(st.unconfirmed_starts, 1)
	assert_true(FileAccess.file_exists("res://tests/_pack_marker_app.txt"), "pack content is in res://")


func test_pack_that_fails_to_load_restarts_and_then_falls_back():
	var good := _install("0.4.1", [_pack("good.pck")])
	var st := {"current": _install("0.4.2", [_not_a_pack("bad.pck")]), "previous": good, "confirmed": true}
	assert_eq(up.start(st), "")
	assert_eq(up.loaded_build, "")
	assert_true(up.restart_needed)
	assert_push_error_count(1)
	# The next start goes back to 0.4.1 and remembers 0.4.2 was rejected.
	var next: Node = UpdaterScript.new()
	next.dir = DIR
	next.base_build = "0.4.0"
	add_child_autofree(next)
	assert_eq(next.start(st), "0.4.1")
	assert_eq(st.rejected_build, "0.4.2")


func test_falls_back_after_two_failed_starts():
	var good := _install("0.4.1", [_pack("good.pck")])
	var bad := _install("0.4.2", [_pack("bad.pck")])
	var st := {"current": bad, "previous": good, "confirmed": false, "unconfirmed_starts": 2}
	assert_eq(up.start(st), "0.4.1")
	assert_eq(st.current, good)
	assert_false(st.has("previous"))
	assert_true(st.confirmed)
	assert_eq(st.rejected_build, "0.4.2")


func test_falls_back_to_built_in_when_no_previous():
	var st := {"current": _install("0.4.2", [_pack("bad.pck")]), "confirmed": false, "unconfirmed_starts": 2}
	assert_eq(up.start(st), "")
	assert_false(st.has("current"))


func test_skips_build_not_newer_than_executable():
	var st := {"current": _install("0.4.0", [_pack("app.pck")]), "confirmed": true}
	assert_eq(up.start(st), "")


func test_skips_other_engine():
	var st := {"current": _install("0.4.1", [_pack("app.pck")], "4.6.0"), "confirmed": true}
	assert_eq(up.start(st), "")


func test_skips_build_for_other_frozen_version():
	var inst := _install("0.4.1", [_pack("app.pck")])
	inst.frozen_version = UpdaterScript.FROZEN_VERSION + 1
	assert_eq(up.start({"current": inst, "confirmed": true}), "")


func test_skips_damaged_pack():
	var p := _pack("app.pck")
	p.sha256 = "0".repeat(64)
	var st := {"current": _install("0.4.1", [p]), "confirmed": true}
	assert_eq(up.start(st), "")


func test_install_keeps_confirmed_build_as_fallback_and_prunes():
	var old := _install("0.4.1", [_pack("old.pck")])
	_pack("stray.pck")
	up.write_state({"current": old, "confirmed": true})
	var m := _install("0.4.2", [_pack("new.pck")])
	assert_true(up.install(m))
	var st: Dictionary = up.read_state()
	assert_eq(int(st.current.frozen_version), UpdaterScript.FROZEN_VERSION)
	assert_eq(st.current.build, "0.4.2")
	assert_eq(st.previous.build, "0.4.1")
	assert_false(st.confirmed)
	var files := DirAccess.get_files_at(up.packs_dir())
	assert_eq(Array(files).filter(func(f): return f == "stray.pck").size(), 0)
	assert_eq(files.size(), 2)


func test_install_over_unconfirmed_build_keeps_older_fallback():
	var good := _install("0.4.1", [_pack("good.pck")])
	up.write_state({"current": _install("0.4.2", [_pack("bad.pck")]), "previous": good, "confirmed": false})
	up.install(_install("0.4.3", [_pack("fix.pck")]))
	var st: Dictionary = up.read_state()
	assert_eq(st.current.build, "0.4.3")
	assert_eq(st.previous.build, "0.4.1")


func test_install_that_cannot_save_state_keeps_packs():
	var old := _install("0.4.1", [_pack("old.pck")])
	up.write_state({"current": old, "confirmed": true})
	# A directory where the state file goes makes every write fail.
	DirAccess.remove_absolute(up.state_path())
	DirAccess.make_dir_recursive_absolute(up.state_path())
	DirAccess.make_dir_recursive_absolute(up.state_path() + ".new")
	assert_false(up.install(_install("0.4.2", [_pack("new.pck")])))
	assert_push_error_count(1)
	assert_true(FileAccess.file_exists(up.packs_dir().path_join("old.pck")))
	DirAccess.remove_absolute(up.state_path() + ".new")
	DirAccess.remove_absolute(up.state_path())


func test_state_recovers_from_old_file_and_keeps_it_until_saved():
	up.write_state({"current": _install("0.4.1", [_pack("a.pck")]), "confirmed": true})
	# A save that stopped after moving the old file aside, mid-way through
	# writing the new one.
	DirAccess.rename_absolute(up.state_path(), up.state_path() + ".old")
	var partial := FileAccess.open(up.state_path() + ".new", FileAccess.WRITE)
	partial.store_string("current {")
	partial.close()
	var st: Dictionary = up.read_state()
	assert_eq(st.current.build, "0.4.1")
	st.confirmed = false
	assert_true(up.write_state(st))
	assert_false(up.read_state().confirmed)
	assert_false(FileAccess.file_exists(up.state_path() + ".old"))
	assert_false(FileAccess.file_exists(up.state_path() + ".new"))


func test_state_file_is_text_format():
	up.write_state({"current": _install("0.4.1", [_pack("a.pck")]), "confirmed": true, "rejected_build": "0.4.2"})
	var text := FileAccess.get_file_as_string(up.state_path())
	assert_string_contains(text, "proto-message: bellweather.client.v1.InstallState")
	assert_string_contains(text, 'build: "0.4.1"')
	assert_eq(up.read_state().rejected_build, "0.4.2")


func test_verify_signature():
	var crypto := Crypto.new()
	var private := crypto.generate_rsa(2048)
	var data := "build: \"1\"".to_utf8_buffer()
	var h := HashingContext.new()
	h.start(HashingContext.HASH_SHA256)
	h.update(data)
	var sig := crypto.sign(HashingContext.HASH_SHA256, h.finish(), private)
	assert_false(up.verify(data, sig), "no key")
	var public := CryptoKey.new()
	public.load_from_string(private.save_to_string(true), true)
	up.key = public
	assert_true(up.verify(data, sig))
	data[0] = 0x63
	assert_false(up.verify(data, sig))
