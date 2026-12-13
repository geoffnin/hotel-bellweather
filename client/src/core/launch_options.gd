class_name LaunchOptions
extends RefCounted
## Command-line flags that pick the server. Pass them after `--`:
##   godot --path client -- --server=play.hotelbellweather.com --name=Geoff
##   ./hotel-bellweather.x86_64 -- --server=dev.hotelbellweather.com
##
## --server=HOST     wss://HOST/ws. A full ws:// or wss:// URL is used as is,
##                   and localhost or 127.0.0.1 (with an optional port) uses
##                   plain ws://. "fake" (the default) is the built-in
##                   FakeServer, which needs no network.
## --name=NAME       Your display name (default: your computer user name).
## --join=CODE       Join the game with this invite code once logged in.

const FAKE := "fake"

var server := FAKE
var url := ""
var name := ""
var join := ""
## Flags that weren't understood, to report them in the client.
var unknown: Array[String] = []


static func from_os() -> LaunchOptions:
	# Exported builds pass unknown flags through get_cmdline_args too, so
	# `--server=...` works with or without the `--` separator.
	var args := Array(OS.get_cmdline_user_args())
	for a in OS.get_cmdline_args():
		if str(a).begins_with("--server=") or str(a).begins_with("--name=") or str(a).begins_with("--join="):
			if not args.has(a):
				args.append(a)
	var o := parse(PackedStringArray(args))
	if o.name == "":
		o.name = default_name()
	return o


static func parse(args: PackedStringArray) -> LaunchOptions:
	var o := LaunchOptions.new()
	var i := 0
	while i < args.size():
		var a := args[i]
		var key := a
		var value := ""
		var eq := a.find("=")
		if eq >= 0:
			key = a.substr(0, eq)
			value = a.substr(eq + 1)
		elif a in ["--server", "--name", "--join"] and i + 1 < args.size():
			i += 1
			value = args[i]
		match key:
			"--server": o.server = value.strip_edges()
			"--name": o.name = value.strip_edges().left(32)
			"--join": o.join = value.strip_edges().to_upper()
			_: o.unknown.append(a)
		i += 1
	if o.server == "":
		o.server = FAKE
	o.url = to_url(o.server)
	return o


## The WebSocket URL for a --server value, or "" for the fake server.
static func to_url(server_flag: String) -> String:
	var s := server_flag.strip_edges()
	if s == "" or s == FAKE:
		return ""
	if s.begins_with("ws://") or s.begins_with("wss://"):
		return s
	var scheme := "wss"
	var host := s.get_slice(":", 0)
	if host in ["localhost", "127.0.0.1"]:
		scheme = "ws"
	return "%s://%s/ws" % [scheme, s.trim_suffix("/")]


func is_fake() -> bool:
	return url == ""


static func default_name() -> String:
	for v in ["USER", "USERNAME"]:
		var n := OS.get_environment(v).strip_edges()
		if n != "":
			return n.left(32)
	return "Guest"
