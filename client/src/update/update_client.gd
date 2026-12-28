class_name UpdateClient
extends Node
## Checks the update manifest and downloads a newer build's packs into
## user://updates/packs. Patchable: it ships in the packs it downloads, so
## later builds can change how updates are fetched. The frozen part (loading
## packs at start, the install state, the key) is boot/updater.gd.

## Bytes downloaded so far and the total, across all packs to fetch.
signal progress(done: int, total: int)
## A file of the update starts downloading (a pack or a server zip).
signal fetching(file: String, size: int)
## Bytes of the file downloading now, and its signed size.
signal file_progress(done: int, total: int)
## The file downloaded and its SHA-256 matches the signed one.
signal verified(file: String, sha256: String, size: int)
## A server zip is being unpacked.
signal unpacking(file: String)

const MANIFEST_TIMEOUT := 6.0
const PACK_TIMEOUT := 180.0
## Before its signature is checked, the manifest is only trusted this far.
const MANIFEST_MAX_BYTES := 256 * 1024
const SIGNATURE_MAX_BYTES := 4096

## Where updates come from, tried in order: the relay Worker's copy of the
## latest release (relay/fetch-updates.sh), then the GitHub release itself
## if the Worker can't be reached or its copy doesn't check out. Constants
## here rather than project settings, because a pack can't change project
## settings but can change this script.
const MANIFEST_URLS: PackedStringArray = [
	LaunchOptions.DEFAULT_RELAY + "/v1/updates/manifest.textproto",
	"https://github.com/geoffnin/hotel-bellweather/releases/latest/download/manifest.textproto",
]

var manifest_urls := MANIFEST_URLS
## The manifest that checked out; packs download from beside it.
var manifest_url := ""
## The frozen updater (boot/updater.gd); tests pass their own.
var updater: Node
## Packs already on disk are skipped; the rest download here.
var _downloading: HTTPRequest
var _done_before := 0
var _total := 0
var _file_size := 0


func _init(with_updater: Node = null) -> void:
	updater = with_updater if with_updater != null else Engine.get_main_loop().root.get_node("Updater")
	for arg in OS.get_cmdline_args() + OS.get_cmdline_user_args():
		if arg.begins_with("--update-url="):
			manifest_urls = PackedStringArray([arg.trim_prefix("--update-url=")])


func _process(_delta: float) -> void:
	if _downloading != null:
		var got := maxi(_downloading.get_downloaded_bytes(), 0)
		progress.emit(_done_before + got, _total)
		file_progress.emit(got, _file_size)


## Fetches and checks the manifest. Returns {"manifest": Dictionary} or
## {"error": String}.
## The first address that answers with a good manifest wins; if none does,
## the first address's error is returned.
func check() -> Dictionary:
	if manifest_urls.is_empty():
		return {"error": "no update address set"}
	var first := {}
	for url in manifest_urls:
		var r := await _check(url)
		if r.has("manifest"):
			manifest_url = url
			return r
		if first.is_empty():
			first = r
	return first


func _check(url: String) -> Dictionary:
	var body := await _fetch(url, MANIFEST_MAX_BYTES)
	if body.has("error"):
		return body
	var sig := await _fetch(url + ".sig", SIGNATURE_MAX_BYTES)
	if sig.has("error"):
		return {"error": "the update isn't signed"}
	if not updater.verify(body.data, sig.data):
		return {"error": "the update's signature doesn't match"}
	return parse_manifest(body.data.get_string_from_utf8())


static func parse_manifest(text: String) -> Dictionary:
	var m = preload("res://boot/textproto.gd").parse(text, ["packs", "notes", "servers"])
	if m == null or str(m.get("build", "")) == "" or str(m.get("engine", "")) == "" or m.get("packs", []).is_empty():
		return {"error": "the update's manifest is unreadable"}
	for p in m.packs:
		var f := str(p.get("file", ""))
		if f == "" or f.contains("/") or f.contains("\\") or f.begins_with(".") or str(p.get("sha256", "")).length() != 64:
			return {"error": "the update's manifest is unreadable"}
	for sv in m.get("servers", []):
		var f := str(sv.get("file", ""))
		if not f.ends_with(".zip") or f.contains("/") or f.contains("\\") or f.begins_with(".") or str(sv.get("sha256", "")).length() != 64:
			return {"error": "the update's manifest is unreadable"}
	m["notes"] = m.get("notes", [])
	m["servers"] = m.get("servers", [])
	return {"manifest": m}


## Whether `m` is newer than the build running now, and newer than any build
## the client fell back from.
func is_newer(m: Dictionary) -> bool:
	var rejected: String = updater.rejected_build()
	if rejected != "" and updater.compare(m.build, rejected) <= 0:
		return false
	return updater.compare(m.build, updater.build()) > 0


## Whether `m` needs a new executable: another engine, or a change to the
## frozen updater or start-up settings (boot/updater.gd FROZEN_VERSION).
func needs_new_download(m: Dictionary) -> bool:
	return m.engine != updater.engine_version() or int(m.get("frozen_version", 0)) != updater.FROZEN_VERSION


## Bytes still to download for `m`.
func download_size(m: Dictionary) -> int:
	var n := 0
	for p in packages(m):
		if not p.have:
			n += p.size
	return n


