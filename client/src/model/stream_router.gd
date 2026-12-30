extends Node
## Receives server messages and appends them to the world or command list.
## No UI dependencies: the panes listen to its signals.

signal message_added(stream: String, msg: Dictionary)
## A message already in a list changed (a pending echo got its reply).
signal message_updated(stream: String, msg: Dictionary)
signal styles_received(sheet: Dictionary)
signal vocab_received(vocab: Dictionary)
## Icons the world defines beyond the client's own set ({type: "icons"}),
## sent on connect so an older client can still draw them.
signal icons_received(icons: Dictionary)
## The floor map ({type: "map", ...}) and the current room's details
## ({type: "room", ...}). Shown in their own panes, never in a stream.
signal map_received(map: Dictionary)
signal report_received(report: Dictionary)
signal room_received(room: Dictionary)
## A sound to start or stop ({type: "sound", sound, loop?, stop?,
## volume_db?}). Played by SoundPlayer, never shown.
signal sound_received(cue: Dictionary)

const STREAMS := ["world", "command"]

var capacity := 2000
var lists := {}
var source: MessageSource
var _next_id := 1
var _next_seq := 1
## Echo messages waiting for their first reply, by intent id.
var _pending := {}


func _init(cap: int = 2000) -> void:
	capacity = cap
	reset()


func reset() -> void:
	for s in STREAMS:
		lists[s] = RingBuffer.new(capacity)
	_pending.clear()


func attach(src: MessageSource) -> void:
	if source and source.message_received.is_connected(receive):
		source.message_received.disconnect(receive)
	source = src
	source.message_received.connect(receive)


func messages(stream: String) -> Array:
	return lists[stream].to_array()


## Freezes the typed line into the command list as a pending echo and sends
## the intent. runs keeps the line's highlighting in history.
func submit(text: String, runs: Array = []) -> int:
	var id := _next_id
	_next_id += 1
	var echo := {"stream": "command", "kind": "echo", "pending": true, "id": id}
	if runs.is_empty():
		echo.text = "> " + text
	else:
		echo.runs = [{"text": "> ", "style": "prompt"}] + runs
	_pending[id] = echo
	_append(echo)
	if source:
		source.send_intent(id, text)
	return id


## Adds a client-side message, such as the result of a settings command.
func local(stream: String, kind: String, text: String) -> void:
	_append({"stream": stream, "kind": kind, "text": text})


func receive(msg: Dictionary) -> void:
	match str(msg.get("type", "event")):
		"styles":
			styles_received.emit(msg)
			return
		"vocab":
			vocab_received.emit(msg)
			return
		"icons":
			icons_received.emit(msg)
			return
		"map":
			map_received.emit(msg)
			return
		"report":
			report_received.emit(msg)
			return
		"room":
			room_received.emit(msg)
			return
		"sound":
			sound_received.emit(msg)
			return
	var m := msg.duplicate()
	if m.has("re") and not (m.has("text") or m.has("runs")):
		_resolve(int(m.re))  # a bare reply: the echo is no longer pending
		return
	if m.has("re"):
		m.stream = "command"
		_resolve(int(m.re))
	elif not STREAMS.has(m.get("stream")):
		m.stream = "world"
	if not m.has("kind"):
		m.kind = "result" if m.stream == "command" else "observe"
	_append(m)


func _resolve(id: int) -> void:
	var echo: Variant = _pending.get(id)
	if echo == null:
		return
	_pending.erase(id)
	echo.pending = false
	message_updated.emit("command", echo)


func _append(m: Dictionary) -> void:
	m.seq = _next_seq
	_next_seq += 1
	var dropped: Variant = lists[m.stream].push(m)
	if dropped is Dictionary and dropped.get("pending", false):
		_pending.erase(dropped.id)
	message_added.emit(m.stream, m)
