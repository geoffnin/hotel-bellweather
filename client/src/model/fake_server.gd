class_name FakeServer
extends MessageSource
## A local stand-in for the server, set in the hotel's foyer. It answers a
## handful of commands, sends a style sheet and vocabulary, and emits timed
## scenery, chimes and another player's actions. Drive time with tick().

## Reply delay, so pending echoes are visible. Zero delivers at once.
var latency_ms := 250
## Timed scenery, chimes and the other player. Off in most tests.
var ambient := true
var room := "foyer"
var door_revealed := false
## The staff room off the lounge stays locked until you use the brass key.
var staff_unlocked := false
## The lift: the floor it is at, and while moving, where it's going and when
## it gets there.
var lift_at := "G"
var lift_to := ""
var lift_arrives := 0.0
var sheet_index := 0

var _now := 0.0
var _queue: Array = []
var _rng := RandomNumberGenerator.new()
var _next_scenery := 9.0
var _next_chime := 20.0
var _next_maya := 6.0
var _maya_room := "hallway"
var _maya_line := 0
var _chime_count := 0
var _visited := {"foyer": true}
var _maya_seen_room := ""
var _maya_seen_at := 0.0
## Rooms the server marks with a red dot: where a sound came from, until you go look.
var _marks := {}

## The unnumbered room opens onto a corridor this many rooms long, to show
## how the map copes with a floor far bigger than its pane.
const CORRIDOR := 1000
const AT := {"foyer": [0, 0], "hallway": [0, -1], "lounge": [0, -2], "vault": [1, 0], "hidden": [1, -1], "staff": [1, -2],
	"lift": [-1, -1], "landing": [0, -1], "room101": [1, -1], "mirror": [1, -2], "cellar": [0, -1], "cart": [2, -2],
	"painting": [2, 0], "clearing": [0, 0], "path": [0, -1], "pond": [1, -1], "frame": [0, 1]}
## Zones group rooms. Only a zone that sets floors gets the floor list; the
## Thornwood, through the painting in the vault, has none.
const ZONES := {
	"hotel": {"name": "Hotel Bellweather", "floors": [["1", "FIRST FLOOR"], ["G", "GROUND FLOOR"], ["B", "BASEMENT"]]},
	"thornwood": {"name": "THE THORNWOOD"},
}
const ROOM_ZONE := {"clearing": "thornwood", "path": "thornwood", "pond": "thornwood", "frame": "thornwood"}
## Floors top to bottom: [id, name]. Rooms not listed in ROOM_FLOOR are on G;
## the lift is on whichever floor it has stopped at.
const FLOORS := [["1", "FIRST FLOOR"], ["G", "GROUND FLOOR"], ["B", "BASEMENT"]]
const ROOM_FLOOR := {"landing": "1", "room101": "1", "mirror": "1", "cellar": "B",
	"clearing": "W", "path": "W", "pond": "W", "frame": "W"}
## Where the lift's doors open on each floor.
const LIFT_STOPS := {"1": "landing", "G": "hallway", "B": "cellar"}
const LIFT_SECONDS := 3.0
const USABLE := ["reception bell", "brass key"]

