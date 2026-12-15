class_name FakeServer
extends MessageSource
## A local stand-in for the server, set in the hotel's foyer. It answers a
## handful of commands, sends a style sheet and vocabulary, and emits timed
## scenery, chimes and another player's actions. Drive time with tick().

## Reply delay, so pending echoes are visible. Zero delivers at once.
var latency_ms := 250
## Timed scenery, chimes and the other player. Off in most tests.
var ambient := true
## Start in the car, like the real server: a one-room map with no exits
## until you type start. Off in most tests, which begin in the foyer.
var in_car := false
var room := "foyer"
var door_revealed := false
## The staff room off the lounge stays locked until you use the brass key.
var staff_unlocked := false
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
## Stairs you've taken, either way, keyed by the pair of rooms.
var _climbed := {}
## Author icons in rooms. Off for now: the map mockups leave them out.
var author_icons := false
## The lift: the map it is on, and while moving, where it's going and when
## it gets there.
var lift_at := "ground"
var lift_to := ""
var lift_arrives := 0.0

## The unnumbered room opens onto a corridor this many rooms long, to show
## how the map copes with a floor far bigger than its pane.
const CORRIDOR := 1000
const AT := {"foyer": [0, 0], "hallway": [0, -1], "lounge": [0, -2], "vault": [1, 0], "hidden": [1, -1], "staff": [1, -2],
	"garden": [-2, -2], "landing": [0, -1], "room6": [1, -1], "mirror_lounge": [0, 0], "mirror_hall": [-1, 0], "cellar": [0, -1],
	"lift": [-1, -1], "cart": [2, -2]}
