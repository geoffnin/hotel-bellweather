extends GutTest
## NetServer's translation between the wire protocol and client messages,
## without a socket.


class Wire extends NetServer:
	var sent: Array = []
	func _send(text: String) -> void:
		sent.append(JSON.parse_string(text))


var net: Wire
var got: Array


func before_each():
	net = autofree(Wire.new("wss://play.example.com/ws", "Geoff"))
	got = []
	net.message_received.connect(func(m): got.append(m))


func _reply(op_index: int, data: Variant, ok := true) -> void:
	var r := {"type": "result", "id": net.sent[op_index].id}
	if ok:
		r.ok = true
		r.data = data
	else:
		r.error = data
	net.receive_text(JSON.stringify(r))


func _login() -> void:
	net._on_open()
	_reply(0, {"version": 1, "playerId": "p1", "name": "Geoff", "token": "ab".repeat(32), "game": null})


func _game(room: String, desc: String, players := []) -> Dictionary:
	var me := {"id": "p1", "name": "Geoff", "connected": true, "room": room}
	return {"version": 1, "playerId": "p1", "name": "Geoff", "game": {
		"code": "AB12CD34", "phase": "playing", "host": "p1", "self": me,
		"players": [me] + players, "room": {"id": room, "description": desc},
		"items": [{"id": "bell", "name": "reception bell"}], "inventory": []}}


func test_logs_in_with_name_and_version():
	net._on_open()
	assert_eq(net.sent[0].op, "login")
	assert_eq(net.sent[0].name, "Geoff")
	assert_eq(int(net.sent[0].version), 1)
	_reply(0, {"name": "Geoff", "token": "ab".repeat(32), "game": null})
	assert_eq(net.status(), "PLAY.EXAMPLE.COM · Geoff")


func test_start_game_creates_once_logged_in():
	var n: Wire = autofree(Wire.new("wss://play.example.com/ws", "Geoff", "", true))
	n._on_open()
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[0].id, "ok": true,
		"data": {"name": "Geoff", "token": "ab".repeat(32), "game": null}}))
	assert_eq(n.sent.size(), 2)
	assert_eq(n.sent[1].op, "create")


const WORLDS := [{"id": "hotel", "name": "Hotel Bellweather"}, {"id": "kings-road", "name": "The King's Road"}]


func test_start_game_asks_which_world_when_there_are_several():
	var n: Wire = autofree(Wire.new("wss://play.example.com/ws", "Geoff", "", true))
	var said: Array = []
	n.message_received.connect(func(m): said.append(m))
	n._on_open()
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[0].id, "ok": true,
		"data": {"name": "Geoff", "token": "ab".repeat(32), "game": null, "worlds": WORLDS}}))
	assert_eq(n.sent.size(), 1, "no game until a world is picked")
	assert_true(n.picking_world)
	assert_string_contains(str(said[-1].get("text", "")), "2. The King's Road")
	n.send_intent(4, "atlantis")
	assert_eq(n.sent.size(), 1)
	n.send_intent(5, "2")
	assert_eq(n.sent[1].op, "create")
	assert_eq(n.sent[1].world, "kings-road")
	assert_false(n.picking_world)


func test_pick_world_by_number_id_or_name():
	assert_eq(NetServer.pick_world(WORLDS, "1"), "hotel")
	assert_eq(NetServer.pick_world(WORLDS, "kings-road"), "kings-road")
	assert_eq(NetServer.pick_world(WORLDS, "the king's road"), "kings-road")
	assert_eq(NetServer.pick_world(WORLDS, "King's Road"), "kings-road")
	assert_eq(NetServer.pick_world(WORLDS, "3"), "")
	assert_eq(NetServer.pick_world(WORLDS, "castle"), "")


func test_create_names_a_world():
	net._on_open()
	_reply(0, {"name": "Geoff", "token": "ab".repeat(32), "game": null, "worlds": WORLDS})
	net.send_intent(7, "create the king's road")
	assert_eq(net.sent[1].world, "kings-road")
	net.send_intent(8, "create nowhere")
	assert_eq(net.sent.size(), 2)


func test_a_join_code_wins_over_create():
	var n: Wire = autofree(Wire.new("wss://play.example.com/ws", "Geoff", "AB12CD34", true))
	assert_false(n.create_game)


func test_create_and_join_before_a_game():
	_login()
	net.send_intent(7, "create")
	assert_eq(net.sent[1].op, "create")
	net.send_intent(8, "join ab12cd34")
	assert_eq(net.sent[2].op, "join")
	assert_eq(net.sent[2].code, "ab12cd34")


