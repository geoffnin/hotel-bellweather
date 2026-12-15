class_name LaunchOptions
extends RefCounted
## Command-line flags that pick the server. Pass them after `--`:
##   godot --path client -- --server=example.com --name=Geoff
##   ./hotel-bellweather.x86_64 -- --server=localhost:3000
##
## --server=HOST     wss://HOST/ws. A full ws:// or wss:// URL is used as is,
##                   and localhost or 127.0.0.1 (with an optional port) uses
##                   plain ws://. "local" is the game server bundled with
##                   the client (LocalServer), run on this computer: the
##                   default when there is one. "fake" is the built-in
##                   FakeServer, which needs no network: the default
##                   otherwise.
## --name=NAME       Fills in the terminal's login name (default: the saved
##                   name, else your computer user name).
## --join=CODE       Skip the terminal and join this game once logged in.
##                   With the bundled server, the code is a friend's online
##                   code, joined through the relay.
## --relay=URL       The relay (https://…) that joins friends to games hosted
##                   on their computers (relay/ in the repository). Default
##                   DEFAULT_RELAY; "none" turns online play off.

const FAKE := "fake"
const LOCAL := "local"
const FLAGS := ["--server", "--name", "--join", "--relay"]
## The relay the release uses. Empty until it's deployed.
const DEFAULT_RELAY := ""

var server := FAKE
var url := ""
var name := ""
var join := ""
var relay := DEFAULT_RELAY
## Whether --name was given (it then wins over the saved name).
var name_given := false
## Whether --server was given (else a bundled server wins over the fake one).
var server_given := false
## Flags that weren't understood, to report them in the client.
var unknown: Array[String] = []


static func from_os() -> LaunchOptions:
	# Exported builds pass unknown flags through get_cmdline_args too, so
	# `--server=...` works with or without the `--` separator.
	var engine := OS.get_cmdline_args()
	var args := PackedStringArray()
	var i := 0
	while i < engine.size():
		var a := engine[i]
		if a in FLAGS and i + 1 < engine.size():
			args.append_array([a, engine[i + 1]])
			i += 1
		elif a.get_slice("=", 0) in FLAGS:
			args.append(a)
		i += 1
	args.append_array(OS.get_cmdline_user_args())
	var o := parse(args)
	o.name_given = o.name != ""
	if not o.server_given and LocalServer.find_binary() != "":
		o.server = LOCAL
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
		elif a in FLAGS:
			# A value is the next word, unless that's another flag.
			if i + 1 >= args.size() or args[i + 1].begins_with("--"):
				o.unknown.append(a + " (missing a value)")
				i += 1
				continue
			i += 1
			value = args[i]
		match key:
			"--server":
				o.server = value.strip_edges()
				o.server_given = o.server != ""
			"--name":
				o.name = value.strip_edges().left(32)
				o.name_given = o.name != ""
			"--join": o.join = value.strip_edges().to_upper()
			"--relay": o.relay = "" if value.strip_edges() == "none" else value.strip_edges()
			"--no-update", "--update-url": pass # Read by the updater (docs/client-updates.md).
			_: o.unknown.append(a)
		i += 1
	if o.server == "":
		o.server = FAKE
	o.url = to_url(o.server)
	return o


## The WebSocket URL for a --server value, or "" for the fake server.
static func to_url(server_flag: String) -> String:
	var s := server_flag.strip_edges()
	if s == "" or s == FAKE or s == LOCAL:
		return ""
	if s.begins_with("ws://") or s.begins_with("wss://"):
		return s
	var scheme := "wss"
	var host := s.get_slice(":", 0)
	if host in ["localhost", "127.0.0.1"]:
		scheme = "ws"
	return "%s://%s/ws" % [scheme, s.trim_suffix("/")]


func is_fake() -> bool:
	return server == FAKE


## The bundled server: its URL is known only once it has started.
func is_local() -> bool:
	return server == LOCAL


## Whether games on the bundled server can be shared, and friends' online
## codes joined, through the relay.
func is_online() -> bool:
	return is_local() and relay != ""


## The relay address a guest connects to for an online code.
static func play_url(relay_url: String, code: String) -> String:
	var base := relay_url.strip_edges().trim_suffix("/")
	if base.begins_with("https://"):
		base = "wss://" + base.substr(8)
	elif base.begins_with("http://"):
		base = "ws://" + base.substr(7)
	elif not base.begins_with("ws"):
		base = "wss://" + base
	return "%s/v1/play/%s" % [base, code]


static func default_name() -> String:
	for v in ["USER", "USERNAME"]:
		var n := OS.get_environment(v).strip_edges()
		if n != "":
			return n.left(32)
	return "Guest"
