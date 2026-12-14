extends GutTest
## FakeServer's map and room snapshots under latency.

var fake: FakeServer
var got: Array


func before_each():
	fake = FakeServer.new()
	fake.ambient = false
	got = []
	fake.message_received.connect(func(m): got.append(m))
	autofree(fake)


func rooms() -> Array:
	return got.filter(func(m): return m.get("type") == "room").map(func(m): return m.name)


func test_replies_arrive_in_send_order():
	fake.latency_ms = 250
	fake.send_intent(1, "north")
	fake.tick(0.1)
	fake.send_intent(2, "south")
	for i in 20:
		fake.tick(0.05)
	assert_eq(rooms(), ["Hallway", "Foyer"])


func test_news_never_lands_before_an_older_reply():
	fake.latency_ms = 250
	fake._maya_room = "hallway"
	fake.send_intent(1, "north")
	fake._maya_line = 2
	fake._maya()  # she leaves before the reply lands
	for i in 20:
		fake.tick(0.05)
	var last: Dictionary = got.filter(func(m): return m.get("type") == "room")[-1]
	assert_eq(last.people, [], "Maya isn't listed after she left")


func test_maya_is_last_seen_when_you_walk_away():
	fake.latency_ms = 0
	fake._maya_room = "hallway"
	fake.send_intent(1, "north")
	fake.tick(120.0)
	fake.send_intent(2, "south")
	var maya: Dictionary = got.filter(func(m): return m.get("type") == "room")[-1].party[1]
	assert_eq(maya.where, "Hallway")
	assert_eq(maya.seen_s, 0)


func marks() -> Array:
	var m: Dictionary = got.filter(func(x): return x.get("type") == "map")[-1]
	return m.nodes.keys().filter(func(k): return m.nodes[k].get("mark", false))


func test_a_heard_door_marks_its_room_until_you_go_look():
	fake.latency_ms = 0
	fake.send_intent(1, "use bell")
	assert_eq(marks(), ["hidden"])
	fake.send_intent(2, "north")
	fake.send_intent(3, "east")
	assert_eq(marks(), [])


func test_a_distant_chime_marks_the_clock():
	fake.latency_ms = 0
	fake.send_intent(1, "north")
	fake._chime()
	assert_eq(marks(), ["foyer"])
	var m: Dictionary = got.filter(func(x): return x.get("type") == "map")[-1]
	assert_eq(m.nodes.foyer.mark, "#b89cf5", "the server picks the dot color")


func test_the_staff_door_is_locked_until_the_key():
	fake.latency_ms = 0
	for c in ["north", "north", "east"]:
		fake.send_intent(1, c)
	assert_eq(fake.room, "lounge")
	var m: Dictionary = got.filter(func(x): return x.get("type") == "map")[-1]
	assert_true(m.edges.any(func(e): return e.has("staff") and e.has("locked")))
	fake.send_intent(2, "use monkey")
	fake.send_intent(2, "east")
	assert_eq(fake.room, "lounge", "only the key opens it")
	fake.send_intent(2, "use brass key")
	fake.send_intent(3, "east")
	assert_eq(fake.room, "staff")
	m = got.filter(func(x): return x.get("type") == "map")[-1]
	assert_false(m.edges.any(func(e): return e.has("locked")))


func last_map() -> Dictionary:
	return got.filter(func(x): return x.get("type") == "map")[-1]


func test_stairs_and_the_mirror_switch_maps():
	fake.latency_ms = 0
	fake.send_intent(1, "north")
	var links: Array = last_map().nodes.hallway.links
	assert_eq(links, [{"kind": "up"}], "the stairs are a mark, not a room")
	assert_false(last_map().nodes.has("landing"), "the next floor isn't on this map")
	fake.send_intent(2, "up")
	assert_eq(last_map().map, "first")
	assert_eq(last_map().floor, "FIRST FLOOR")
	assert_eq(last_map().nodes.landing.links, [{"kind": "down", "seen": true}], "you came up these stairs")
	assert_false(last_map().nodes.has("hallway"))
	for c in ["down", "north", "go through the mirror"]:
		fake.send_intent(3, c)
	assert_eq(fake.room, "mirror_lounge")
	assert_eq(last_map().floor, "MIRROR WORLD")
	assert_eq(last_map().nodes.mirror_lounge.links, [{"kind": "portal"}])


func test_the_window_is_a_named_way_on_the_same_map():
	fake.latency_ms = 0
	for c in ["north", "north", "climb out the window"]:
		fake.send_intent(1, c)
	assert_eq(fake.room, "garden")
	var m := last_map()
	assert_eq(m.map, "ground")
	assert_true(m.edges.any(func(e): return e.has("garden") and e.has("named")))


func test_the_lift_rides_between_floors_and_is_locked_while_away():
	fake.latency_ms = 0
	for c in ["north", "west", "press 1"]:
		fake.send_intent(1, c)
	assert_true(last_map().moving, "the map dims while the lift moves")
	fake.tick(FakeServer.LIFT_SECONDS + 0.1)
	assert_false(last_map().moving)
	assert_eq(last_map().map, "first")
	for c in ["east", "down"]:
		fake.send_intent(2, c)
	assert_eq(last_map().nodes.lift.draw, "lift-away", "an empty shaft, not where the lift is")
	assert_true(last_map().edges.has(["hallway", "lift", "locked"]))
	fake.send_intent(3, "west")
	assert_eq(fake.room, "hallway", "the doors are shut")
	fake.send_intent(4, "call lift")
	fake.tick(FakeServer.LIFT_SECONDS + 0.1)
	assert_eq(last_map().nodes.lift.draw, "lift")
	assert_true(last_map().edges.has(["hallway", "lift"]))


func test_only_a_zone_with_floors_lists_them():
	fake.latency_ms = 0
	fake.send_intent(1, "north")
	var floors: Array = last_map().zone.floors
	assert_eq(floors.map(func(f): return f.id), ["1", "G", "B"])
	assert_eq(floors[1].state, "here")
	for c in ["north", "go through the mirror"]:
		fake.send_intent(2, c)
	assert_eq(last_map().zone.id, "mirror")
	assert_false(last_map().zone.has("floors"))


func test_the_car_is_one_room_with_no_exits_until_start():
	fake.in_car = true
	fake.latency_ms = 0
	fake.start()
	var map: Dictionary = got.filter(func(m): return m.get("type") == "map")[-1]
	assert_eq(map.nodes.keys(), ["car"])
	assert_eq(map.edges, [])
	assert_eq(got.filter(func(m): return m.get("type") == "room")[-1].exits, [])
	fake.send_intent(1, "north")
	fake.tick(0.1)
	assert_eq(got[-1].kind, "error")
	fake.send_intent(2, "start")
	fake.tick(0.1)
	assert_false(fake.in_car)
	assert_eq(rooms()[-1], "Foyer")
	assert_eq(got.filter(func(m): return m.get("type") == "map")[-1].here, "foyer")
