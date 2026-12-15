class_name NetServer
extends MessageSource

## Joining the game given at start failed: the server couldn't be reached,
## or it refused the join. It isn't emitted again once the join succeeds.
signal join_failed(why: String)
## A real server over WebSocket (docs/protocol.md). Logs in, turns typed
## lines into requests, and turns the server's results and events into the
## messages the router and panes already understand.
##
## The server sends map and room messages (a map only for worlds whose rooms
## are plotted); once one arrives it wins. Until then, and for older servers,
## this builds them from the game view each result carries: the room pane
## from the room, players and items, and a map of where you've walked
## (WalkedMap). Vocab is always built here.

const VERSION := 1
const MAX_RETRY_S := 10.0
## Server event kinds drawn in another kind's style.
const KIND_STYLE := {
	"dialogue": "npc", "travel": "scenery", "movement": "observe",
	"examine": "result", "map": "result", "inventory": "result",
	"moved": "result", "arrived": "result", "started": "result",
}
const DIRS := {"n": "north", "s": "south", "e": "east", "w": "west", "u": "up", "d": "down"}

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
## The game runs on this computer and share puts it online, so friends get
## the online code instead of the game's own.
var online_sharing := false
## Waiting for the player to pick a world before creating a game.
var picking_world := false

var _ws := WebSocketPeer.new()
var _connected := false
var _connecting := false
var _logged_in := false
var _token := ""
var _next_request := 1
## Request id -> {op, intent, move}.
var _requests := {}
## The latest game view, or {} before joining a game.
var _view := {}
var _map := WalkedMap.new()
var _server_map := false
var _server_room := false
var _retry_s := 1.0
var _retry_at := -1.0
var _sync_queued := false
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


## The host part of the URL, for display.
func host() -> String:
	var rest := url.get_slice("://", 1)
	return rest.get_slice("/", 0)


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
	if _sync_queued and _logged_in:
		_sync_queued = false
		_request("sync")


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
func _request(op: String, fields: Dictionary = {}, intent: int = -1, move: String = "") -> String:
	var id := str(_next_request)
	_next_request += 1
	var r := {"id": id, "op": op}
	r.merge(fields)
	if op in ["login", "resume"]:
		r.version = VERSION
	_requests[id] = {"op": op, "intent": intent, "move": move}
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
	_request("command", {"text": t}, id, _direction(words))


func create_game_of(world_id: String) -> void:
	picking_world = false
	_request("create", {"world": world_id} if world_id != "" else {})


func join_game(code: String) -> void:
	_request("join", {"code": code})


## The direction a command walks, if it's a move: "n", "north", "go north".
static func _direction(words: PackedStringArray) -> String:
	if words.is_empty():
		return ""
	var w := words[0].to_lower()
	if w == "go" and words.size() > 1:
		w = words[1].to_lower()
	w = DIRS.get(w, w)
	return w if w in ["north", "south", "east", "west", "up", "down"] else ""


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


## The name of the world a game view plays, for messages.
static func world_name(view: Dictionary) -> String:
	var w: Variant = view.get("world")
	if w is Dictionary and str(w.get("name", "")) != "":
		return str(w.name)
	return "the game"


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
		"map":
			_server_map = true
			_emit(m)
		"room":
			_server_room = true
			_emit(m)
		_:
			# styles, vocab, icons: passed through as is.
			_emit(m)


func _on_result(m: Dictionary) -> void:
	var req: Dictionary = _requests.get(str(m.get("id", "")), {"op": "", "intent": -1, "move": ""})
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
	_apply_view(data.get("game"), req.move)
	match req.op:
		"create":
			if online_sharing:
				_system("You're waiting to begin %s. Type share to get a code friends can join with over the internet, and start when everyone's in." % world_name(_view))
			else:
				_system("You're waiting to begin %s. Game code %s: share it so friends can join. Type start when everyone's in." % [world_name(_view), _view.get("code", "?")])
		"share":
			var online := str(_view.get("online", ""))
			_system("Friends can join with code %s: they type join %s on their title screen. It works while this game is open on your computer." % [online, online])
		"leave":
			_system("You left the game. Type create to start a game, or join CODE to join a friend's.")
		"join":
			var code := str(_view.get("online", "")) if str(_view.get("online", "")) != "" else str(_view.get("code", "?"))
			_system("You joined %s, game %s. The host types start to begin." % [world_name(_view), code])
	if req.op in ["create", "join"]:
		_joining = false
		game_joined.emit()
	if intent >= 0:
		_emit({"re": intent})


