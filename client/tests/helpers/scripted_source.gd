class_name ScriptedSource
extends MessageSource
## A stand-in server for UI tests. It knows nothing about any game: it sends
## the messages a test pushes, and answers a typed line with the messages
## the test put in replies for it. Game behaviour is tested against the real
## server (test_real_server.gd) and in Go.

## Every line typed, in order.
var typed: Array = []
## Typed line -> messages sent back; the first answers the line's echo.
var replies := {}
## Holds answers until flush(), as a slow server would.
var hold := false
var _held: Array = []
## What hosting() answers.
var host := false


func hosting() -> bool:
	return host


func status() -> String:
	return "TEST SERVER"


func push(m: Dictionary) -> void:
	message_received.emit(m)


func send_intent(id: int, text: String) -> void:
	typed.append(text)
	var out: Array = replies.get(text, [{"stream": "command", "kind": "error", "text": "Unknown command. Type help."}])
	var answer: Array = []
	for i in out.size():
		var m: Dictionary = out[i].duplicate(true)
		if i == 0 and not m.has("type"):
			m.re = id
		answer.append(m)
	if answer.is_empty() or answer[0].has("type"):
		answer.push_front({"re": id})
	if hold:
		_held.append_array(answer)
	else:
		for m in answer:
			push(m)


func flush() -> void:
	var held := _held
	_held = []
	for m in held:
		push(m)


## A room's event as the server sends it: its name as a title run.
static func room_event(stream: String, kind: String, room_name: String, body: String, data := {}) -> Dictionary:
	var m := {"stream": stream, "kind": kind, "text": room_name + body, "data": data,
		"runs": [{"text": room_name, "style": "room.title"}, {"text": body}]}
	if kind in ["moved", "arrived", "examine"]:
		m.style = "result"
	return m