const SHEETS := [
	{"type": "styles", "version": 1, "rules": {
		"chime.near": {"color": "#f0c95e", "effect": "pulse", "intensity": 0.4, "bold": true},
		"chime.distant": {"color": "#6e6655", "italic": true, "effect": "faint"},
		"speech": {"color": "#8fd0c0"},
		"vault-whisper": {"color": "#b8a6e0", "italic": true, "effect": "tremble", "intensity": 0.2},
	}},
	{"type": "styles", "version": 1, "rules": {
		"base": {"color": "#7fe39a"},
		"room": {"color": "#9ff0b2"},
		"room.title": {"color": "#d2ffd9", "bold": true, "underline": true},
		"exit": {"color": "#c2ffcd", "underline": true},
		"scenery": {"color": "#4fae69", "italic": true},
		"observe": {"color": "#79d690"},
		"speech": {"color": "#b8f5c6"},
		"speech.words": {"color": "#e6ffe9"},
		"chime.near": {"color": "#eaffed", "bold": true, "effect": "pulse"},
		"chime.distant": {"color": "#3d7d4f", "italic": true, "effect": "faint"},
		"result": {"color": "#7fe39a"},
		"help": {"color": "#9ff0b2"},
		"error": {"color": "#ffd27a"},
		"npc": {"color": "#bff7cb"},
		"echo": {"color": "#5fbf78"},
		"system": {"color": "#3f8f55"},
		"prompt": {"color": "#d2ffd9", "bold": true},
		"verb": {"color": "#d2ffd9", "bold": true},
		"verb.social": {"color": "#eaffed", "bold": true, "underline": true},
		"name.player": {"color": "#eaffed", "bold": true},
		"name.npc": {"color": "#eaffed", "italic": true},
		"item": {"color": "#c2ffcd"},
		"event": {"color": "#ffffff", "bold": true, "effect": "tremble", "intensity": 0.5},
		"vault-whisper": {"color": "#a8ffbf", "italic": true, "effect": "tremble", "intensity": 0.2},
	}},
]

const ROOMS := {
	"foyer": {
		"name": "Foyer",
		"text": "A grandfather clock stands beside a worn reception desk. A brass bell waits within reach. The clerk watches the door.",
		"exits": {"north": "hallway", "east": "vault"},
		"items": {
			"reception bell": "The brass is polished around a single fingerprint.",
			"grandfather clock": "Its pendulum swings a fraction too slowly. The face reads a quarter to three.",
			"reception desk": "Scored with initials. A guest book lies open to a page dated tomorrow.",
			"guest book": "The last entry is in your handwriting. You don't remember writing it.",
		},
		"npc": "clerk",
		"scenery": [
			"The grandfather clock ticks, unhurried.",
			"A draught stirs the pages of the guest book.",
			"Somewhere upstairs, a door closes softly.",
		],
	},
	"hallway": {
		"name": "Hallway",
		"text": "Faded wallpaper runs between numbered doors. One stretch of wall is strangely bare.",
		"exits": {"south": "foyer", "north": "lounge", "west": "lift"},
		"items": {
			"wallpaper": "Roses, repeating. In one panel a rose has been drawn in by hand.",
			"bare wall": "Paler than the rest, as if something hung here for years.",
		},
		"scenery": [
			"The carpet muffles every step.",
			"A light flickers above room 6.",
		],
	},
	"lounge": {
		"name": "Lounge",
		"text": "Cold tea sits beside a fireplace. Rain taps the windows.",
		"exits": {"south": "hallway", "east": "staff"},
		"items": {
			"cold tea": "Two cups. One has lipstick on the rim.",
			"fireplace": "Ash, still faintly warm.",
			"brass key": "A small key with a tag that reads STAFF.",
		},
		"scenery": ["Rain taps the windows.", "The fire settles with a sigh."],
	},
	"staff": {
		"name": "Staff room",
		"text": "Coats on hooks, a kettle, a rota with your name crossed out.",
		"exits": {"west": "lounge"},
		"items": {"rota": "Every shift this week is yours. Every one is crossed out."},
		"scenery": ["The kettle ticks as it cools."],
	},
	"lift": {
		"name": "Lift",
		"text": "A brass cage with three buttons: 1, G and B.",
		"exits": {},
		"items": {"buttons": "1, G and B. The B is worn smooth."},
		"scenery": ["The cable creaks somewhere above."],
	},
	"landing": {
		"name": "First-floor landing",
		"text": "A narrow landing. The carpet is newer up here.",
		"exits": {"west": "lift", "east": "room101"},
		"items": {},
		"scenery": ["A radiator knocks twice."],
	},
	"room101": {
		"name": "Room 101",
		"text": "Your room, made up for someone else. A tall mirror faces the bed.",
		"exits": {"west": "landing", "north": "mirror"},
		"items": {"tall mirror": "Your reflection is standing in the lounge."},
		"scenery": ["The mirror fogs, then clears."],
	},
	"mirror": {
		"name": "The mirror",
		"text": "Glass, cold as water.",
		"exits": {"south": "room101"},
		"items": {},
		"scenery": [],
	},
	"painting": {
		"name": "The painting",
		"text": "A forest in oils, the varnish still tacky.",
		"exits": {"west": "vault"}, "items": {}, "scenery": [],
	},
	"clearing": {
		"name": "Clearing",
		"text": "Ferns to the knee. Behind you hangs an empty gilt frame.",
		"exits": {"north": "path", "south": "frame"}, "items": {},
		"scenery": ["Something moves in the bracken.", "Birdsong, then none."],
	},
	"path": {
		"name": "Deer path",
		"text": "A path pressed flat by something heavier than deer.",
		"exits": {"south": "clearing", "east": "pond"}, "items": {},
		"scenery": ["A twig snaps somewhere ahead."],
	},
	"pond": {
		"name": "Pond",
		"text": "Black water. Your reflection is a moment late.",
		"exits": {"west": "path"}, "items": {},
		"scenery": ["The pond ripples with no wind."],
	},
	"frame": {
		"name": "Gilt frame",
		"text": "Through it, the vault.",
		"exits": {"north": "clearing"}, "items": {}, "scenery": [],
	},
	"cellar": {
		"name": "Cellar",
		"text": "Barrels, and a smell of wet stone.",
		"exits": {"west": "lift"},
		"items": {},
		"scenery": ["Water drips."],
	},
	"cart": {
		"name": "Service cart",
		"text": "A brass luggage cart with a little bell on the handle.",
		"exits": {},
		"items": {},
		"scenery": [],
	},
	"hidden": {
		"name": "Unnumbered room",
		"text": "A chair faces the wall. Someone has left the light on for you.",
		"exits": {"west": "hallway", "east": "corr1"},
		"items": {"chair": "Still warm."},
		"scenery": ["The light hums.", "The chair creaks, though no one is in it."],
	},
	"vault": {
		"name": "Vault",
		"text": "The heavy vault door shuts out every voice from reception.",
		"exits": {"west": "foyer", "east": "painting"},
		"items": {"deposit boxes": "Numbered one to forty. Box 13 is warm to the touch."},
		"scenery": ["The air is very still.", "Something in box 13 shifts."],
	},
}

