class_name LocalServer
extends Node
## The game server bundled with the desktop client, run on this computer so
## the real game plays with no internet and no hosting (see
## docs/player-hosted-multiplayer.md). It listens on 127.0.0.1 only, on a
## port the system picks, and closes when the client does: it exits when its
## standard input closes, which happens even if the client crashes.
##
## A game started with run WORLD --log writes a log of everything that
## happens in it to game-logs/ in the client's user data folder (log_dir),
## for reading the game back afterwards; other games write none. The folder reaches the server as
## $BELLWEATHER_LOG_DIR, which an older server ignores.
##
## Where the server is: $BELLWEATHER_SERVER if set (for development), else
## the one an update delivered for the build running now (ServerBundle), else
## server/bellweather-server next to the client's executable (in
## Contents/Resources/ of the app on a Mac), else the one inside the
## client's own pack (EMBEDDED), unpacked to user data on first use. Its
## worlds are in worlds/ beside it.
##
## The Windows build carries its server inside the executable, so it plays
## even when started straight from its zip, where Windows copies out the
## executable alone.

signal started(url: String)
signal failed(why: String)
## After started or failed, for wait_url.
signal settled

const DIR := "server"
## A zip of the server and its worlds inside the client's pack, laid out
## like an update's server zip (ServerBundle). Only the Windows export
## includes it (export_presets.cfg).
const EMBEDDED := "res://server/bundled.zip"
## Where the embedded server is unpacked, one folder per client build.
const UNPACKED := "user://bundled-server"
## Why the last unpack_embedded call found no server in a zip that exists.
static var unpack_error := ""
## The folder in user data where games write their logs.
const LOG_DIR := "user://game-logs"
## How long the server has to say it's ready.
const START_TIMEOUT_S := 20.0

## ws://127.0.0.1:PORT/ws once the server is ready, else "".
var url := ""
## The relay's base URL (https://…) the server shares games through, or ""
## for none. Set before start.
var relay := ""
## Why the server didn't start, or "" while starting or once ready.
var error := ""
var _pid := -1
var _stdio: FileAccess
var _stderr: FileAccess
var _readers: Array[Thread] = []
var _log := PackedStringArray()
var _deadline := 0.0


## The bundled server's executable, or "" when there is none (a development
## run from the editor, or a build without it).
static func find_binary() -> String:
	var env := OS.get_environment("BELLWEATHER_SERVER")
	if env != "":
		return env if FileAccess.file_exists(env) else ""
	var updater: Node = Engine.get_main_loop().root.get_node_or_null("Updater") if Engine.get_main_loop() is SceneTree else null
	if updater != null and updater.enabled():
		var updated := ServerBundle.binary_for(updater.dir, updater.build())
		if updated != "":
			return updated
	var path := bundled_dir().path_join(ServerBundle.binary_name())
	if FileAccess.file_exists(path):
		return path
	return unpack_embedded(EMBEDDED, UNPACKED, str(ProjectSettings.get_setting("application/config/version", "0.0.0")))


## The server unpacked from the zip at `zip_path` into `into` for `build`,
## as an OS path, unpacking it first if this build hasn't yet and removing
## other builds' copies. "" when there is no zip or it won't unpack.
static func unpack_embedded(zip_path: String, into: String, build: String) -> String:
	unpack_error = ""
	if not FileAccess.file_exists(zip_path):
		return ""
	var server := {"file": build + ".zip"}
	if not ServerBundle.have(into, server):
		var err := ServerBundle.unpack(into, server, zip_path)
		if err != "":
			push_warning("the bundled game server: " + err)
			unpack_error = err
			return ""
		var root := ServerBundle.root(into)
		for d in DirAccess.get_directories_at(root):
			if d != build:
				ServerBundle._remove_tree(root.path_join(d))
	return ProjectSettings.globalize_path(ServerBundle.root(into).path_join(build).path_join(ServerBundle.binary_name()))


