class_name NetServer
extends MessageSource

## Joining the game given at start failed: the server couldn't be reached,
## or it refused the join. It isn't emitted again once the join succeeds.
signal join_failed(why: String)
## You left the game you were in (the leave command succeeded).
signal game_left
## A real server over WebSocket (docs/protocol.md). Logs in, turns typed
## lines into requests, and turns the server's results and events into the
## messages the router and panes already understand.
##
## The server says everything about the game: events come with their style
## and styled runs, and it pushes the map, room and vocab panes whenever they
## change. This only wraps the socket, the requests and the connection's own
## messages; it never works out game facts itself.

const VERSION := 1
const MAX_RETRY_S := 10.0
## wss://host/ws, or ws:// for a local server.
var url := ""
var player_name := "Guest"
## An invite code to join once logged in.
var join_code := ""
## Create a game once logged in (the terminal calls create_game_of instead).
var create_game := false
## Still joining the game given at start (see join_failed).
var _joining := false
## Logged in from the terminal screen, which says what to type itself.
var quiet_login := false
## Waiting for the player to pick a world before creating a game.
var picking_world := false

var _ws := WebSocketPeer.new()
var _connected := false
var _connecting := false
var _logged_in := false
var _token := ""
var _next_request := 1
## Request id -> {op, intent}.
var _requests := {}
## The latest game view, or {} before joining a game.
var _view := {}
var _retry_s := 1.0
var _retry_at := -1.0
var _status := ""


func _init(server_url: String = "", name: String = "Guest", join: String = "", create := false) -> void:
	url = server_url
	player_name = name
	join_code = join
	_joining = join != ""
	create_game = create and join == ""


func start() -> void:
	_system("Connecting to %s as %s…" % [host(), player_name])
	_open()


func status() -> String:
	return _status


## The host part of the URL, for display. This computer's own address
## reads as localhost, which is what players know it by.
func host() -> String:
	var rest := url.get_slice("://", 1)
	var h := rest.get_slice("/", 0)
	for own in ["127.0.0.1", "[::1]"]:
		if h == own or h.begins_with(own + ":"):
			return "localhost" + h.substr(own.length())
	return h


func _set_status(s: String) -> void:
	if s != _status:
		_status = s
		status_changed.emit()


func _open() -> void:
	var target := url
	_ws = WebSocketPeer.new()
	_connected = false
	_connecting = true
	_set_status("%s · connecting" % host().to_upper())
	var err := _ws.connect_to_url(target)
	if err != OK:
		_connecting = false
		_on_closed("Can't open %s (error %d)." % [target, err])


func _process(_delta: float) -> void:
	if _retry_at >= 0.0 and _now() >= _retry_at:
		_retry_at = -1.0
		_open()
	if not (_connecting or _connected):
		return
	_ws.poll()
	match _ws.get_ready_state():
		WebSocketPeer.STATE_OPEN:
			if not _connected:
				_connected = true
				_connecting = false
				_on_open()
			while _ws.get_available_packet_count() > 0:
				receive_text(_ws.get_packet().get_string_from_utf8())
		WebSocketPeer.STATE_CLOSED:
			var why := _ws.get_close_reason()
			_on_closed(why if why != "" else ("closed" if _connected else "Can't reach %s." % host()))


func _now() -> float:
	return Time.get_ticks_msec() / 1000.0


func _on_open() -> void:
	_retry_s = 1.0
	_set_status("%s · logging in" % host().to_upper())
	if _token != "":
		_request("resume", {"token": _token})
	else:
		_request("login", {"name": player_name})


func _on_closed(why: String) -> void:
	var was := _connected
	_connected = false
	_connecting = false
	_logged_in = false
	for id in _requests:
		var intent: int = _requests[id].intent
		if intent >= 0:
			_emit({"re": intent, "stream": "command", "kind": "error", "text": "The connection dropped before the reply; it may or may not have happened."})
	_requests.clear()
	# Say so once; later retries only show in the status bar.
	if _fail_join(why):
		pass  # The listener takes over; it frees this source.
	elif was:
		_system("Lost the connection to %s (%s). Reconnecting…" % [host(), why])
	elif _retry_s <= 1.0:
		_system("%s It keeps trying every few seconds." % why)
	_set_status("%s · offline" % host().to_upper())
	_retry_at = _now() + _retry_s
	_retry_s = minf(_retry_s * 2.0, MAX_RETRY_S)


