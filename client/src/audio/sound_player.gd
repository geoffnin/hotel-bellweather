class_name SoundPlayer
extends Node
## Plays the server's sound cues ({type: "sound"}) from the client's own
## library, res://sounds/<name>.ogg, whose sources and licences are in
## sounds/sources.textproto. A cue starts a sound once, starts it looping,
## or stops it; a looping sound plays until a cue stops it or the game
## ends. Settings.sound_enabled and sound_volume act on the master bus, so
## a loop that starts while sound is off is there when it comes back on.

const DIR := "res://sounds/"
## How long a loop takes to fade in and out.
const FADE := 0.8
## The most one-shot sounds at once: a crowd's footsteps don't pile up.
const VOICES := 4

## Looping sounds playing now, by name.
var loops := {}
var _streams := {}
var _voices: Array[AudioStreamPlayer] = []


func _ready() -> void:
	for i in VOICES:
		var p := AudioStreamPlayer.new()
		add_child(p)
		_voices.append(p)


## Handles one {type: "sound"} message.
func cue(msg: Dictionary) -> void:
	var name := str(msg.get("sound", ""))
	if name == "":
		return
	var db := float(msg.get("volume_db", 0.0))
	if msg.get("stop", false):
		stop(name)
	elif msg.get("loop", false):
		_loop(name, db)
	else:
		_once(name, db)


## Stops a looping sound, fading it out.
func stop(name: String) -> void:
	var p: AudioStreamPlayer = loops.get(name)
	if p == null:
		return
	loops.erase(name)
	var t := create_tween()
	t.tween_property(p, "volume_db", -60.0, FADE)
	t.tween_callback(p.queue_free)


## Stops every sound at once, as when the player leaves the game.
func stop_all() -> void:
	for name in loops.keys():
		var p: AudioStreamPlayer = loops[name]
		p.queue_free()
	loops.clear()
	for p in _voices:
		p.stop()


func _once(name: String, db: float) -> void:
	var s := _stream(name)
	if s == null:
		return
	# A free voice, or else the one that started longest ago.
	var p: AudioStreamPlayer = _voices[0]
	for v in _voices:
		if not v.playing:
			p = v
			break
	_voices.erase(p)
	_voices.append(p)
	p.stream = s
	p.volume_db = db
	p.play()


func _loop(name: String, db: float) -> void:
	if loops.has(name):
		loops[name].volume_db = db
		return
	var s := _stream(name)
	if s == null:
		return
	if "loop" in s:
		s.set("loop", true)
	var p := AudioStreamPlayer.new()
	p.stream = s
	p.volume_db = -60.0
	add_child(p)
	loops[name] = p
	p.play()
	create_tween().tween_property(p, "volume_db", db, FADE)


func _stream(name: String) -> AudioStream:
	if _streams.has(name):
		return _streams[name]
	var path := DIR + name + ".ogg"
	var s: AudioStream = null
	if name.is_valid_filename() and ResourceLoader.exists(path):
		s = load(path)
	if s == null:
		push_warning("no sound %s in %s" % [name, DIR])
	_streams[name] = s
	return s