## The server/ folder beside the client's executable, or on a Mac in the
## app's Contents/Resources/ (Contents/MacOS/ is for code only, and the
## server's worlds aren't).
static func bundled_dir() -> String:
	return bundled_dir_for(OS.get_executable_path(), OS.get_name())


static func bundled_dir_for(executable: String, os_name: String) -> String:
	var dir := executable.get_base_dir()
	if os_name == "macOS":
		dir = dir.get_base_dir().path_join("Resources")
	return dir.path_join(DIR)


## Where the server writes each game's log, as a path on this computer.
static func log_dir() -> String:
	return ProjectSettings.globalize_path(LOG_DIR)


## The arguments the server runs with, given its executable.
static func arguments(binary: String, relay_url := "") -> PackedStringArray:
	var dir := binary.get_base_dir()
	var args := PackedStringArray(["-worlds", dir.path_join("worlds"), "-addr", "127.0.0.1:0", "-exit-with-stdin"])
	if relay_url != "":
		args.append_array(["-relay", relay_url])
	return args


func start() -> void:
	if _pid > 0 or url != "":
		return
	var binary := find_binary()
	if binary == "":
		if FileAccess.file_exists(EMBEDDED):
			_fail("The game server inside this client couldn't be unpacked to %s: %s." % [ProjectSettings.globalize_path(UNPACKED), unpack_error])
		else:
			_fail("The game server isn't bundled with this client.")
		return
	if OS.get_environment("BELLWEATHER_LOG_DIR") == "":
		OS.set_environment("BELLWEATHER_LOG_DIR", log_dir())
	var info := OS.execute_with_pipe(binary, arguments(binary, relay))
	if info.is_empty() or int(info.get("pid", -1)) <= 0:
		_fail("Couldn't start the game server at %s." % binary)
		return
	_pid = int(info.pid)
	_stdio = info.stdio
	_stderr = info.stderr
	_deadline = Time.get_ticks_msec() / 1000.0 + START_TIMEOUT_S
	# Blocking reads, one thread a pipe: the server's log must be drained or
	# it stalls once the pipe fills.
	for pipe in [_stdio, _stderr]:
		var t := Thread.new()
		t.start(_read.bind(pipe))
		_readers.append(t)


## The server's URL once it's ready, or "" if it couldn't start.
func wait_url() -> String:
	if url == "" and error == "":
		if _pid <= 0:
			start()
		if url == "" and error == "":
			await settled
	return url


func _read(pipe: FileAccess) -> void:
	while pipe.is_open() and pipe.get_error() == OK:
		var line := pipe.get_line()
		if pipe.get_error() != OK and line == "":
			break
		_line.call_deferred(line)


func _line(line: String) -> void:
	if line.strip_edges() == "":
		return
	_log.append(line)
	if _log.size() > 50:
		_log.remove_at(0)
	# A ready line read before a failure or stop is handled late: ignore it.
	if url == "" and error == "" and _pid > 0 and line.begins_with("{"):
		var m: Variant = JSON.parse_string(line)
		if m is Dictionary and m.get("type") == "ready" and str(m.get("url", "")) != "":
			url = str(m.url)
			started.emit(url)
			settled.emit()


func _process(_delta: float) -> void:
	if _pid <= 0 or url != "" or error != "":
		return
	if not OS.is_process_running(_pid):
		_fail("The game server stopped: %s" % last_log())
	elif Time.get_ticks_msec() / 1000.0 > _deadline:
		_fail("The game server didn't start within %d seconds: %s" % [START_TIMEOUT_S, last_log()])


## The server's last few log lines, for error messages.
func last_log() -> String:
	return " / ".join(_log.slice(maxi(0, _log.size() - 3)))


func _fail(why: String) -> void:
	error = why
	push_warning(why)
	stop()
	failed.emit(why)
	settled.emit()


## Stops the server; its games end with it.
func stop() -> void:
	if _pid > 0 and OS.is_process_running(_pid):
		OS.kill(_pid)
	_pid = -1
	for t in _readers:
		t.wait_to_finish()
	_readers.clear()
	_stdio = null
	_stderr = null


func _exit_tree() -> void:
	stop()
