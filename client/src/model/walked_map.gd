class_name WalkedMap
extends RefCounted
## A map the client draws from where you've walked, for servers that don't
## send their own {type: "map"} yet. Each room you enter is placed one step
## from the room you came from, in the direction you went. Exits you haven't
## taken show as grey rooms you only know of.

const STEP := {
	"north": Vector2i(0, -1), "south": Vector2i(0, 1),
	"east": Vector2i(1, 0), "west": Vector2i(-1, 0),
}
const UNKNOWN := "?"

## Room id -> Vector2i grid position.
var at := {}
var names := {}
## "a|b" -> [a, b], for each way you've walked between two rooms.
var edges := {}


func clear() -> void:
	at.clear()
	names.clear()
	edges.clear()


## Records that you're in `room`, having come from `from` by going `dir`
## ("" when you arrived some other way, such as on starting).
func visit(room: String, room_name: String, from: String = "", dir: String = "") -> void:
	names[room] = room_name
	if not at.has(room):
		at[room] = _place(from, dir)
	if from != "" and from != room and at.has(from) and STEP.has(dir):
		edges[_key(from, room)] = [from, room]


func _place(from: String, dir: String) -> Vector2i:
	if at.is_empty():
		return Vector2i.ZERO
	var taken := at.values()
	if at.has(from) and STEP.has(dir):
		var p: Vector2i = at[from] + STEP[dir]
		# The world isn't always a grid; slide along until there's space.
		while taken.has(p):
			p += STEP[dir]
		return p
	# No way to tell where it is: start a new patch to the right.
	var right := 0
	for p in taken:
		right = maxi(right, p.x)
	return Vector2i(right + 2, 0)


## A {type: "map"} message centred on `here`. `exits` are the directions out
## of it; ones you haven't taken show as rooms you know of.
func to_message(here: String, exits: Array) -> Dictionary:
	var nodes := {}
	for id in at:
		nodes[id] = {"at": [at[id].x, at[id].y], "state": "visited", "name": names.get(id, "")}
	var out := edges.values()
	if at.has(here):
		for dir in exits:
			if not STEP.has(dir):
				continue
			var p: Vector2i = at[here] + STEP[dir]
			var neighbour := ""
			for id in at:
				if at[id] == p:
					neighbour = id
			if neighbour != "" and edges.has(_key(here, neighbour)):
				continue  # already walked
			if neighbour != "":
				# A room you know sits there, but you haven't walked this way:
				# show the doorway on this side only.
				out.append([here, neighbour, "fade"])
				continue
			var id := "%s%s:%s" % [UNKNOWN, here, dir]
			nodes[id] = {"at": [p.x, p.y], "state": "remembered", "name": ""}
			out.append([here, id, "fade"])
	return {"type": "map", "map": "walked", "here": here, "nodes": nodes, "edges": out}


static func _key(a: String, b: String) -> String:
	return a + "|" + b if a < b else b + "|" + a