## Each map is a floor, the cellar or another world; rooms not listed are on the ground floor.
const MAPS := {"ground": "GROUND FLOOR", "first": "FIRST FLOOR", "cellar": "CELLAR", "mirror": "MIRROR WORLD"}
const MAP_OF := {"landing": "first", "room6": "first", "cellar": "cellar", "mirror_lounge": "mirror", "mirror_hall": "mirror"}
## Zones group maps. Only a zone that lists floors gets the floor list on the
## map; the mirror world has none. Floors top to bottom: [short label, map].
const ZONES := {
	"hotel": {"name": "Hotel Bellweather", "floors": [["1", "first"], ["G", "ground"], ["B", "cellar"]]},
	"mirror": {"name": "Mirror world"},
}
const ZONE_OF := {"mirror": "mirror"}
## The lift: one shaft in the same spot on every floor, and where its doors
## open on each.
const LIFT_STOPS := {"first": "landing", "ground": "hallway", "cellar": "cellar"}
const LIFT_SECONDS := 3.0
const COMPASS := ["north", "south", "east", "west"]
const PORTALS := ["through the mirror"]
## Author-picked map icons: a name from the default set or any symbol.
const ICON := {"garden": "tree", "room6": "bed", "cellar": "lantern", "mirror_hall": "rook", "staff": "⚗", "lounge": "fire"}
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
		"exits": {"south": "foyer", "north": "lounge", "up": "landing", "west": "lift"},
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
		"exits": {"south": "hallway", "east": "staff", "through the mirror": "mirror_lounge", "out the window": "garden"},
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
		"exits": {"west": "foyer", "down": "cellar"},
		"items": {"deposit boxes": "Numbered one to forty. Box 13 is warm to the touch."},
		"scenery": ["The air is very still.", "Something in box 13 shifts."],
	},
	"garden": {
		"name": "Garden",
		"text": "Wet gravel and a stone bench. The lounge window glows behind you.",
		"exits": {"in the window": "lounge"},
		"items": {"stone bench": "Someone has carved the hotel's floor plan into it. There's one room too many."},
		"scenery": ["Rain drips from the hedge."],
	},
	"landing": {
		"name": "Landing",
		"text": "The stairs creak up to a landing. A runner leads east to room 6.",
		"exits": {"down": "hallway", "east": "room6", "west": "lift"},
		"items": {},
		"scenery": ["The light above room 6 flickers."],
	},
	"room6": {
		"name": "Room 6",
		"text": "Your room. The bed is made. Your suitcase is already open.",
		"exits": {"west": "landing"},
		"items": {"suitcase": "Packed by someone who knows you well."},
		"scenery": ["The radiator knocks twice."],
	},
	"cellar": {
		"name": "Cellar",
		"text": "Under the vault hatch: racks of empty bottles and the smell of earth.",
		"exits": {"up": "vault", "west": "lift"},
		"items": {},
		"scenery": ["Something drips in the dark."],
	},
	"lift": {
		"name": "Lift",
		"text": "A brass cage with three buttons: 1, G and B.",
		"exits": {},
		"items": {"buttons": "1, G and B. Press one."},
		"scenery": ["The cables creak overhead."],
	},
	"mirror_lounge": {
		"name": "Reversed lounge",
		"text": "The lounge again, backwards. The fire is cold and the tea is hot.",
		"exits": {"through the mirror": "lounge", "west": "mirror_hall"},
		"items": {},
		"scenery": ["The rain falls upward past the windows."],
	},
	"mirror_hall": {
		"name": "Reversed hallway",
		"text": "Every door number reads backwards.",
		"exits": {"east": "mirror_lounge"},
		"items": {},
		"scenery": ["A clock somewhere ticks the wrong way."],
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
	# One world: the built-in demo, offered on the terminal screen.
	worlds = [{"id": "hotel", "name": "Hotel Bellweather (offline demo)"}]


## Icons this world defines that a client may not ship: a symbol, and an
## author-drawn SVG lantern.
const WORLD_ICONS := {"type": "icons", "icons": {
	"rook": "♜",
	"lantern": {"svg": "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'><path d='M6 1h4v2H6z M5 3h6l1 2v8l-1 2H5l-1-2V5z' fill='#fff'/><path d='M7 6h2v5H7z' fill='#000'/></svg>"},
}}


func start() -> void:
	_see_maya()
	_emit(SHEETS[0])
	_emit(WORLD_ICONS)
	if in_car:
		_emit({"stream": "command", "kind": "system",
			"text": "Connected to the fake server. You're in the car; type start to arrive."})
		for m in _car_msgs():
			_emit(m)
		return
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
	if not ambient or in_car:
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
	var dirs := {"n": "north", "s": "south", "e": "east", "w": "west", "u": "up", "d": "down"}
	if dirs.has(verb):
		verb = dirs[verb]
	if verb == "go" and rest != "":
		verb = dirs.get(rest.to_lower(), rest.to_lower())
		rest = ""
	if in_car:
		return _in_car(verb, rest)
	match verb:
		"look", "l":
			var m := _room_msg()
			m.stream = "command"
			return [m]
		"north", "south", "east", "west", "up", "down":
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
			return [{"stream": "command", "kind": "help", "runs": NetServer.help_block(
				"Look around\n" +
				"  look            Describe the room, or look at something (also: examine)\n" +
				"\nMove\n" +
				"  north, south    Take an exit (also east, west, up, down)\n" +
				"\nThings\n" +
				"  take <thing>    Pick something up\n" +
				"  open <thing>    Open a door, box or the like\n" +
				"  use <thing>     Use something you carry or can reach\n" +
				"\nPeople\n" +
				"  talk <someone>  Start talking to someone\n" +
				"  say <words>     Speak to whoever can hear you\n" +
				"  shout <words>   Speak loudly enough to carry further\n" +
				"\nFake server only: chime, restyle. Client settings: type /help.")}]
		"chime":
			_chime()
			return [_result("You nudge the pendulum.")]
		"restyle":
			sheet_index = (sheet_index + 1) % SHEETS.size()
			return [SHEETS[sheet_index], {"stream": "command", "kind": "system",
				"text": "Style sheet %d of %d applied." % [sheet_index + 1, SHEETS.size()]}]
	var named := _named_exit(text)
	if named != "":
		return _move(named)
	return [_error("I don't know how to \"%s\". Type help for commands." % words[0])]


## A named exit from the words typed: "go through the mirror", "climb out
## the window", or just "mirror".
func _named_exit(text: String) -> String:
	var t := text.to_lower().strip_edges()
	for verb in ["go ", "climb ", "step ", "enter "]:
		t = t.trim_prefix(verb)
	for key in _exits():
		if key in COMPASS or key in ["up", "down"]:
			continue
		if t == key or str(key).get_slice(" ", str(key).get_slice_count(" ") - 1) == t.get_slice(" ", t.get_slice_count(" ") - 1):
			return key
	return ""


func map_of(id: String) -> String:
	if id == "lift":
		return lift_at
	return MAP_OF.get(id, "ground")


## How an exit reads on the map: a compass doorway, up, down, a portal or a named way.
static func exit_kind(key: String) -> String:
	if key in COMPASS:
		return "compass"
	if key in ["up", "down"]:
		return key
	return "portal" if key in PORTALS else "named"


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
	if exit_kind(dir) in ["up", "down"]:
		_climbed[_way(room, exits[dir])] = true
	room = exits[dir]
	_visited[room] = true
	_marks.erase(room)  # you went to look
	_see_maya()
	var went := ("You head %s." % dir) if dir in COMPASS else ("You go %s." % dir)
	var out: Array = [_result(went), _arrive_msg(), map_msg(), room_info_msg()]
	if room == "vault":
		out.append({"stream": "world", "kind": "scenery", "style": "vault-whisper",
			"text": "Something whispers your room number."})
	out.append(_vocab_msg())
	return out


func _exits(id: String = "") -> Dictionary:
	if id == "":
		id = room
	var exits: Dictionary = _def(id).exits.duplicate()
	if id == "lift" and lift_to == "":
		exits["east"] = LIFT_STOPS[lift_at]
	if id == "hallway" and door_revealed:
		exits["east"] = "hidden"
	return exits


## Floor buttons: the lift moves for a few seconds, the map dims, and the
## doors open on the new floor.
func _press(what: String) -> Array:
	if room != "lift":
		return [_error("There's nothing to press here.")]
	var want := what.to_upper().trim_prefix("BUTTON ").strip_edges()
	want = {"GROUND": "G", "FIRST": "1", "BASEMENT": "B", "CELLAR": "B"}.get(want, want)
	var to := ""
	for f in ZONES.hotel.floors:
		if f[0] == want:
			to = f[1]
	if to == "":
		return [_error("The buttons are 1, G and B.")]
	if lift_to != "":
		return [_result("The lift is already moving.")]
	if to == lift_at:
		return [_result("The doors open and close again.")]
	lift_to = to
	lift_arrives = _now + LIFT_SECONDS
	var up := _floor_index(to) < _floor_index(lift_at)
	return [_result("The doors fold shut. The lift hums %s." % ("upward" if up else "downward")), map_msg(), room_info_msg()]


## The call button: the lift comes to your floor after the same few seconds a
## ride takes. Its door shows locked on the map until it arrives.
func _call(what: String) -> Array:
	var stop := ""
	for m in LIFT_STOPS:
		if LIFT_STOPS[m] == room:
			stop = m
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
	return room != "lift" and (lift_to != "" or lift_at != map_of(room))


func _floor_index(map: String) -> int:
	var floors: Array = ZONES.hotel.floors
	for i in floors.size():
		if floors[i][1] == map:
			return i
	return -1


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


## The map you're on as you know it: rooms you've been in, and their
## neighbours as remembered rooms. A revealed door you haven't used is a
## fading link. Ways off this map (stairs, the mirror) are marks on their room.
func map_msg() -> Dictionary:
	var here_map := map_of(room)
	var nodes := {}
	var edges := []
	var seen_edges := {}
	for id in _visited:
		if map_of(id) != here_map:
			continue
		for dir in _exits(id):
			var to: String = _exits(id)[dir]
			if to == "lift" or id == "lift":
				continue  # the lift's door is added below
			if map_of(to) != here_map:
				if not nodes.has(id):
					nodes[id] = _node(id)
				if not nodes[id].has("links"):
					nodes[id].links = []
				var link := {"kind": exit_kind(dir)}
				if exit_kind(dir) in ["up", "down"] and _climbed.has(_way(id, to)):
					link.seen = true  # you've taken these stairs: show where they go
				if author_icons and id == "vault" and dir == "down":
					link.icon = "ladder"  # the author's pick: a ladder down the hatch
				nodes[id].links.append(link)
				continue
			for k in [id, to]:
				if not nodes.has(k):
					nodes[k] = _node(k)
			var key := [id, to] if id < to else [to, id]
			if seen_edges.has(str(key)):
				continue
			seen_edges[str(key)] = true
			var e := [id, to]
			if id == "hallway" and to == "hidden" and not _visited.has("hidden"):
				e.append("fade")
			if "staff" in e and not staff_unlocked:
				e.append("locked")
			if exit_kind(dir) == "named":
				e.append("named")
			edges.append(e)
	for k in _marks:
		if map_of(k) != here_map:
			continue
		# A heard room shows up even before you know the way there.
		if not nodes.has(k):
			nodes[k] = {"at": _at(k), "state": "remembered", "name": _def(k).name}
		nodes[k].mark = _marks[k]
	var zone_id: String = ZONE_OF.get(here_map, "hotel")
	var zone := {"id": zone_id, "name": ZONES[zone_id].name}
	if zone_id == "hotel":
		# The lift shaft is in the same spot on every floor. While the car is
		# elsewhere the shaft is empty and its door locked; where it is isn't said.
		var away := _lift_away()
		nodes["lift"] = {"at": _at("lift"), "name": "Lift", "draw": "lift-away" if away else "lift",
			"state": "remembered" if away or not _visited.has("lift") else "visited"}
		var stop: String = LIFT_STOPS[here_map]
		if nodes.has(stop):
			edges.append([stop, "lift", "locked"] if away else [stop, "lift"])
		if here_map == "ground" and _visited.has("staff"):
			# A parked car: a vehicle you can take to places you pick.
			nodes["cart"] = {"at": _at("cart"), "state": "remembered", "name": "Service cart", "draw": "cart"}
		var seen := {}
		for id in _visited:
			seen[map_of(id)] = true
		var floors := []
		for f in ZONES.hotel.floors:
			floors.append({"id": f[0], "map": f[1], "name": MAPS[f[1]],
				"state": "here" if f[1] == here_map else ("visited" if seen.has(f[1]) else "known")})
		zone.floors = floors
	var label: String = MAPS[here_map]
	var moving := room == "lift" and lift_to != ""
	if moving:
		label = "LIFT · %s %s" % ["▲" if _floor_index(lift_to) < _floor_index(lift_at) else "▼", MAPS[lift_to]]
	return {"type": "map", "map": here_map, "zone": zone, "floor": label, "moving": moving,
		"here": room, "nodes": nodes, "edges": edges}


static func _way(a: String, b: String) -> String:
	return a + "|" + b if a < b else b + "|" + a


func _node(k: String) -> Dictionary:
	var st := "visited" if _visited.has(k) else "remembered"
	if k == "foyer":
		st = "special"
	var n := {"at": _at(k), "state": st, "name": _def(k).name}
	if not author_icons:
		pass
	elif ICON.has(k) and _visited.has(k):
		n.icon = ICON[k]
	if author_icons and k == "mirror_hall":
		n.icon_color = "#b89cf5"
	if author_icons and k == "vault" and _visited.has(k):
		n.icon = ["key"]  # a list: the key beside the hatch mark
	if k == "vault" and _visited.has(k):
		n.fill = "#d9534f"  # a server-chosen fill: the vault is trouble
	return n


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
		"go": "verb", "north": "verb", "south": "verb", "east": "verb", "west": "verb", "up": "verb", "down": "verb",
		"talk": "verb.social", "ask": "verb.social", "say": "verb.social", "shout": "verb.social",
		"help": "verb", "chime": "verb", "restyle": "verb"}, "targets": targets}


