extends SceneTree
# Scratch mockup: map pane above a bottom-up world log; spaced commands.

const AMBER := "#f0c95e"
const FG := "#d6ccb4"
const DIM := "#5d5546"
const DIM2 := "#857c68"
const NPC := "#d7a6c8"
const PLAYER := "#9cc4e4"
const ITEM := "#e3b27a"

var main: Control

func c(t: String, col: String, bold := false) -> String:
	var s := "[color=%s]%s[/color]" % [col, t.replace("[", "[lb]")]
	return "[b]%s[/b]" % s if bold else s

func wait(s: float) -> void:
	await create_timer(s).timeout

func shot(path: String) -> void:
	await process_frame
	await RenderingServer.frame_post_draw
	root.get_texture().get_image().save_png(path)
	print("saved ", path)

const GRID := [
	"               [ ∴ ]",
	"               Lounge",
	"                 │",
	"  [ ? ]╌╌╌╌╌╌╌╌[ M ]─────[   ]",
	"  Unnumbered  Hallway   Room 6",
	"                 │",
	"             ┌───┴───┐",
	"             │ @   c │─────[ ∴ ]",
	"             └───────┘     Vault",
	"               Foyer",
]

func colour_of(r: int, col: int, ch: String) -> Array:
	var here := (r >= 6 and r <= 8 and col >= 13 and col <= 21) or (r == 9 and ch != " ")
	match ch:
		"@": return [AMBER, true]
		"c": return [NPC, true]
		"M": return ["#5f7a90", false]
		"∴": return [ITEM, false]
		"?": return [DIM2, false]
		"╌": return ["#4a443a", false]
	if here:
		return [AMBER, r == 9]
	if "│─┌┐└┘┴".contains(ch):
		return [DIM, false]
	return [DIM2, false]

func map_bbcode() -> String:
	var out := []
	for r in GRID.size():
		var line: String = GRID[r]
		var s := ""
		for col in line.length():
			var ch := line[col]
			if ch == " ":
				s += " "
				continue
			var st := colour_of(r, col, ch)
			s += c(ch, st[0], st[1])
		out.append(s)
	return "\n".join(out)

func legend() -> String:
	return c("@", AMBER, true) + c(" you  ", DIM2) + c("c", NPC, true) + c(" clerk  ", DIM2) + c("M", "#5f7a90") + c(" Maya, last seen  ", DIM2) + c("∴", ITEM) + c(" things  ", DIM2) + c("?", DIM2) + c(" unexplored", DIM2)

func _initialize() -> void:
	root.size = Vector2i(1280, 800)
	main = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	root.add_child(main)
	await process_frame
	var settings = root.get_node("Settings")
	var cell = root.get_node("Cell")
	settings.screen_shader = false
	settings.changed.emit()
	# Split the world column: MAP frame on top, WORLD below.
	var cols: HBoxContainer = main.columns
	var world: TermFrame = main.world_pane
	var col := VBoxContainer.new()
	col.add_theme_constant_override("separation", 0)
	col.custom_minimum_size.x = world.custom_minimum_size.x
	var idx := world.get_index()
	cols.add_child(col)
	cols.move_child(col, idx)
	world.reparent(col)
	world.size_flags_vertical = Control.SIZE_EXPAND_FILL
	var mapf := TermFrame.new()
	mapf.title = "MAP · Foyer"
	mapf.set_metrics(cell.font, cell.font_size, cell.size)
	mapf.color = DefaultStyle.FRAME
	mapf.custom_minimum_size.y = cell.size.y * 14
	col.add_child(mapf)
	col.move_child(mapf, 0)
	var mv := VBoxContainer.new()
	mv.add_theme_constant_override("separation", 0)
	mapf.add_child(mv)
	var map := RichTextLabel.new()
	map.bbcode_enabled = true
	map.fit_content = true
	map.autowrap_mode = TextServer.AUTOWRAP_OFF
	map.size_flags_vertical = Control.SIZE_EXPAND_FILL
	map.text = map_bbcode()
	mv.add_child(map)
	var leg := RichTextLabel.new()
	leg.bbcode_enabled = true
	leg.fit_content = true
	leg.autowrap_mode = TextServer.AUTOWRAP_OFF
	leg.text = legend()
	mv.add_child(leg)
	# World log grows up from the bottom.
	var spacer := Control.new()
	spacer.size_flags_vertical = Control.SIZE_EXPAND_FILL
	main.world_log.add_child(spacer)
	main.world_log.move_child(spacer, 0)
	# Breathing room before each new command.
	main.command_log.gap_kinds = ["echo"]
	var gap := Control.new()
	gap.custom_minimum_size.y = cell.size.y
	main.command_log.add_child(gap)
	main.command_log.move_child(gap, main.prompt.get_index())

	var fake := FakeServer.new()
	fake.ambient = false
	fake.latency_ms = 120
	fake._maya_room = "hallway"
	main.use_source(fake)
	await wait(0.6)
	fake._maya()
	for cmd in ["look", "examine guest book", "talk clerk", "use bell"]:
		main.input.text = cmd
		main._on_submit(cmd)
		await wait(0.7)
	fake._chime()
	fake.message_received.emit({"stream": "world", "kind": "scenery", "text": "A draught stirs the pages of the guest book."})
	await wait(7.5)
	for ch in "ask clerk about the vault":
		main.input.insert_text_at_caret(ch)
	await wait(0.3)
	await shot(OS.get_cmdline_user_args()[0])
	quit()