## The packages of `m` in download order, like a package manager's list:
## each pack and this platform's server, as {name, file, size, have}.
## `have` is true when the same file is already on disk, so it's skipped.
func packages(m: Dictionary) -> Array:
	var out := []
	for p in m.packs:
		out.append({"name": package_name(p.file), "file": str(p.file), "size": int(p.get("size", 0)), "have": updater.pack_ok(p)})
	var sv := ServerBundle.for_platform(m)
	if not sv.is_empty():
		out.append({"name": "server", "file": str(sv.file), "size": int(sv.get("size", 0)), "have": ServerBundle.have(updater.dir, sv)})
	return out


## A published file's name without its content hash and extension:
## "app-1a2b3c4d5e6f.pck" -> "app" (see HashedName in internal/clientupdate).
static func package_name(file: String) -> String:
	var base := file.get_basename()
	var dash := base.rfind("-")
	if dash > 0 and base.length() - dash - 1 == 12 and base.substr(dash + 1).is_valid_hex_number():
		return base.left(dash)
	return base


## Downloads and checks every pack of `m` not already on disk. Returns "" or
## an error.
func download(m: Dictionary) -> String:
	DirAccess.make_dir_recursive_absolute(updater.packs_dir())
	_total = download_size(m)
	_done_before = 0
	var base := manifest_url.get_base_dir()
	for p in m.packs:
		if updater.pack_ok(p):
			continue
		var err := await _download_file(base, p, updater.packs_dir())
		if err != "":
			return err
	# The game server for this platform, which the client runs itself
	# (LocalServer). It goes with this build, so a fallback to the build
	# before also runs that build's server.
	var sv := ServerBundle.for_platform(m)
	if not sv.is_empty():
		var root := ServerBundle.root(updater.dir)
		DirAccess.make_dir_recursive_absolute(root)
		if not ServerBundle.have(updater.dir, sv):
			var err := await _download_file(base, sv, root)
			if err != "":
				return err
			unpacking.emit(str(sv.file))
			await get_tree().process_frame
			err = ServerBundle.unpack(updater.dir, sv, root.path_join(sv.file))
			if err != "":
				return err
		if not ServerBundle.record(updater.dir, m.build, sv):
			return "couldn't save the game server's install record"
	progress.emit(_total, _total)
	return ""


## Downloads one signed file (a pack or a server zip) into `dir` and checks
## its SHA-256. Returns "" or an error.
func _download_file(base: String, p: Dictionary, dir: String) -> String:
	var final_path := dir.path_join(p.file)
	var tmp := final_path + ".part"
	var req := HTTPRequest.new()
	req.timeout = PACK_TIMEOUT
	req.download_file = tmp
	# The signed size: a bigger answer stops before it fills the disk.
	req.body_size_limit = maxi(int(p.get("size", 0)), 1)
	add_child(req)
	_downloading = req
	_file_size = int(p.get("size", 0))
	fetching.emit(str(p.file), _file_size)
	var err := req.request(base.path_join(p.file))
	var result: Array = [HTTPRequest.RESULT_CANT_CONNECT, 0]
	if err == OK:
		result = await req.request_completed
		# Carry on outside the signal, so the request can be freed.
		await get_tree().process_frame
	_downloading = null
	req.queue_free()
	if result[0] == HTTPRequest.RESULT_BODY_SIZE_LIMIT_EXCEEDED:
		DirAccess.remove_absolute(tmp)
		return "%s arrived damaged (bigger than the signed size)" % p.file
	if result[0] != HTTPRequest.RESULT_SUCCESS or result[1] != 200:
		DirAccess.remove_absolute(tmp)
		return "couldn't download %s (%s)" % [p.file, _describe(result[0], result[1])]
	if FileAccess.get_sha256(tmp) != str(p.sha256).to_lower():
		DirAccess.remove_absolute(tmp)
		return "%s arrived damaged" % p.file
	if FileAccess.file_exists(final_path):
		DirAccess.remove_absolute(final_path)
	var moved := DirAccess.rename_absolute(tmp, final_path)
	if moved != OK:
		DirAccess.remove_absolute(tmp)
		return "couldn't save %s (%s)" % [p.file, error_string(moved)]
	_done_before += int(p.get("size", 0))
	file_progress.emit(_file_size, _file_size)
	verified.emit(str(p.file), str(p.sha256).to_lower(), _file_size)
	return ""


func _fetch(url: String, max_bytes: int) -> Dictionary:
	var req := HTTPRequest.new()
	req.timeout = MANIFEST_TIMEOUT
	req.body_size_limit = max_bytes
	add_child(req)
	var err := req.request(url)
	var result: Array = [HTTPRequest.RESULT_CANT_CONNECT, 0, [], PackedByteArray()]
	if err == OK:
		result = await req.request_completed
		await get_tree().process_frame
	req.queue_free()
	if result[0] == HTTPRequest.RESULT_BODY_SIZE_LIMIT_EXCEEDED:
		return {"error": "the update server sent a file bigger than %d bytes" % max_bytes}
	if result[0] != HTTPRequest.RESULT_SUCCESS or result[1] != 200:
		return {"error": "couldn't reach the update server (%s)" % _describe(result[0], result[1])}
	return {"data": result[3]}


static func _describe(result: int, code: int) -> String:
	if result == HTTPRequest.RESULT_SUCCESS:
		return "HTTP %d" % code
	if result == HTTPRequest.RESULT_TIMEOUT:
		return "timed out"
	return "network error %d" % result
