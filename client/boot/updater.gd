extends Node
## Loads the client build downloaded by an update, before anything else loads.
##
## The first autoload. In _init it reads user://updates/state.textproto and
## loads that build's packs (Godot .pck files) over the content built into the
## executable, so every later autoload, scene and script comes from the
## update. It never touches the network: the update screen downloads builds
## and records them with install().
##
## Frozen: this file, textproto.gd and update_key.pub are loaded before any
## pack, so only a new client download can change them. Keep them small.
## See proto/bellweather/client/v1/updates.proto and docs/client-updates.md.

const TextProto := preload("res://boot/textproto.gd")

const KEY_PATH := "res://boot/update_key.pub"
## Bump when this folder or a start-time project setting (autoloads, window,
## renderer) changes. A release whose manifest names another number needs a
## new download; client-release.yml refuses a release that changed client/boot
## without bumping it.
const FROZEN_VERSION := 1
## Starts of a new build that never reached the main screen before the
## client goes back to the previous build: one try and one retry.
const MAX_UNCONFIRMED_STARTS := 2
const REPEATED := ["packs", "notes"]

## Where downloaded builds and the install state live. Tests use another.
var dir := "user://updates"
## The build the executable was exported with.
var base_build: String = ProjectSettings.get_setting("application/config/version", "0.0.0")
## The downloaded build loaded at start, or "" when running the built-in one.
var loaded_build := ""
## Why updates are off, or "" when they are on.
var disabled_reason := ""
## The install state as read at start (see InstallState in updates.proto).
var state := {}
## True when a pack failed to load at start: the process restarts in _ready
## (some packs may already be in) and the next start falls back.
var restart_needed := false
## The public key update manifests are signed with; null when this build has
## none, which turns updates off.
var key: CryptoKey


func _init() -> void:
	if not OS.has_feature("template"):
		disabled_reason = "running in the editor"
	elif "--no-update" in OS.get_cmdline_user_args() or "--no-update" in OS.get_cmdline_args():
		disabled_reason = "--no-update"
	else:
		if ResourceLoader.exists(KEY_PATH):
			key = load(KEY_PATH)
		if key == null:
			disabled_reason = "no update key in this build"
	if disabled_reason != "":
		return
	state = read_state()
	start(state)
	write_state(state)


func _ready() -> void:
	if restart_needed:
		var args := OS.get_cmdline_args()
		if not OS.get_cmdline_user_args().is_empty():
			args += PackedStringArray(["--"]) + OS.get_cmdline_user_args()
		OS.set_restart_on_exit(true, args)
		get_tree().quit()


func packs_dir() -> String:
	return dir.path_join("packs")


func state_path() -> String:
	return dir.path_join("state.textproto")


## A build that was rolled back, so the update screen doesn't install it
## again; "" when none. A newer build than this one still installs.
func rejected_build() -> String:
	return str(state.get("rejected_build", ""))


## The build running now.
func build() -> String:
	return loaded_build if loaded_build != "" else base_build


func enabled() -> bool:
	return disabled_reason == ""


## The engine version as dot-separated numbers ("4.7.2").
static func engine_version() -> String:
	var v := Engine.get_version_info()
	return "%d.%d.%d" % [v.major, v.minor, v.patch]


## Compares dot-separated version numbers: -1, 0 or 1.
static func compare(a: String, b: String) -> int:
	var x := a.split(".")
	var y := b.split(".")
	for i in maxi(x.size(), y.size()):
		var p := x[i].to_int() if i < x.size() else 0
		var q := y[i].to_int() if i < y.size() else 0
		if p != q:
			return -1 if p < q else 1
	return 0


## Picks the build to load from `st`, updating its counters and falling back
## to the previous build when the current one keeps failing, then loads it.
## Returns the build loaded, or "" for the built-in one.
func start(st: Dictionary) -> String:
	if st.get("current") == null:
		return ""
	if not st.get("confirmed", false):
		if int(st.get("unconfirmed_starts", 0)) >= MAX_UNCONFIRMED_STARTS:
			push_warning("Update %s never started; going back" % st.current.get("build", "?"))
			st.rejected_build = st.current.get("build", "")
			st.current = st.get("previous")
			st.erase("previous")
			st.confirmed = true
			st.unconfirmed_starts = 0
			if st.current == null:
				st.erase("current")
				return ""
		else:
			st.unconfirmed_starts = int(st.get("unconfirmed_starts", 0)) + 1
	var cur: Dictionary = st.current
	if compare(cur.get("build", "0"), base_build) <= 0:
		return "" # This executable is as new or newer.
	if cur.get("engine", "") != engine_version():
		return "" # Packs from another engine version don't load.
	if int(cur.get("frozen_version", 0)) != FROZEN_VERSION:
		return "" # Packs made for another updater or start-up settings.
	for p in cur.get("packs", []):
		if not pack_ok(p):
			push_warning("Update pack %s is missing or damaged" % p.get("file", "?"))
			return ""
	for p in cur.packs:
		if not ProjectSettings.load_resource_pack(packs_dir().path_join(p.file), true):
			# Earlier packs may already be in, so this process can't go on
			# as either build: restart, and fall back on the next start.
			push_error("Could not load update pack %s" % p.file)
			st.confirmed = false
			st.unconfirmed_starts = MAX_UNCONFIRMED_STARTS
			restart_needed = true
			return ""
	loaded_build = cur.build
	print("Hotel Bellweather update %s loaded" % loaded_build)
	return loaded_build