const CLERK := [
	"Welcome back. Your room is the same as always.",
	"The bell? Ring it if you like. Someone usually answers.",
	"I wouldn't go into the vault after the clock strikes.",
	"Checkout is whenever you find the door.",
]

const MAYA_LINES := [
	"Did anyone else hear that clock?",
	"The wallpaper in the hallway changes when you're not looking.",
	"Over here. I think I found something.",
	"Don't ring that bell again.",
]


func _init() -> void:
	_rng.seed = 7


func start() -> void:
	_see_maya()
	_emit(SHEETS[0])
	_emit({"stream": "command", "kind": "system",
		"text": "Connected to the fake server. Type help for commands."})
	_emit(_arrive_msg())
	_send_vocab()
	_emit(map_msg())
	_emit(room_info_msg())


func send_intent(id: int, text: String) -> void:
	var out := _handle(text.strip_edges())
	for m in out:
		if not m.has("type") and m.get("stream", "command") == "command":
			m.re = id
		_schedule(m)


func tick(delta: float) -> void:
	_now += delta
	while not _queue.is_empty() and _queue[0].at <= _now:
		var item: Dictionary = _queue.pop_front()
		message_received.emit(item.msg)
	if lift_to != "" and _now >= lift_arrives:
		lift_at = lift_to
		lift_to = ""
		_emit({"stream": "world", "kind": "event", "text": "The lift settles. The doors fold open." if room == "lift" else "A chime. The lift doors fold open."})
		_emit(map_msg())
		_emit(room_info_msg())
	if not ambient:
		return
	if _now >= _next_scenery:
		_next_scenery = _now + _rng.randf_range(14.0, 22.0)
		var lines: Array = _def(room).scenery
		_emit({"stream": "world", "kind": "scenery", "text": lines[_rng.randi() % lines.size()]})
	if _now >= _next_chime:
		_next_chime = _now + _rng.randf_range(35.0, 50.0)
		_chime()
	if _now >= _next_maya:
		_next_maya = _now + _rng.randf_range(12.0, 20.0)
		_maya()


