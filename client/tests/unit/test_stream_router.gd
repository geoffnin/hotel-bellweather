extends GutTest

const Router := preload("res://src/model/stream_router.gd")

var router: Node
var added: Array
var updated: Array


class StubSource extends MessageSource:
	var sent: Array = []
	func send_intent(id: int, text: String) -> void:
		sent.append([id, text])


func before_each():
	router = autofree(Router.new(5))
	added = []
	updated = []
	router.message_added.connect(func(s, m): added.append([s, m]))
	router.message_updated.connect(func(s, m): updated.append([s, m]))


func test_routes_by_stream():
	router.receive({"stream": "world", "kind": "room", "text": "Foyer"})
	router.receive({"stream": "command", "kind": "result", "text": "ok"})
	router.receive({"kind": "mystery", "text": "?"})
	assert_eq(router.messages("world").size(), 2, "unknown stream goes to world")
	assert_eq(router.messages("command").size(), 1)
	assert_eq(added[2][0], "world")


func test_styles_and_vocab_are_not_appended():
	var got := []
	router.styles_received.connect(func(s): got.append(s))
	router.vocab_received.connect(func(v): got.append(v))
	router.icons_received.connect(func(i): got.append(i))
	router.receive({"type": "styles", "version": 1, "rules": {}})
	router.receive({"type": "vocab", "verbs": {}})
	router.receive({"type": "icons", "icons": {}})
	assert_eq(got.size(), 3)
	assert_eq(added.size(), 0)


func test_map_and_room_go_to_their_panes_not_a_stream():
	var got := []
	router.map_received.connect(func(m): got.append(m.type))
	router.room_received.connect(func(r): got.append(r.type))
	router.receive({"type": "map", "nodes": {}, "edges": []})
	router.receive({"type": "room", "name": "Foyer"})
	assert_eq(got, ["map", "room"])
	assert_eq(added.size(), 0)


func test_trims_to_capacity():
	for i in 12:
		router.receive({"stream": "world", "text": str(i)})
	var msgs: Array = router.messages("world")
	assert_eq(msgs.size(), 5)
	assert_eq(msgs[0].text, "7")
	assert_eq(msgs[4].text, "11")


func test_submit_sends_intent_and_adds_pending_echo():
	var src: StubSource = autofree(StubSource.new())
	router.attach(src)
	var id: int = router.submit("look")
	assert_eq(src.sent, [[id, "look"]])
	var echo: Dictionary = router.messages("command")[0]
	assert_eq(echo.kind, "echo")
	assert_true(echo.pending)
	assert_eq(StyleResolver.plain(echo), "> look")


func test_reply_matches_pending_echo_by_re():
	var a: int = router.submit("look")
	var b: int = router.submit("north")
	router.receive({"stream": "command", "kind": "result", "text": "You head north.", "re": b})
	var cmds: Array = router.messages("command")
	assert_true(cmds[0].pending, "the other echo is still waiting")
	assert_false(cmds[1].pending)
	assert_eq(updated.size(), 1)
	assert_eq(updated[0][1].id, b)
	router.receive({"stream": "command", "text": "Foyer", "re": a})
	assert_false(cmds[0].pending)
	router.receive({"stream": "command", "text": "again", "re": a})
	assert_eq(updated.size(), 2, "a second reply changes nothing")


func test_reply_with_re_goes_to_command_stream():
	router.receive({"stream": "world", "text": "odd", "re": 99})
	assert_eq(router.messages("command").size(), 1)


func test_submit_keeps_highlight_runs():
	router.submit("talk Maya", [{"text": "talk", "style": "verb.social"}, {"text": " "}, {"text": "Maya", "style": "name.player"}])
	var echo: Dictionary = router.messages("command")[0]
	assert_eq(echo.runs[0], {"text": "> ", "style": "prompt"})
	assert_eq(StyleResolver.plain(echo), "> talk Maya")


func test_a_bare_reply_resolves_its_echo_without_a_line():
	var src := StubSource.new()
	router.attach(src)
	var id: int = router.submit("north")
	router.receive({"re": id})
	assert_eq(router.messages("command").size(), 1, "only the echo")
	assert_false(router.messages("command")[0].pending)
	src.free()


func test_sounds_are_played_not_appended():
	var got := []
	router.sound_received.connect(func(c): got.append(c))
	router.receive({"type": "sound", "sound": "rain-roof", "loop": true})
	assert_eq(got.size(), 1)
	assert_eq(got[0].sound, "rain-roof")
	assert_eq(router.messages("world").size(), 0)
	assert_eq(router.messages("command").size(), 0)