func _on_event(m: Dictionary) -> void:
	var kind := str(m.get("kind", ""))
	var stream := str(m.get("stream", "world"))
	var out := {"stream": stream, "kind": kind, "text": str(m.get("text", ""))}
	if m.get("data") != null:
		out.data = m.data
	if KIND_STYLE.has(kind):
		out.style = KIND_STYLE[kind]
	# Events don't carry the game view; a world event may have changed who
	# is here or what's in the room, so fetch the view (once per frame).
	if stream == "world" and not kind in ["speech", "dialogue", "draining"]:
		_sync_queued = true
	var data: Dictionary = m.data if m.get("data") is Dictionary else {}
	match kind:
		"room":
			if stream == "world":
				var note := room_note(out.text, data.get("short", false))
				note.merge(out, false)
				note.erase("text")
				out = note
			else:
				out.runs = room_block(out.text)
		"help":
			out.runs = help_block(out.text)
		"moved", "arrived", "examine":
			# The room you walked into, or looked around: its name as a title.
			if data.has("room"):
				out.runs = room_block(out.text)
		"draining":
			out.kind = "event"
			out.text = "The server is restarting by %s. Keep playing until then; this game ends with the restart." \
				% Time.get_time_string_from_unix_time(int(m.get("deadline", 0)) / 1000 + _utc_offset_s()).left(5)
	_emit(out)


static func _utc_offset_s() -> int:
	return int(Time.get_time_zone_from_system().get("bias", 0)) * 60


## A room's text with its first line, the name, as a title.
static func room_block(text: String) -> Array:
	var nl := text.find("\n")
	if nl < 0:
		return [{"text": text, "style": "room.title"}]
	return [{"text": text.substr(0, nl), "style": "room.title"}, {"text": text.substr(nl)}]


## The help's section titles as headings and each command's usage as a
## verb; the descriptions and notes keep the help's own colour.
static func help_block(text: String) -> Array:
	var runs: Array = []
	var lines := text.split("\n")
	for i in lines.size():
		var line := lines[i]
		var nl := "\n" if i < lines.size() - 1 else ""
		var usage_end := line.find("  ", 2)
		if line.begins_with("  ") and usage_end > 2:
			runs.append({"text": "  "})
			runs.append({"text": line.substr(2, usage_end - 2), "style": "verb"})
			runs.append({"text": line.substr(usage_end) + nl})
		elif line != "" and i + 1 < lines.size() and lines[i + 1].begins_with("  "):
			runs.append({"text": line, "style": "panel.heading"})
			runs.append({"text": nl})
		else:
			runs.append({"text": line + nl})
	return runs


## The world stream's short note for a room: its name and the first
## sentence of its description. A short note from the server (its name and
## who is there) is shown as it is.
static func room_note(text: String, short := false) -> Dictionary:
	if short:
		return {"stream": "world", "kind": "room", "runs": room_block(text)}
	var lines := text.split("\n")
	var name := lines[0] if lines.size() > 0 else ""
	var desc := lines[1] if lines.size() > 1 else ""
	var stop := desc.find(". ")
	if stop >= 0:
		desc = desc.substr(0, stop + 1)
	var runs: Array = [{"text": name, "style": "room.title"}]
	if desc != "":
		runs.append({"text": "\n" + desc})
	return {"stream": "world", "kind": "room", "runs": runs}