func _process(delta: float) -> void:
	tick(delta)


func _schedule(m: Dictionary) -> void:
	if latency_ms <= 0:
		_emit(m)
		return
	# Replies jitter, but never overtake an earlier reply: a real socket
	# delivers in order.
	var at := _now + (latency_ms + _rng.randi_range(0, latency_ms)) / 1000.0
	if not _queue.is_empty():
		at = maxf(at, _queue[-1].at)
	_queue.append({"at": at, "msg": m})


## Unprompted messages share the one ordered connection: they wait behind
## any reply still in flight, so they never land before older news.
func _emit(m: Dictionary) -> void:
	if _queue.is_empty():
		message_received.emit(m)
	else:
		_queue.append({"at": _queue[-1].at, "msg": m})


func _handle(text: String) -> Array:
	var words := text.split(" ", false)
	if words.is_empty():
		return []
	var verb := words[0].to_lower()
	var rest := " ".join(words.slice(1))
	var dirs := {"n": "north", "s": "south", "e": "east", "w": "west"}
	if dirs.has(verb):
		verb = dirs[verb]
	if verb == "go" and rest != "":
		verb = dirs.get(rest.to_lower(), rest.to_lower())
		rest = ""
	match verb:
		"look", "l":
			var m := _room_msg()
			m.stream = "command"
			return [m]
		"north", "south", "east", "west":
			return _move(verb)
		"examine", "x", "look at":
			return [_examine(rest)]
		"open":
			return [_result("You try the %s. It doesn't open." % rest if rest != "" else "Open what?")]
		"take", "get":
			if rest.to_lower() == "brass key" and room == "lounge":
				return [_result_runs([{"text": "You pocket the "}, {"text": "brass key", "style": "item"}, {"text": "."}])]
			return [_result("You can't take that.")]
		"use", "ring":
			return _use(rest)
		"press":
			return _press(rest)
		"call", "summon":
			return _call(rest)
		"say":
			if rest == "":
				return [_error("Say what?")]
			return [{"stream": "command", "kind": "speech", "runs": [
				{"text": "You say, "}, {"text": "\"%s\"" % rest, "style": "speech.words"}]}]
		"shout":
			if rest == "":
				return [_error("Shout what?")]
			return [{"stream": "command", "kind": "speech", "runs": [
				{"text": "You shout, "}, {"text": "\"%s!\"" % rest.trim_suffix("!"), "style": "speech.words"}]}]
		"talk", "ask":
			return [_talk(rest)]
		"help":
			return [{"stream": "command", "kind": "help", "text":
				"Commands: look, examine <thing>, open <thing>, take <thing>, use <thing>,\n" +
				"north/south/east/west, talk <someone>, say <words>, shout <words>.\n" +
				"Fake server only: chime, restyle. Client settings: type /help."}]
		"chime":
			_chime()
			return [_result("You nudge the pendulum.")]
		"restyle":
			sheet_index = (sheet_index + 1) % SHEETS.size()
			return [SHEETS[sheet_index], {"stream": "command", "kind": "system",
				"text": "Style sheet %d of %d applied." % [sheet_index + 1, SHEETS.size()]}]
	return [_error("I don't know how to \"%s\". Type help for commands." % words[0])]