## Ends a pending start-up join with join_failed, once. Returns false, so the
## caller reports the problem itself, when nothing listens for it.
func _fail_join(why: String) -> bool:
	if not _joining:
		return false
	_joining = false
	if join_failed.get_connections().is_empty():
		return false
	join_failed.emit(why)
	return true


func _exit_tree() -> void:
	if _connected or _connecting:
		_ws.close()


## Sends a request; returns its id.
func _request(op: String, fields: Dictionary = {}, intent: int = -1) -> String:
	var id := str(_next_request)
	_next_request += 1
	var r := {"id": id, "op": op}
	r.merge(fields)
	if op in ["login", "resume"]:
		r.version = VERSION
	_requests[id] = {"op": op, "intent": intent}
	_send(JSON.stringify(r))
	return id


## Overridden in tests.
func _send(text: String) -> void:
	_ws.send_text(text)


func send_intent(id: int, text: String) -> void:
	var t := text.strip_edges()
	if not _logged_in:
		_emit({"re": id, "stream": "command", "kind": "error", "text": "Not connected yet; it's still trying."})
		return
	var words := t.split(" ", false)
	var verb := words[0].to_lower() if words.size() > 0 else ""
	if _view.is_empty():
		if picking_world and not verb in ["create", "new", "join", "sync"]:
			var picked := pick_world(worlds, t)
			if picked == "":
				_emit({"re": id, "stream": "command", "kind": "error", "text": "Type a world's number or name."})
				return
			picking_world = false
			_request("create", {"world": picked}, id)
			return
		if verb in ["create", "new"]:
			var named := t.substr(t.find(" ") + 1) if words.size() > 1 else ""
			var picked := pick_world(worlds, named) if named != "" else ""
			if named != "" and picked == "":
				_emit({"re": id, "stream": "command", "kind": "error", "text": "This server has no world called %s." % named})
				return
			picking_world = false
			_request("create", {"world": picked} if picked != "" else {}, id)
			return
		if verb == "join" and words.size() == 2:
			_request("join", {"code": words[1]}, id)
			return
	if verb == "leave" and words.size() == 1 and not _view.is_empty():
		_request("leave", {}, id)
		return
	if verb in ["share", "invite"] and words.size() == 1 and not _view.is_empty():
		_system("Putting the game online…")
		_request("share", {}, id)
		return
	if verb == "sync" and words.size() == 1:
		_request("sync", {}, id)
		return
	_request("command", {"text": t}, id)


func create_game_of(world_id: String, log := false) -> void:
	picking_world = false
	var r := {"world": world_id} if world_id != "" else {}
	if log:
		r["log"] = true
	_request("create", r)


func join_game(code: String) -> void:
	_request("join", {"code": code})


## The list of worlds to pick from, numbered.
static func world_menu(list: Array) -> String:
	var lines := ["Pick a world to play:"]
	for i in list.size():
		lines.append("  %d. %s" % [i + 1, str(list[i].get("name", list[i].get("id", "?")))])
	lines.append("Type its number or name.")
	return "\n".join(lines)


## The id of the world text names: its number in the list, its id, or its
## name (case and a leading "the" don't matter). "" when none matches.
static func pick_world(list: Array, text: String) -> String:
	var t := text.strip_edges().to_lower()
	if t.is_valid_int() and int(t) >= 1 and int(t) <= list.size():
		return str(list[int(t) - 1].get("id", ""))
	var bare := func(s: String) -> String: return s.trim_prefix("the ").strip_edges()
	for w in list:
		var id := str(w.get("id", ""))
		var name := str(w.get("name", "")).to_lower()
		if t == id or t == name or bare.call(t) == bare.call(name):
			return id
	return ""


## Handles one frame of server JSON. Public so tests can feed it.
func receive_text(text: String) -> void:
	var m: Variant = JSON.parse_string(text)
	if not m is Dictionary:
		return
	match str(m.get("type", "")):
		"result":
			_on_result(m)
		"event":
			_on_event(m)
		_:
			# Panes (map, room, vocab, report) and sheets: passed through.
			_emit(m)