func test_commands_resolve_their_echo_and_errors_show():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	net.send_intent(3, "dance")
	assert_eq(net.sent[1].op, "command")
	assert_eq(net.sent[1].text, "dance")
	_reply(1, {"code": "UNKNOWN_COMMAND", "message": "Try help."}, false)
	assert_eq(got[-1], {"re": 3, "stream": "command", "kind": "error", "text": "Try help."})


func test_walking_builds_a_map_and_room_pane():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock stands here. It ticks.\nExits: east, north."))
	net.send_intent(1, "n")
	_reply(1, _game("hallway", "Hallway\nDoors.\nExits: south.", [{"id": "p2", "name": "Maya", "connected": true, "room": "hallway"}]))
	var maps := got.filter(func(m): return m.get("type") == "map")
	var map: Dictionary = maps[-1]
	assert_eq(map.here, "hallway")
	assert_eq(map.nodes.hallway.at, [0, -1])
	assert_eq(map.nodes.foyer.at, [0, 0])
	assert_true(map.edges.has(["foyer", "hallway"]))
	var room: Dictionary = got.filter(func(m): return m.get("type") == "room")[-1]
	assert_eq(room.name, "Hallway")
	assert_eq(room.exits, [{"dir": "south", "to": "Foyer"}])
	assert_eq(room.people, [{"name": "Maya"}])
	assert_eq(room.things, [{"name": "reception bell"}])
	assert_eq(got[-1], {"re": 1}, "the echo is resolved last")
	var vocab: Dictionary = got.filter(func(m): return m.get("type") == "vocab")[-1]
	assert_eq(vocab.targets.Maya, "name.player")


func test_unwalked_exits_show_as_known_rooms():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: east, north."))
	var map: Dictionary = got.filter(func(m): return m.get("type") == "map")[-1]
	assert_eq(map.nodes.size(), 3)
	assert_eq(map.nodes["?foyer:east"].state, "remembered")


func test_a_server_map_wins():
	_login()
	net.receive_text(JSON.stringify({"type": "map", "here": "x", "nodes": {}}))
	got.clear()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	assert_eq(got.filter(func(m): return m.get("type") == "map").size(), 0)


func test_room_events_become_a_short_note_and_fetch_the_view():
	_login()
	net.receive_text(JSON.stringify({"type": "event", "stream": "world", "kind": "room",
		"text": "Foyer\nA clock stands here. It ticks.\nExits: north."}))
	assert_eq(got[-1].runs, [{"text": "Foyer", "style": "room.title"}, {"text": "\nA clock stands here."}])
	assert_true(net._sync_queued)


func test_failed_resume_logs_in_again():
	net._token = "ab".repeat(32)
	net._on_open()
	assert_eq(net.sent[0].op, "resume")
	_reply(0, {"code": "INVALID_TOKEN", "message": "Unknown token."}, false)
	assert_eq(net.sent[1].op, "login")


func test_direction_of_a_command():
	assert_eq(NetServer._direction(PackedStringArray(["go", "North"])), "north")
	assert_eq(NetServer._direction(PackedStringArray(["e"])), "east")
	assert_eq(NetServer._direction(PackedStringArray(["look"])), "")


func test_leaving_the_game_clears_the_panes():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	got.clear()
	net._apply_view(null, "")
	assert_eq(got[0], {"type": "map", "nodes": {}, "edges": []})
	assert_eq(got[1], {"type": "room"})
	assert_eq(got[2].targets, {})


func test_leave_asks_the_server_and_closes_the_report():
	_login()
	_reply(0, _game("throne-room", "Throne Room\nA throne."))
	net.send_intent(7, "leave")
	assert_eq(net.sent[-1].op, "leave")
	got.clear()
	_reply(net.sent.size() - 1, {"name": "Geoff", "game": null})
	assert_true(got.has({"type": "report"}))
	assert_true(got.any(func(m): return str(m.get("text", "")).begins_with("You left the game")))


func test_an_unwalked_way_to_a_known_room_shows_its_doorway():
	var m := WalkedMap.new()
	m.visit("a", "A")
	m.visit("b", "B", "a", "east")
	m.visit("c", "C", "b", "north")
	m.visit("d", "D", "c", "west")
	var msg := m.to_message("d", ["east", "south"])
	assert_true(msg.edges.has(["d", "a", "fade"]))
	assert_eq(msg.nodes.size(), 4, "no unknown room drawn over A")


func test_after_a_restart_the_old_game_is_cleared():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	net._on_open()  # reconnected: resume with the token
	_reply(1, {"code": "INVALID_TOKEN", "message": "Unknown token."}, false)
	got.clear()
	_reply(2, {"name": "Geoff", "token": "cd".repeat(32), "game": null})
	assert_true(got.has({"type": "map", "nodes": {}, "edges": []}))
	assert_true(got.has({"type": "room"}))