func _move(dir: String) -> Array:
	var exits: Dictionary = _exits()
	if not exits.has(dir):
		return [_error("You can't go %s from here." % dir)]
	if exits[dir] == "staff" and not staff_unlocked:
		return [_error("The staff door is locked.")]
	if exits[dir] == "lift" and _lift_away():
		return [_error("The lift doors are shut. It's on another floor. Try: call lift")]
	if _maya_room == room:
		_maya_seen_at = _now  # last sighting is when you walk away
	room = exits[dir]
	if room == "mirror":
		# A portal is a vehicle with one stop and no travel time.
		_visited["mirror"] = true
		room = "lounge"
	elif room == "painting" or room == "frame":
		_visited[room] = true
		room = "clearing" if room == "painting" else "vault"
	_visited[room] = true
	_marks.erase(room)  # you went to look
	_see_maya()
	var out: Array = [_result("You head %s." % dir), _arrive_msg(), map_msg(), room_info_msg()]
	if room == "vault":
		out.append({"stream": "world", "kind": "scenery", "style": "vault-whisper",
			"text": "Something whispers your room number."})
	out.append(_vocab_msg())
	return out


## Floor buttons: the lift moves for a few seconds, the map dims, and the
## doors open on the new floor.
func _press(what: String) -> Array:
	if room != "lift":
		return [_error("There's nothing to press here.")]
	var want := what.to_upper().trim_prefix("BUTTON ").strip_edges()
	want = {"GROUND": "G", "FIRST": "1", "BASEMENT": "B"}.get(want, want)
	if not LIFT_STOPS.has(want):
		return [_error("The buttons are 1, G and B.")]
	if lift_to != "":
		return [_result("The lift is already moving.")]
	if want == lift_at:
		return [_result("The doors open and close again.")]
	lift_to = want
	lift_arrives = _now + LIFT_SECONDS
	var up := _floor_index(want) < _floor_index(lift_at)
	return [_result("The doors fold shut. The lift hums %s." % ("upward" if up else "downward")), map_msg(), room_info_msg()]


## The call button: the lift comes to your floor after the same few seconds a
## ride takes; its door shows locked on the map until it arrives.
func _call(what: String) -> Array:
	var stop := ""
	for f in LIFT_STOPS:
		if LIFT_STOPS[f] == room:
			stop = f
	if stop == "" or not (what == "" or what.to_lower() in ["lift", "elevator", "the lift"]):
		return [_error("There's nothing to call here.")]
	if lift_to == stop:
		return [_result("The button is already lit.")]
	if not _lift_away():
		return [_result("The lift is already here, doors open.")]
	if lift_to != "":
		return [_result("The lift is busy. The button stays dark.")]
	lift_to = stop
	lift_arrives = _now + LIFT_SECONDS
	return [_result("You press the call button. Somewhere above or below, cables hum.")]


## True when the lift isn't standing open on your floor.
func _lift_away() -> bool:
	return room != "lift" and (lift_to != "" or lift_at != _floor_of(room))


func _floor_index(id: String) -> int:
	for i in FLOORS.size():
		if FLOORS[i][0] == id:
			return i
	return -1


func _floor_of(id: String) -> String:
	if id == "lift":
		return lift_at
	return ROOM_FLOOR.get(id, "G")


func _exits(id: String = "") -> Dictionary:
	if id == "":
		id = room
	var exits: Dictionary = _def(id).exits.duplicate()
	if id == "lift" and lift_to == "":
		exits["east"] = LIFT_STOPS[lift_at]
	if id == "hallway" and door_revealed:
		exits["east"] = "hidden"
	return exits


## A room by id, including the corridor's numbered stretches.
func _def(id: String) -> Dictionary:
	if ROOMS.has(id):
		return ROOMS[id]
	var n := int(id.trim_prefix("corr"))
	var exits := {"west": "hidden" if n == 1 else "corr%d" % (n - 1)}
	if n < CORRIDOR:
		exits["east"] = "corr%d" % (n + 1)
	return {
		"name": "Corridor %d" % n,
		"text": "The corridor goes on. None of these doors have numbers, but you count them anyway.",
		"exits": exits,
		"items": {},
		"scenery": ["The carpet pattern repeats.", "A door you passed earlier clicks shut."],
	}


