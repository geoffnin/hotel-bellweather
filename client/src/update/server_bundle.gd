class_name ServerBundle
extends RefCounted
## The game server delivered by updates (docs/client-updates.md): one zip per
## platform in the manifest's `servers`, unpacked under
## user://updates/servers/<zip name without .zip>/. installed.textproto there
## says which unpacked server goes with which client build, so a client that
## falls back to its previous build also runs that build's server.

const DIR := "servers"
const INDEX := "installed.textproto"
## Unpacked servers kept: the current build's and the one before.
const KEEP := 2
const BINARY := "bellweather-server"


## This computer's platform as manifests name it: "linux-x86_64",
## "windows-x86_64", "macos-arm64".
static func platform() -> String:
	var os_name: String = {"Linux": "linux", "Windows": "windows", "macOS": "macos"}.get(OS.get_name(), OS.get_name().to_lower())
	return "%s-%s" % [os_name, Engine.get_architecture_name()]


static func binary_name() -> String:
	return BINARY + (".exe" if OS.get_name() == "Windows" else "")


## The manifest's server for this platform, or {} when it has none.
static func for_platform(manifest: Dictionary) -> Dictionary:
	for s in manifest.get("servers", []):
		if s is Dictionary and str(s.get("platform", "")) == platform():
			return s
	return {}


## Where a server zip is unpacked: its file name without ".zip".
static func unpacked_name(server: Dictionary) -> String:
	return str(server.file).trim_suffix(".zip")


static func root(updates_dir: String) -> String:
	return updates_dir.path_join(DIR)


## Whether `server` is already unpacked.
static func have(updates_dir: String, server: Dictionary) -> bool:
	return FileAccess.file_exists(root(updates_dir).path_join(unpacked_name(server)).path_join(binary_name()))


## The unpacked server's executable for `build`, as an OS path, or "".
static func binary_for(updates_dir: String, build: String) -> String:
	for e in _read_index(updates_dir):
		if str(e.get("build", "")) == build:
			var path := root(updates_dir).path_join(str(e.get("dir", ""))).path_join(binary_name())
			if str(e.get("dir", "")) != "" and FileAccess.file_exists(path):
				return ProjectSettings.globalize_path(path)
	return ""


## Unpacks the downloaded zip at `zip_path` for `server`. Returns "" or an
## error.
static func unpack(updates_dir: String, server: Dictionary, zip_path: String) -> String:
	var dest := root(updates_dir).path_join(unpacked_name(server))
	var tmp := dest + ".part"
	_remove_tree(tmp)
	var zip := ZIPReader.new()
	if zip.open(zip_path) != OK:
		return "the game server download isn't a zip"
	var err := ""
	for f in zip.get_files():
		if f.ends_with("/"):
			continue
		if f.begins_with("/") or f.contains("\\") or f.contains(":") or ".." in f.split("/"):
			err = "the game server download has a bad file name"
			break
		var path := tmp.path_join(f)
		DirAccess.make_dir_recursive_absolute(path.get_base_dir())
		var out := FileAccess.open(path, FileAccess.WRITE)
		if out == null:
			err = "couldn't save the game server (%s)" % error_string(FileAccess.get_open_error())
			break
		out.store_buffer(zip.read_file(f))
		out.close()
	zip.close()
	var bin := tmp.path_join(binary_name())
	if err == "" and not FileAccess.file_exists(bin):
		err = "the game server download has no %s" % binary_name()
	if err != "":
		_remove_tree(tmp)
		return err
	if OS.get_name() != "Windows":
		FileAccess.set_unix_permissions(bin, 493)  # 0755
	_remove_tree(dest)
	if DirAccess.rename_absolute(tmp, dest) != OK:
		_remove_tree(tmp)
		return "couldn't save the game server"
	return ""


## Records that `build` runs the unpacked `server`, keeping the entry for
## the build before it, and removes servers neither uses.
static func record(updates_dir: String, build: String, server: Dictionary) -> bool:
	var entries: Array = [{"build": build, "dir": unpacked_name(server)}]
	for e in _read_index(updates_dir):
		if entries.size() < KEEP and str(e.get("build", "")) != build:
			entries.append(e)
	var text := ""
	for e in entries:
		text += "installed {\n  build: \"%s\"\n  dir: \"%s\"\n}\n" % [str(e.build).c_escape(), str(e.dir).c_escape()]
	var path := root(updates_dir).path_join(INDEX)
	var f := FileAccess.open(path + ".new", FileAccess.WRITE)
	if f == null:
		return false
	f.store_string(text)
	f.close()
	DirAccess.remove_absolute(path)
	if DirAccess.rename_absolute(path + ".new", path) != OK:
		return false
	var keep := {}
	for e in entries:
		keep[str(e.dir)] = true
	for d in DirAccess.get_directories_at(root(updates_dir)):
		if not keep.has(d):
			_remove_tree(root(updates_dir).path_join(d))
	for z in DirAccess.get_files_at(root(updates_dir)):
		if z.ends_with(".zip") or z.ends_with(".part"):
			DirAccess.remove_absolute(root(updates_dir).path_join(z))
	return true


static func _read_index(updates_dir: String) -> Array:
	var path := root(updates_dir).path_join(INDEX)
	if not FileAccess.file_exists(path):
		return []
	var m = preload("res://boot/textproto.gd").parse(FileAccess.get_file_as_string(path), ["installed"])
	if m == null:
		return []
	return m.get("installed", [])


static func _remove_tree(path: String) -> void:
	if not DirAccess.dir_exists_absolute(path):
		return
	for f in DirAccess.get_files_at(path):
		DirAccess.remove_absolute(path.path_join(f))
	for d in DirAccess.get_directories_at(path):
		_remove_tree(path.path_join(d))
	DirAccess.remove_absolute(path)
