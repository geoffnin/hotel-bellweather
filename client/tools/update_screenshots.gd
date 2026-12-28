extends SceneTree
## Saves screenshots of the update screen in each state, for docs and PRs.
##   xvfb-run -a -s "-screen 0 1280x800x24" godot --path client \
##     --rendering-driver opengl3 --audio-driver Dummy \
##     --script res://tools/update_screenshots.gd -- OUT_DIR

const UpdaterScript := preload("res://boot/updater.gd")
const DIR := "user://screenshot-updates"

var out_dir := "user://screenshots"


func _initialize() -> void:
	var args := OS.get_cmdline_user_args()
	if args.size() > 0:
		out_dir = args[0]
	DirAccess.make_dir_recursive_absolute(out_dir)
	root.size = Vector2i(1280, 800)
	# The fonts pack is already on disk, so only the app pack and the server
	# are outdated.
	DirAccess.make_dir_recursive_absolute(DIR.path_join("packs"))
	var fonts_file := DIR.path_join("packs/fonts-3e7a1c09b2d4.pck")
	var fonts := FileAccess.open(fonts_file, FileAccess.WRITE)
	fonts.store_string("fonts")
	fonts.close()
	var m := {
		"build": "0.4.2", "engine": UpdaterScript.engine_version(), "frozen_version": UpdaterScript.FROZEN_VERSION,
		"notes": ["Inventory panel beside the room pane", "Call the lift from any floor", "Faster map on long corridors"],
		"packs": [
			{"file": "fonts-3e7a1c09b2d4.pck", "sha256": FileAccess.get_sha256(fonts_file), "size": 2491356},
			{"file": "app-9f02c4ab71e5.pck", "sha256": "9f02c4ab71e5" + "0".repeat(52), "size": 132412},
		],
		"servers": [{"platform": ServerBundle.platform(), "file": "server-%s-51d0e8a3c6f7.zip" % ServerBundle.platform(), "sha256": "51d0e8a3c6f7" + "1".repeat(52), "size": 9123840}],
	}
	var app: Dictionary = m.packs[1]
	var sv: Dictionary = m.servers[0]
	await shot("update-checking", func(s): s.step("Checking for updates"))
	await shot("update-current", func(s):
		s.step("Checking for updates")
		var same := m.duplicate()
		same.build = "0.4.1"
		s.show_checked(same)
		s.say([["Already up-to-date: ", s.OUT, false], ["0.4.1", s.HEAD, true]])
		s.say([[s.prompt, s.HEAD, true], ["clear", s.OUT, false]]))
	await shot("update-downloading", func(s):
		s.step("Checking for updates")
		s.show_checked(m)
		s.show_update(m)
		s._on_fetching(app.file, app.size)
		s._on_file_progress(app.size, app.size)
		s._on_verified(app.file, app.sha256, app.size)
		s._on_fetching(sv.file, sv.size)
		s._on_file_progress(3900000, sv.size))
	await shot("update-restarting", func(s):
		s.step("Checking for updates")
		s.show_checked(m)
		s.show_update(m)
		for f in [app, sv]:
			s._on_fetching(f.file, f.size)
			s._on_file_progress(f.size, f.size)
			s._on_verified(f.file, f.sha256, f.size)
		s.step("Installing server")
		s.show_notes(m)
		s.step("Restarting into 0.4.2")
		s.say([["✓ ", s.OK_COLOR, true], ["bells 0.4.2 installed", s.OUT, true], [" (%s downloaded)" % s.megabytes(s._downloaded), s.DIM, false]]))
	await shot("update-new-download", func(s):
		var big := m.duplicate()
		big.build = "0.5.0"
		s.step("Checking for updates")
		s.show_checked(big)
		s.show_update(big)
		s.say([["Error: ", s.ERROR_COLOR, true], ["0.5.0 needs a new download of the client.", s.OUT, false]])
		s.say([["Press Enter to open the download page, or Esc to play 0.4.1.", s.DIM, false]]))
	await shot("update-failed", func(s):
		s.step("Checking for updates")
		s.say([["Error: ", s.ERROR_COLOR, true], [s.check_failure("the update's signature doesn't match"), s.OUT, false]])
		s.say([["Playing 0.4.1.", s.DIM, false]]))
	quit()


func shot(name: String, setup: Callable) -> void:
	var up: Node = UpdaterScript.new()
	up.dir = DIR
	up.base_build = "0.4.1"
	root.add_child(up)
	var screen: Control = load("res://scenes/update_screen.tscn").instantiate()
	screen.autostart = false
	screen.client = UpdateClient.new(up)
	screen.client.manifest_url = "https://bellweather-relay.geoff-nin.workers.dev/v1/updates/manifest.textproto"
	root.add_child(screen)
	await process_frame
	setup.call(screen)
	for i in 4:
		await process_frame
	await RenderingServer.frame_post_draw
	root.get_texture().get_image().save_png(out_dir.path_join(name + ".png"))
	screen.free()
	up.free()