func _at(id: String) -> Array:
	if AT.has(id):
		return AT[id]
	return [1 + int(id.trim_prefix("corr")), -1]


## The floor as you know it: rooms you've been in, and their neighbours as
## remembered rooms. A revealed door you haven't used is a fading link.
func map_msg() -> Dictionary:
	var nodes := {}
	var edges := []
	var seen_edges := {}
	var here_floor := _floor_of(room)
	for id in _visited:
		if _floor_of(id) != here_floor:
			continue
		for dir in _exits(id):
			var to: String = _exits(id)[dir]
			if to == "lift" or id == "lift" or _floor_of(to) != here_floor:
				continue  # the lift's door is added below
			for k in [id, to]:
				if not nodes.has(k):
					var st := "visited" if _visited.has(k) else "remembered"
					if k == "foyer":
						st = "special"
					nodes[k] = {"at": _at(k), "state": st, "name": _def(k).name}
					if k == "vault" and _visited.has(k):
						nodes[k].fill = "#d9534f"  # a server-chosen fill: the vault is trouble
			var key := [id, to] if id < to else [to, id]
			if seen_edges.has(str(key)):
				continue
			seen_edges[str(key)] = true
			var e := [id, to]
			if id == "hallway" and to == "hidden" and not _visited.has("hidden"):
				e.append("fade")
			if "staff" in e and not staff_unlocked:
				e.append("locked")
			edges.append(e)
	for k in _marks:
		# A heard room shows up even before you know the way there.
		if not nodes.has(k):
			nodes[k] = {"at": _at(k), "state": "remembered", "name": _def(k).name}
		nodes[k].mark = _marks[k]
	# The lift shaft is on every floor; the portal and the parked cart are
	# vehicles too, each with its own mark.
	# Its door on this floor shows locked while the car is away.
	var away := _lift_away()
	if not ROOM_ZONE.has(room):
		nodes["lift"] = {"at": _at("lift"), "name": "Lift", "kind": "lift",
			"state": "remembered" if away or not _visited.has("lift") else "visited"}
		if away:
			nodes["lift"].away = true
		var stop: String = LIFT_STOPS.get(here_floor, "")
		if nodes.has(stop):
			edges.append([stop, "lift", "locked"] if away else [stop, "lift"])
	for k in ["painting", "frame"]:
		if nodes.has(k):
			nodes[k].kind = "portal"
	if here_floor == "1" and nodes.has("room101"):
		nodes["mirror"] = {"at": _at("mirror"), "state": "visited" if _visited.has("mirror") else "remembered", "name": "The mirror", "kind": "portal"}
	if here_floor == "G" and _visited.has("staff"):
		nodes["cart"] = {"at": _at("cart"), "state": "remembered", "name": "Service cart", "kind": "car"}
	# The zone you're in: floors only if the zone has them.
	var zone_id: String = ROOM_ZONE.get(room, "hotel")
	var zone := {"id": zone_id, "name": ZONES[zone_id].name}
	var label: String = ZONES[zone_id].name
	if ZONES[zone_id].has("floors"):
		var floors := []
		var seen_floors := {}
		for id in _visited:
			seen_floors[_floor_of(id)] = true
		for f in FLOORS:
			floors.append({"id": f[0], "name": f[1],
				"state": "here" if f[0] == here_floor else ("visited" if seen_floors.has(f[0]) else "known")})
		zone.floors = floors
		label = FLOORS[_floor_index(here_floor)][1]
	var moving := room == "lift" and lift_to != ""
	if moving:
		label = "LIFT · %s %s" % ["▲" if _floor_index(lift_to) < _floor_index(lift_at) else "▼", FLOORS[_floor_index(lift_to)][1]]
	return {"type": "map", "zone": zone, "floor": label, "moving": moving,
		"here": room, "nodes": nodes, "edges": edges}


