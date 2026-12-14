extends SceneTree
## Saves screenshots of the update screen in each state, for docs and PRs.
##   xvfb-run -a -s "-screen 0 1280x800x24" godot --path client \
##     --rendering-driver opengl3 --audio-driver Dummy \
##     --script res://tools/update_screenshots.gd -- OUT_DIR

const UpdaterScript := preload("res://boot/updater.gd")

var out_dir := "user://screenshots"


func _initialize() -> void:
	var args := OS.get_cmdline_user_args()
	if args.size() > 0:
		out_dir = args[0]
	DirAccess.make_dir_recursive_absolute(out_dir)
	root.size = Vector2i(1280, 800)
	var m := {
		"build": "0.4.2", "engine": UpdaterScript.engine_version(), "frozen_version": UpdaterScript.FROZEN_VERSION,
		"notes": ["Inventory panel beside the room pane", "Call the lift from any floor", "Faster map on long corridors"],
		"packs": [{"file": "fonts-x.pck", "sha256": "0".repeat(64), "size": 2491356}, {"file": "app-y.pck", "sha256": "1".repeat(64), "size": 132412}],
	}
	await shot("update-checking", func(s): s._set_phase("checking", "Checking for updates", "", s.FG))
	await shot("update-downloading", func(s):
		s.show_update(m)
		s._set_phase("downloading", "Downloading update", "", s.FG)
		s._on_progress(1600000, 2623768))
	await shot("update-restarting", func(s):
		s.show_update(m)
		s._set_phase("restarting", "Restarting the client…", "", s.ACCENT)
		s._on_progress(1, 1)
		s.detail.text = "Downloaded and checked.")
	await shot("update-new-download", func(s):
		var big := m.duplicate()
		big.build = "0.5.0"
		s.show_update(big)
		s._set_phase("new download", "Build 0.5.0 needs a new download", "", s.ACCENT)
		s.detail.text = "It runs on a newer engine. Press Enter to open the download page, or Esc to play 0.4.1.")
	await shot("update-failed", func(s):
		s._set_phase("failed", "Couldn't check for updates: the update's signature doesn't match.", "", s.ERROR_COLOR)
		s.detail.text = "Playing 0.4.1.")
	quit()


func shot(name: String, setup: Callable) -> void:
	var up: Node = UpdaterScript.new()
	up.dir = "user://screenshot-updates"
	up.base_build = "0.4.1"
	root.add_child(up)
	var screen: Control = load("res://scenes/update_screen.tscn").instantiate()
	screen.autostart = false
	screen.client = UpdateClient.new(up)
	root.add_child(screen)
	await process_frame
	setup.call(screen)
	for i in 4:
		await process_frame
	await RenderingServer.frame_post_draw
	root.get_texture().get_image().save_png(out_dir.path_join(name + ".png"))
	screen.free()
	up.free()
