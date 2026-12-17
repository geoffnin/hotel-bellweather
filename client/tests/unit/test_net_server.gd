extends GutTest
## NetServer's requests and how it hands the server's messages on, without
## a socket. It passes game facts through; it never works them out.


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


func test_failed_resume_logs_in_again():
	net._token = "ab".repeat(32)
	net._on_open()
	assert_eq(net.sent[0].op, "resume")
	_reply(0, {"code": "INVALID_TOKEN", "message": "Unknown token."}, false)
	assert_eq(net.sent[1].op, "login")


func test_leaving_the_game_clears_the_panes():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	got.clear()
	net._apply_view(null)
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


func test_a_successful_leave_says_so_once():
	_login()
	_reply(0, _game("throne-room", "Throne Room\nA throne."))
	var left := [0]
	net.game_left.connect(func(): left[0] += 1)
	net.send_intent(7, "leave")
	_reply(net.sent.size() - 1, {"code": "NOT_IN_GAME", "message": "Not in a game."}, false)
	assert_eq(left[0], 0)
	net.send_intent(8, "leave")
	_reply(net.sent.size() - 1, {"name": "Geoff", "game": null})
	assert_eq(left[0], 1)


func test_after_a_restart_the_old_game_is_cleared():
	_login()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	net._on_open()  # reconnected: resume with the token
	_reply(1, {"code": "INVALID_TOKEN", "message": "Unknown token."}, false)
	got.clear()
	_reply(2, {"name": "Geoff", "token": "cd".repeat(32), "game": null})
	assert_true(got.has({"type": "map", "nodes": {}, "edges": []}))
	assert_true(got.has({"type": "room"}))


func test_share_asks_the_server_which_says_the_code():
	_login()
	_reply(0, _game("lobby", "A lobby."))
	net.send_intent(3, "share")
	assert_eq(net.sent[-1].op, "share")


func test_events_keep_the_servers_style_runs_and_data():
	_login()
	var runs := [{"text": "Hallway", "style": "room.title"}, {"text": "\nFaded wallpaper."}]
	net.receive_text(JSON.stringify({"type": "event", "stream": "command", "kind": "moved", "style": "result",
		"text": "Hallway\nFaded wallpaper.", "runs": runs, "data": {"room": "hallway"}}))
	assert_eq(got[-1], {"stream": "command", "kind": "moved", "text": "Hallway\nFaded wallpaper.", "style": "result",
		"runs": runs, "data": {"room": "hallway"}})


func test_an_event_is_not_restyled_or_parsed():
	_login()
	net.receive_text(JSON.stringify({"type": "event", "stream": "command", "kind": "help",
		"text": "Move\n  go <exit>  Take an exit"}))
	assert_false(got[-1].has("runs"), "help runs come from the server, not from its text")
	assert_false(got[-1].has("style"))


func test_world_events_dont_fetch_the_view():
	_login()
	var before := net.sent.size()
	net.receive_text(JSON.stringify({"type": "event", "stream": "world", "kind": "movement", "text": "Maya leaves north."}))
	net._process(0.0)
	assert_eq(net.sent.size(), before, "the server pushes the panes that changed")


func test_panes_pass_through():
	_login()
	for m in [{"type": "map", "here": "x", "nodes": {}}, {"type": "room", "name": "Foyer"},
			{"type": "vocab", "verbs": {"look": "verb"}, "targets": {"clerk": "name.npc"}, "speech": ["say"]}]:
		net.receive_text(JSON.stringify(m))
		assert_eq(got[-1], m)


func test_a_game_view_builds_no_panes():
	_login()
	got.clear()
	_reply(0, _game("foyer", "Foyer\nA clock.\nExits: north."))
	assert_eq(got.filter(func(m): return m.has("type")).size(), 0)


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


func test_this_computer_reads_as_localhost():
	assert_eq(autofree(Wire.new("ws://127.0.0.1:54321/ws", "Zoe")).host(), "localhost:54321")
	assert_eq(autofree(Wire.new("ws://[::1]:3000/ws", "Zoe")).host(), "localhost:3000")
	assert_eq(autofree(Wire.new("wss://play.example.com/ws", "Zoe")).host(), "play.example.com")