func room_info_msg() -> Dictionary:
	var exits := []
	for dir in _exits():
		var to: String = _exits()[dir]
		var e := {"dir": dir}
		if _visited.has(to):
			e.to = _def(to).name
		exits.append(e)
	var people := []
	if room == "foyer":
		people.append({"name": "the clerk"})
	if _maya_room == room:
		people.append({"name": "Maya"})
	var things := []
	for k in _def(room).items:
		things.append({"name": k, "usable": USABLE.has(k)})
	things.sort_custom(func(a, b): return a.usable and not b.usable)
	var maya := {"name": "Maya", "online": true, "where": "not seen yet"}
	if _maya_seen_room != "":
		maya.where = _def(_maya_seen_room).name
		maya.seen_s = 0 if _maya_room == room else int(_now - _maya_seen_at)
	return {"type": "room", "name": _def(room).name, "exits": exits, "people": people, "things": things,
		"party": [{"name": "You", "self": true, "where": _def(room).name}, maya, {"name": "Sam", "online": false}]}


func _see_maya() -> void:
	if _maya_room == room:
		_maya_seen_room = room
		_maya_seen_at = _now


func _examine(what: String) -> Dictionary:
	if what == "":
		return _error("Examine what?")
	var items: Dictionary = _def(room).items
	for k in items:
		if str(k).to_lower() == what.to_lower() or str(k).to_lower().ends_with(" " + what.to_lower()):
			return _result_runs([{"text": str(k).capitalize(), "style": "item"}, {"text": ". " + items[k]}])
	if what.to_lower() == "maya" and _maya_room == room:
		return _result_runs([{"text": "Maya", "style": "name.player"}, {"text": " is soaked through and doesn't seem to mind."}])
	return _error("You see no %s here." % what)


func _use(what: String) -> Array:
	if room == "lounge" and what.to_lower() in ["key", "brass key"]:
		if staff_unlocked:
			return [_result("The staff door is already open.")]
		staff_unlocked = true
		return [_result("The brass key turns. The staff door unlocks."), map_msg(), room_info_msg()]
	if room == "foyer" and what.to_lower().contains("bell"):
		if door_revealed:
			return [_result("The bell makes an apologetic little ping.")]
		door_revealed = true
		_marks["hidden"] = true  # where the door was heard: the default red
		return [
			_result("You press the reception bell. Its note hangs in the air."),
			map_msg(), room_info_msg(),
			{"stream": "world", "kind": "event", "text": "Somewhere down the hallway, wood groans and a door settles into the wall."},
		]
	return [_result("Nothing happens.")]


func _talk(rest: String) -> Dictionary:
	if not rest.to_lower().begins_with("clerk") or room != "foyer":
		return _error("There's no one here by that name.")
	var line: String = CLERK[_rng.randi() % CLERK.size()]
	return {"stream": "command", "kind": "npc", "speaker": "The clerk", "runs": [
		{"text": "The clerk", "style": "name.npc"}, {"text": " says, "},
		{"text": "\"%s\"" % line, "style": "speech.words"}]}


func _chime() -> void:
	_chime_count += 1
	var near := room == "foyer"
	var text := "The grandfather clock strikes. The chime shakes the floorboards." if near \
		else "Far off, through the walls, a clock chimes."
	_emit({"stream": "world", "kind": "chime", "proximity": "near" if near else "distant", "text": text})
	if not near and not _marks.has("foyer"):
		_marks["foyer"] = "#b89cf5"  # the chime came from there, in the server's own color
		_emit(map_msg())