func _result(text: String) -> Dictionary:
	return {"stream": "command", "kind": "result", "text": text}


func _result_runs(runs: Array) -> Dictionary:
	return {"stream": "command", "kind": "result", "runs": runs}


func _error(text: String) -> Dictionary:
	return {"stream": "command", "kind": "error", "text": text}


const CAR_TEXT := "Rain beads on the glass. The radio hisses between stations, and the hotel's sign glows somewhere ahead."
const CAR_THINGS := ["radio", "glove compartment", "sun visor"]


## Before the game starts: the car, a room with no way out.
func _in_car(verb: String, rest: String) -> Array:
	match verb:
		"start":
			in_car = false
			var out: Array = [_result("You take the last exit."),
				{"stream": "world", "kind": "scenery", "text": "Headlights sweep across the hotel's wet steps."},
				_arrive_msg(), map_msg(), room_info_msg(), _vocab_msg()]
			return out
		"look", "l":
			return [{"stream": "command", "kind": "room", "runs": [
				{"text": "The car", "style": "room.title"}, {"text": "\n" + CAR_TEXT + "\nExits: none."}]}]
		"help":
			return [{"stream": "command", "kind": "help", "text":
				"In the car: look, say <words>, start (sets off for the hotel)."}]
		"say":
			if rest != "":
				return [{"stream": "command", "kind": "speech", "runs": [
					{"text": "You say, "}, {"text": "\"%s\"" % rest, "style": "speech.words"}]}]
		"restyle":
			sheet_index = (sheet_index + 1) % SHEETS.size()
			return [SHEETS[sheet_index]]
		"north", "south", "east", "west", "up", "down":
			return [_error("The car is still moving. Type start to arrive.")]
	return [_error("You're still in the car. Type start to arrive at the hotel.")]


## The car's room note, one-room map, room pane and words.
func _car_msgs() -> Array:
	var things := CAR_THINGS.map(func(t): return {"name": t})
	var targets := {}
	for t in CAR_THINGS:
		targets[t] = "item"
	return [
		{"stream": "world", "kind": "room", "runs": [{"text": "The car", "style": "room.title"},
			{"text": "\nRain beads on the glass."}]},
		{"type": "map", "map": "car", "here": "car",
			"nodes": {"car": {"at": [0, 0], "state": "visited", "name": "The car"}}, "edges": []},
		{"type": "room", "name": "The car", "exits": [], "people": [], "things": things,
			"party": [{"name": "You", "self": true, "where": "The car"}, {"name": "Maya", "online": true, "where": "The car"}]},
		{"type": "vocab", "verbs": {"look": "verb", "help": "verb", "start": "verb", "say": "verb.social"}, "targets": targets},
	]
