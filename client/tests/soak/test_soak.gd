extends GutTest
## 10,000 messages through FakeServer into the panes: memory and paragraph
## counts stay bounded, and appending stays fast.

const MESSAGES := 10000
## Static memory may grow by at most this much after the panes fill up.
const MEMORY_CEILING := 24 * 1024 * 1024


func test_ten_thousand_messages_stay_bounded():
	StreamRouter.reset()
	var main: Control = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	add_child_autofree(main)
	await wait_process_frames(1)
	var fake := FakeServer.new()
	fake.latency_ms = 0
	fake.ambient = false
	await main.use_source(fake)

	var cmds := ["look", "examine guest book", "talk clerk", "say hello", "xyzzy"]
	var sent := 0
	var baseline := 0
	var slowest_batch := 0
	while sent < MESSAGES:
		var t0 := Time.get_ticks_usec()
		for i in 100:
			match i % 4:
				0: fake._chime()
				1: fake._maya()
				2: main._on_submit(cmds[(sent / 4) % cmds.size()])
				3: fake.message_received.emit({"stream": "world", "kind": "scenery", "text": "Rain taps the windows. %d" % sent})
			sent += 1
		slowest_batch = maxi(slowest_batch, Time.get_ticks_usec() - t0)
		await wait_process_frames(1)
		if sent == 3000:
			baseline = int(Performance.get_monitor(Performance.MEMORY_STATIC))
	var grown := int(Performance.get_monitor(Performance.MEMORY_STATIC)) - baseline
	gut.p("memory growth after fill: %.1f MB, slowest 100-message batch: %.1f ms" % [grown / 1048576.0, slowest_batch / 1000.0])
	for log in [main.world_log, main.command_log]:
		assert_lte(log.history.get_paragraph_count(), log.max_paragraphs + log.trim_chunk + 1)
		assert_lte(log.recent_count(), log.max_recent)
	assert_lte(StreamRouter.messages("world").size(), StreamRouter.capacity)
	assert_lte(StreamRouter.messages("command").size(), StreamRouter.capacity)
	assert_lt(grown, MEMORY_CEILING)
	# Includes a History trim (one rebuild, ~100 ms); a per-line rebuild would
	# take several seconds here.
	assert_lt(slowest_batch, 2_000_000, "100 messages take under two seconds")