func test_a_short_room_note_is_shown_as_sent():
	_login()
	net.receive_text(JSON.stringify({"type": "event", "stream": "world", "kind": "room",
		"text": "Foyer\nThe clerk is here. Maya is here.", "data": {"room": "foyer", "short": true}}))
	assert_eq(got[-1].runs, [{"text": "Foyer", "style": "room.title"}, {"text": "\nThe clerk is here. Maya is here."}])


func test_the_room_you_walk_into_is_in_the_command_stream_with_a_title():
	_login()
	net.receive_text(JSON.stringify({"type": "event", "stream": "command", "kind": "moved",
		"text": "Hallway\nFaded wallpaper.\nExits: south.", "data": {"room": "hallway", "first": true}}))
	assert_eq(got[-1].stream, "command")
	assert_eq(got[-1].runs, [{"text": "Hallway", "style": "room.title"}, {"text": "\nFaded wallpaper.\nExits: south."}])



func test_help_shows_titles_and_commands_in_their_own_styles():
	_login()
	net.receive_text(JSON.stringify({"type": "event", "stream": "command", "kind": "help",
		"text": "Move\n  go <exit>  Take an exit\n\nSay comes back once."}))
	assert_eq(got[-1].runs, [
		{"text": "Move", "style": "panel.heading"}, {"text": "\n"},
		{"text": "  "}, {"text": "go <exit>", "style": "verb"}, {"text": "  Take an exit\n"},
		{"text": "\n"}, {"text": "Say comes back once."}])


func test_share_puts_the_game_online_and_says_the_code():
	_login()
	_reply(0, _game("lobby", "A lobby."))
	net.send_intent(3, "share")
	assert_eq(net.sent[-1].op, "share")
	var g := _game("lobby", "A lobby.")
	g.game.online = "BELL7KQ9"
	_reply(net.sent.size() - 1, g)
	assert_true(got.any(func(m): return str(m.get("text", "")).contains("join BELL7KQ9")))


func test_a_refused_join_is_reported_once():
	var n: Wire = autofree(Wire.new("wss://relay.example.com/v1/play/BELL7KQ9", "Geoff", "BELL7KQ9"))
	var why := []
	n.join_failed.connect(func(w): why.append(w))
	n._on_open()
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[0].id, "ok": true,
		"data": {"name": "Geoff", "token": "ab".repeat(32), "game": null}}))
	assert_eq(n.sent[1].op, "join")
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[1].id,
		"error": {"code": "NO_GAME", "message": "No game has that code."}}))
	assert_eq(why, ["No game has that code."])


func test_an_unreachable_game_to_join_fails_the_join():
	var n: Wire = autofree(Wire.new("wss://relay.example.com/v1/play/BELL7KQ9", "Geoff", "BELL7KQ9"))
	var why := []
	n.join_failed.connect(func(w): why.append(w))
	n._on_closed("Can't reach it.")
	n._on_closed("Can't reach it.")
	assert_eq(why, ["Can't reach it."], "once, not on every retry")



func test_a_drop_after_login_but_before_the_join_fails_it():
	var n: Wire = autofree(Wire.new("wss://relay.example.com/v1/play/BELL7KQ9", "Geoff", "BELL7KQ9"))
	var why := []
	n.join_failed.connect(func(w): why.append(w))
	n._on_open()
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[0].id, "ok": true,
		"data": {"name": "Geoff", "token": "ab".repeat(32), "game": null}}))
	n._on_closed("Gone.")
	assert_eq(why, ["Gone."])


func test_a_refused_login_fails_the_join():
	var n: Wire = autofree(Wire.new("wss://relay.example.com/v1/play/BELL7KQ9", "Geoff", "BELL7KQ9"))
	var why := []
	n.join_failed.connect(func(w): why.append(w))
	n._on_open()
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[0].id,
		"error": {"code": "DRAINING", "message": "The server is restarting soon."}}))
	assert_eq(why, ["The server is restarting soon."])


func test_without_a_listener_a_refused_join_is_shown():
	var n: Wire = autofree(Wire.new("wss://relay.example.com/v1/play/BELL7KQ9", "Geoff", "BELL7KQ9"))
	var shown := []
	n.message_received.connect(func(m): shown.append(m))
	n._on_open()
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[0].id, "ok": true,
		"data": {"name": "Geoff", "token": "ab".repeat(32), "game": null}}))
	n.receive_text(JSON.stringify({"type": "result", "id": n.sent[1].id,
		"error": {"code": "NO_GAME", "message": "No game has that code."}}))
	assert_true(shown.any(func(m): return m.get("kind") == "error" and m.get("text") == "No game has that code."))