## Parses "Name\nDescription…\nExits: north, east." from a room view.
static func parse_room(text: String) -> Dictionary:
	var lines := text.split("\n")
	var exits: Array = []
	var body := PackedStringArray()
	for i in range(1, lines.size()):
		var l := lines[i]
		if l.begins_with("Exits: "):
			var list := l.trim_prefix("Exits: ").trim_suffix(".")
			if list != "none":
				for d in list.split(","):
					exits.append(d.strip_edges())
		else:
			body.append(l)
	return {"name": lines[0] if lines.size() > 0 else "", "text": "\n".join(body), "exits": exits}


func _apply_view(game: Variant, move: String) -> void:
	if not game is Dictionary:
		if not _view.is_empty():
			# Out of the game (the server restarted): clear its map and room.
			_map.clear()
			if not _server_map:
				_emit({"type": "map", "nodes": {}, "edges": []})
			if not _server_room:
				_emit({"type": "room"})
			_emit({"type": "vocab", "targets": {}})
			_emit({"type": "report"})
		_view = {}
		return
	var prev := _view
	_view = game
	if prev.get("phase") != game.get("phase") or prev.get("code") != game.get("code"):
		_map.clear()
		prev = {}
	var self_view: Dictionary = game.get("self", {})
	var room_id := str(self_view.get("room", game.get("room", {}).get("id", "")))
	var room := parse_room(str(game.get("room", {}).get("description", "")))
	var from := str(prev.get("self", {}).get("room", ""))
	_map.visit(room_id, room.name, from if from != room_id else "", move if from != room_id else "")
	if not _server_map:
		# The server lists only the exits that are open, in the lobby too.
		var map_msg := _map.to_message(room_id, room.exits)
		_emit(map_msg)
	if not _server_room:
		_emit(room_message(game, room, _map))
	_emit(vocab_message(game, room))


## The room pane's {type: "room"} from a game view.
static func room_message(game: Dictionary, room: Dictionary, walked: WalkedMap = null) -> Dictionary:
	var self_view: Dictionary = game.get("self", {})
	var here := str(self_view.get("room", ""))
	var exits: Array = []
	for d in room.exits:
		var e := {"dir": d}
		if walked and walked.at.has(here) and WalkedMap.STEP.has(d):
			var p: Vector2i = walked.at[here] + WalkedMap.STEP[d]
			for id in walked.at:
				if walked.at[id] == p and walked.edges.has(WalkedMap._key(here, id)):
					e.to = walked.names[id]
		exits.append(e)
	var people: Array = []
	var party: Array = []
	for p in game.get("players", []):
		var is_self: bool = p.get("id") == self_view.get("id")
		var with_you: bool = str(p.get("room", "")) == here and here != ""
		if with_you and not is_self:
			people.append({"name": p.get("name", "")})
		var entry := {"name": p.get("name", ""), "online": p.get("connected", false), "self": is_self}
		if with_you:
			entry.where = room.name
		party.append(entry)
	var things: Array = []
	for i in game.get("items", []):
		things.append({"name": i.get("name", "")})
	return {"type": "room", "name": room.name, "exits": exits, "people": people, "things": things, "party": party}


## Verbs from the server's help, and what's in reach, for highlighting and
## tab completion.
static func vocab_message(game: Dictionary, room: Dictionary) -> Dictionary:
	var verbs := {}
	for v in ["look", "go", "examine", "open", "use", "take", "drop", "inventory", "map", "help", "start",
			"north", "south", "east", "west", "up", "down"]:
		verbs[v] = "verb"
	for v in ["talk", "ask", "say", "shout"]:
		verbs[v] = "verb.social"
	var targets := {}
	for d in room.exits:
		targets[d] = "exit"
	for i in game.get("items", []) + game.get("inventory", []):
		targets[str(i.get("name", ""))] = "item"
	var here := str(game.get("self", {}).get("room", ""))
	for p in game.get("players", []):
		if str(p.get("room", "")) == here and p.get("id") != game.get("self", {}).get("id"):
			targets[str(p.get("name", ""))] = "name.player"
	return {"type": "vocab", "verbs": verbs, "targets": targets}


func _system(text: String) -> void:
	print(text)  # also in the terminal, for runs from a shell
	_emit({"stream": "command", "kind": "system", "text": text})


func _emit(m: Dictionary) -> void:
	message_received.emit(m)