func _on_result(m: Dictionary) -> void:
	var req: Dictionary = _requests.get(str(m.get("id", "")), {"op": "", "intent": -1})
	_requests.erase(str(m.get("id", "")))
	var intent: int = req.intent
	if not m.get("ok", false):
		var err: Dictionary = m.get("error", {}) if m.get("error") is Dictionary else {}
		var code := str(err.get("code", ""))
		var msg := str(err.get("message", "The server refused that."))
		if req.op == "resume":
			# A restart forgets everyone; start again as a new arrival.
			# The login's empty view then clears the old game's panes.
			_token = ""
			_system("The server no longer knows you (%s). Logging in again." % msg)
			_request("login", {"name": player_name})
			return
		# A refused login (the host's server is closing) fails the join too.
		if req.op in ["join", "login"] and _fail_join(msg):
			return
		if intent >= 0:
			_emit({"re": intent, "stream": "command", "kind": "error", "text": msg})
		else:
			_emit({"stream": "command", "kind": "error", "text": msg})
		if req.op == "login" and code != "":
			_set_status("%s · %s" % [host().to_upper(), code.to_lower().replace("_", " ")])
		return
	var data: Dictionary = m.get("data", {}) if m.get("data") is Dictionary else {}
	match req.op:
		"login", "resume":
			_logged_in = true
			if data.has("token") and str(data.token) != "":
				_token = str(data.token)
			player_name = str(data.get("name", player_name))
			worlds = data.get("worlds", []) if data.get("worlds") is Array else []
			worlds_changed.emit()
			_set_status("%s · %s" % [host().to_upper(), player_name])
			if req.op == "login":
				if join_code != "":
					_system("Connected to %s as %s." % [host(), player_name])
					_request("join", {"code": join_code})
					join_code = ""
				elif create_game and worlds.size() > 1:
					_system("Connected to %s as %s.\n%s" % [host(), player_name, world_menu(worlds)])
					picking_world = true
					create_game = false
				elif create_game:
					_system("Connected to %s as %s." % [host(), player_name])
					_request("create")
					create_game = false
				elif quiet_login:
					_system("Connected to %s as %s." % [host(), player_name])
				else:
					_system("Connected to %s as %s. Type create to start a game, or join CODE to join a friend's." % [host(), player_name])
			else:
				_system("Reconnected to %s." % host())
	_apply_view(data.get("game"))
	# What a game's start, join or share means is the server's to say (it
	# sends a lobby notice); leaving puts you back at the client's own words.
	if req.op == "leave":
		# The screen goes back to the terminal, which says so.
		game_left.emit()
	if req.op in ["create", "join"]:
		_joining = false
		game_joined.emit()
	if intent >= 0:
		_emit({"re": intent})


func hosting() -> bool:
	return not _view.is_empty() and str(_view.get("host", "")) != "" \
		and _view.get("host") == (_view.get("self", {}) as Dictionary).get("id")


func _on_event(m: Dictionary) -> void:
	var out := {"stream": str(m.get("stream", "world")), "kind": str(m.get("kind", "")), "text": str(m.get("text", ""))}
	for k in ["data", "style", "runs"]:
		if m.get(k) != null:
			out[k] = m[k]
	if out.kind == "draining":
		# The deadline in the player's own time zone.
		out.kind = "event"
		out.text = "The server is restarting by %s. Keep playing until then; this game ends with the restart." \
			% Time.get_time_string_from_unix_time(int(m.get("deadline", 0)) / 1000 + _utc_offset_s()).left(5)
	_emit(out)


static func _utc_offset_s() -> int:
	return int(Time.get_time_zone_from_system().get("bias", 0)) * 60


## Keeps the game view. Leaving a game (or the server forgetting it) clears
## the panes it filled.
func _apply_view(game: Variant) -> void:
	if not game is Dictionary:
		if not _view.is_empty():
			_emit({"type": "map", "nodes": {}, "edges": []})
			_emit({"type": "room"})
			_emit({"type": "vocab", "targets": {}})
			_emit({"type": "report"})
		_view = {}
		return
	_view = game


func _system(text: String) -> void:
	print(text)  # also in the terminal, for runs from a shell
	_emit({"stream": "command", "kind": "system", "text": text})


func _emit(m: Dictionary) -> void:
	message_received.emit(m)
