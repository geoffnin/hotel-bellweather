extends GutTest

var player: SoundPlayer


func before_each():
	player = SoundPlayer.new()
	add_child_autofree(player)


func test_every_library_sound_loads():
	for f in DirAccess.get_files_at(SoundPlayer.DIR):
		if f.ends_with(".ogg") or f.ends_with(".ogg.import"):
			var path := SoundPlayer.DIR + f.trim_suffix(".import")
			assert_true(load(path) is AudioStream, path)


func test_a_loop_plays_until_stopped():
	player.cue({"type": "sound", "sound": "rain-roof", "loop": true, "volume_db": -3})
	assert_true(player.loops.has("rain-roof"))
	assert_true(player.loops["rain-roof"].stream.loop, "the stream loops")
	# A second cue for a loop already playing doesn't start another.
	var first: AudioStreamPlayer = player.loops["rain-roof"]
	player.cue({"type": "sound", "sound": "rain-roof", "loop": true})
	assert_eq(player.loops["rain-roof"], first)
	player.cue({"type": "sound", "sound": "rain-roof", "stop": true})
	assert_false(player.loops.has("rain-roof"))


func test_one_shots_share_a_few_voices():
	for i in SoundPlayer.VOICES + 2:
		player.cue({"type": "sound", "sound": "steps-wood"})
	assert_eq(player.loops.size(), 0)
	var playing := 0
	for c in player.get_children():
		if c is AudioStreamPlayer and c.playing:
			playing += 1
	assert_lte(playing, SoundPlayer.VOICES)


func test_unknown_sounds_are_ignored():
	player.cue({"type": "sound", "sound": "no-such-sound"})
	player.cue({"type": "sound", "sound": "../main", "loop": true})
	assert_eq(player.loops.size(), 0)
	player.stop("no-such-sound")
	player.stop_all()
	assert_eq(player.loops.size(), 0)