## Whether the pack file is on disk with the right SHA-256.
func pack_ok(p: Dictionary) -> bool:
	var path := packs_dir().path_join(str(p.get("file", "")))
	return str(p.get("file", "")) != "" and FileAccess.file_exists(path) \
		and FileAccess.get_sha256(path) == str(p.get("sha256", "")).to_lower()


## Call once the main screen is up: the build running now is good.
func confirm() -> void:
	if not enabled() or loaded_build == "" or state.get("confirmed", true):
		return
	state.confirmed = true
	state.unconfirmed_starts = 0
	write_state(state)


## Records `manifest`'s build, whose packs are already in packs_dir(), as the
## one to load at the next start. The build running now becomes the fallback
## if it was confirmed. Removes packs neither build uses.
## Returns false, changing nothing on disk, when the state can't be saved.
func install(manifest: Dictionary) -> bool:
	var st := read_state()
	var cur = st.get("current")
	if cur != null and st.get("confirmed", false):
		st.previous = cur
	st.current = {"build": manifest.build, "engine": manifest.engine,
		"frozen_version": int(manifest.get("frozen_version", 0)), "packs": manifest.packs}
	st.confirmed = false
	st.unconfirmed_starts = 0
	if not write_state(st):
		return false
	var keep := {}
	for b in [st.get("current"), st.get("previous")]:
		if b != null:
			for p in b.get("packs", []):
				keep[p.file] = true
	for f in DirAccess.get_files_at(packs_dir()):
		if not keep.has(f):
			DirAccess.remove_absolute(packs_dir().path_join(f))
	return true


## Checks an RSA PKCS #1 v1.5 SHA-256 signature against the update key.
func verify(data: PackedByteArray, signature: PackedByteArray) -> bool:
	if key == null:
		return false
	var h := HashingContext.new()
	h.start(HashingContext.HASH_SHA256)
	h.update(data)
	return Crypto.new().verify(HashingContext.HASH_SHA256, h.finish(), signature, key)


func read_state() -> Dictionary:
	var path := state_path()
	if not FileAccess.file_exists(path):
		# A save stopped after moving the old file aside (only where rename
		# can't replace a file). The .new file is never read: it may be partial.
		path += ".old"
		if not FileAccess.file_exists(path):
			return {}
	var parsed = TextProto.parse(FileAccess.get_file_as_string(path), REPEATED)
	if parsed == null:
		push_warning("Ignoring unreadable %s" % path)
		return {}
	return parsed


## Saves the state whole or not at all: writes a new file, then renames it
## over the old one. Some saved state is always on disk, as state.textproto
## or (mid-save) state.textproto.old. Returns false when it couldn't save.
func write_state(st: Dictionary) -> bool:
	DirAccess.make_dir_recursive_absolute(dir)
	var out := {}
	for key in ["current", "previous", "confirmed", "unconfirmed_starts", "rejected_build"]:
		if st.has(key):
			out[key] = st[key]
	var text := "# proto-file: proto/bellweather/client/v1/updates.proto\n# proto-message: bellweather.client.v1.InstallState\n\n" + TextProto.write(out)
	var tmp := state_path() + ".new"
	var f := FileAccess.open(tmp, FileAccess.WRITE)
	if f == null:
		push_error("Could not write %s" % tmp)
		return false
	f.store_string(text)
	f.flush()
	var err := f.get_error()
	f.close()
	if err != OK or FileAccess.get_file_as_string(tmp) != text:
		push_error("Could not write %s" % tmp)
		DirAccess.remove_absolute(tmp)
		return false
	var old := state_path() + ".old"
	if FileAccess.file_exists(state_path()):
		err = DirAccess.rename_absolute(tmp, state_path())
		if err != OK:
			# Some platforms won't rename over a file: move the old one aside
			# first, and put it back if the new one still won't go in.
			DirAccess.remove_absolute(old)
			err = DirAccess.rename_absolute(state_path(), old)
			if err == OK:
				err = DirAccess.rename_absolute(tmp, state_path())
				if err != OK:
					DirAccess.rename_absolute(old, state_path())
	else:
		# Recovering from .old: it stays until the new file is in place.
		err = DirAccess.rename_absolute(tmp, state_path())
	if err != OK:
		push_error("Could not save %s (%s)" % [state_path(), error_string(err)])
		DirAccess.remove_absolute(tmp)
		return false
	DirAccess.remove_absolute(old)
	return true