func _maya() -> void:
	_maya_line += 1
	if _maya_line % 3 == 0:
		var from := _maya_room
		if from == room:
			_maya_seen_at = _now  # last sighting is when she walks away
		_maya_room = "foyer" if _maya_room == "hallway" else "hallway"
		if from == room:
			_emit({"stream": "world", "kind": "observe", "actor": "Maya", "runs": [
				{"text": "Maya", "style": "name.player"}, {"text": " leaves, heading %s." % ("south" if from == "hallway" else "north")}]})
		elif _maya_room == room:
			_emit({"stream": "world", "kind": "observe", "actor": "Maya", "runs": [
				{"text": "Maya", "style": "name.player"}, {"text": " comes in, shaking rain from her coat."}]})
		_see_maya()
		_send_vocab()
		_emit(map_msg())
		_emit(room_info_msg())
		return
	if _maya_room != room:
		_emit({"stream": "world", "kind": "speech", "speaker": "Maya", "proximity": "distant", "runs": [
			{"text": "From another room, "}, {"text": "Maya", "style": "name.player"},
			{"text": " shouts, "}, {"text": "\"%s\"" % MAYA_LINES[_maya_line % MAYA_LINES.size()], "style": "speech.words"}]})
		return
	_emit({"stream": "world", "kind": "speech", "speaker": "Maya", "runs": [
		{"text": "Maya", "style": "name.player"}, {"text": " says, "},
		{"text": "\"%s\"" % MAYA_LINES[_maya_line % MAYA_LINES.size()], "style": "speech.words"}]})


## The world stream's own note of a room you walk into: its name, the first
## sentence of its description and who is here. Exits are in the room pane;
## `look` gives the full description in the command stream.
func _arrive_msg() -> Dictionary:
	var r: Dictionary = _def(room)
	var text: String = r.text
	var stop := text.find(". ")
	var runs: Array = [{"text": r.name, "style": "room.title"}, {"text": "\n" + (text.substr(0, stop + 1) if stop >= 0 else text)}]
	if _maya_room == room:
		runs.append_array([{"text": " "}, {"text": "Maya is here.", "style": "scenery"}])
	return {"stream": "world", "kind": "room", "runs": runs}


func _room_msg() -> Dictionary:
	var r: Dictionary = _def(room)
	var runs: Array = [{"text": r.name, "style": "room.title"}, {"text": "\n" + r.text}]
	if room == "hallway" and door_revealed:
		runs.append({"text": " An unnumbered door now stands in the east wall."})
	if _maya_room == room:
		runs.append_array([{"text": "\n"}, {"text": "Maya", "style": "name.player"}, {"text": " is here."}])
	runs.append({"text": "\nExits: "})
	var first := true
	for e in _exits():
		if not first:
			runs.append({"text": ", "})
		runs.append({"text": e, "style": "exit"})
		first = false
	runs.append({"text": "."})
	return {"stream": "world", "kind": "room", "runs": runs}


func _send_vocab() -> void:
	_emit(_vocab_msg())


func _vocab_msg() -> Dictionary:
	var targets := {}
	var r: Dictionary = _def(room)
	for e in _exits():
		targets[e] = "exit"
	for i in r.items:
		targets[i] = "item"
		# Short names work too: "bell" for "reception bell".
		targets[str(i).get_slice(" ", str(i).get_slice_count(" ") - 1)] = "item"
	if r.has("npc"):
		targets["clerk"] = "name.npc"
	if _maya_room == room:
		targets["Maya"] = "name.player"
	return {"type": "vocab", "verbs": {
		"look": "verb", "examine": "verb", "open": "verb", "take": "verb", "use": "verb",
		"go": "verb", "north": "verb", "south": "verb", "east": "verb", "west": "verb",
		"talk": "verb.social", "ask": "verb.social", "say": "verb.social", "shout": "verb.social",
		"help": "verb", "chime": "verb", "restyle": "verb"}, "targets": targets}


func _result(text: String) -> Dictionary:
	return {"stream": "command", "kind": "result", "text": text}


func _result_runs(runs: Array) -> Dictionary:
	return {"stream": "command", "kind": "result", "runs": runs}


func _error(text: String) -> Dictionary:
	return {"stream": "command", "kind": "error", "text": text}
