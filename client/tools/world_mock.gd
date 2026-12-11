extends SceneTree
## Mockups of the world stream: the same few minutes of play written three
## ways into the world pane, for picking a direction. Not shipped.
##   xvfb-run -a -s "-screen 0 1280x800x24" godot --rendering-driver opengl3 \
##     --audio-driver Dummy --script res://tools/world_mock.gd -- OUT_DIR

var main: Control
var out_dir := "user://world_mock"
var cols := 60

const R := DefaultStyle.RULES

## What you perceived, oldest first. `far` is how many rooms away (0 = here).
const LOG := [
	{"t": "arrive", "room": "Foyer", "desc": "A grandfather clock stands beside a worn reception desk.", "extra": "The clerk watches the door."},
	{"t": "scenery", "text": "The grandfather clock ticks, unhurried."},
	{"t": "speech", "far": 1, "who": "Maya", "verb": "shouts", "words": "The wallpaper in the hallway changes when you're not looking."},
	{"t": "event", "far": 1, "text": "Somewhere down the hallway, wood groans and a door settles into the wall."},
	{"t": "chime", "text": "The grandfather clock strikes. The chime shakes the floorboards."},
	{"t": "arrive", "room": "Hallway", "desc": "Faded wallpaper runs between numbered doors.", "extra": "Maya is here."},
	{"t": "speech", "who": "Maya", "verb": "says", "words": "Over here. I think I found something."},
	{"t": "scenery", "text": "A light flickers above room 6."},
	{"t": "move", "who": "Maya", "text": "leaves, heading south."},
	{"t": "chime", "far": 2, "text": "Far off, through the walls, a clock chimes."},
]


func _initialize() -> void:
	var args := OS.get_cmdline_user_args()
	if args.size() > 0:
		out_dir = args[0]
	DirAccess.make_dir_recursive_absolute(out_dir)
	root.size = Vector2i(1280, 800)
	var settings := root.get_node("Settings")
	settings.screen_shader = false
	main = load("res://main.tscn").instantiate()
	main.use_saved_settings = false
	main.autostart = false
	root.add_child(main)
	var fake := FakeServer.new()
	fake.ambient = false
	fake.latency_ms = 0
	main.use_source(fake)
	await create_timer(0.5).timeout
	for cmd in ["look", "examine guest book", "use bell", "north", "examine wallpaper"]:
		main.input.text = cmd
		main._on_submit(cmd)
		await create_timer(0.2).timeout
	cols = root.get_node("Cell").px_to_cols(main.world_log.size.x) - 1
	for v in ["quiet", "thread"]:
		main.world_log.history.add_theme_constant_override("table_v_separation", 0 if v == "thread" else 4)
		_show(call(v))
		await create_timer(0.5).timeout
		await _shot("world-" + v)
	quit()


func _show(code: String) -> void:
	var h: RichTextLabel = main.world_log.history
	h.clear()
	h.append_text(code)
	h.visible = true
	main.world_log._history_empty = false
	main.world_log.recent.visible = false
	main.world_log._queue_fit()


func _shot(file: String) -> void:
	await process_frame
	await RenderingServer.frame_post_draw
	root.get_texture().get_image().save_png(out_dir.path_join(file + ".png"))
	print("saved ", file)


## A styled span from the default sheet, with optional alpha and overrides.
func s(text: String, rule: String, alpha := 1.0, extra := {}) -> String:
	var st: Dictionary = R.get(rule, {}).duplicate()
	st.merge(extra, true)
	var c := Color(str(st.get("color", "#d6ccb4")))
	if st.get("dim", false):
		c = c.darkened(0.3)
	c.a = alpha
	var out := "[color=#%s]%s[/color]" % [c.to_html(true), StyleResolver.escape(text)]
	if st.get("bold", false):
		out = "[b]%s[/b]" % out
	if st.get("italic", false):
		out = "[i]%s[/i]" % out
	return out


func _speech(e: Dictionary, a := 1.0) -> String:
	return s(e.who, "name.player", a) + s(" %s, " % e.verb, "speech", a) + s("\"%s\"" % e.words, "speech.words", a)


## A: each room you enter opens a chapter under a ruled heading. Exits are
## left to the room pane. Sounds and events get a beat of space around them.
func chapters() -> String:
	var out := PackedStringArray()
	for e in LOG:
		var far: int = e.get("far", 0)
		match e.t:
			"arrive":
				out.append("")
				var head := "── %s " % e.room
				out.append(s("── ", "room", 0.5) + s(e.room + " ", "room.title") + s("─".repeat(maxi(cols - head.length(), 3)), "room", 0.25))
				out.append(s(e.desc, "room"))
				out.append(s(e.extra, "scenery"))
				out.append("")
			"scenery":
				out.append(s(e.text, "scenery"))
			"speech":
				out.append((s("far off · ", "system", 0.7) if far else "") + _speech(e, 0.7 if far else 1.0))
			"event":
				out.append("")
				out.append(s(e.text, "event"))
				out.append("")
			"chime":
				var rule := "chime.distant" if far else "chime.near"
				out.append(s(e.text, rule))
			"move":
				out.append(s(e.who, "name.player") + s(" " + e.text, "observe"))
	return "\n".join(out)


## B: a narrow gutter marks what kind of thing reached you, so the column
## scans at a glance; text hangs clear of it when it wraps.
func gutter() -> String:
	var glyph := {"arrive": ["▸", "#f3d48b"], "scenery": ["·", "#7d7462"], "speech": ["❝", "#8fd0c0"],
		"event": ["!", "#e8a0a0"], "chime": ["♪", "#e0b85a"], "move": ["→", "#9cc4e4"]}
	var out := "[table=2]"
	for e in LOG:
		var far: int = e.get("far", 0)
		var g: Array = glyph[e.t]
		var body := ""
		match e.t:
			"arrive":
				body = s(e.room, "room.title") + "\n" + s(e.desc + " ", "room") + s(e.extra, "scenery")
			"scenery":
				body = s(e.text, "scenery")
			"speech":
				body = _speech(e, 0.65 if far else 1.0)
			"event":
				body = s(e.text, "event")
			"chime":
				body = s(e.text, "chime.distant" if far else "chime.near")
			"move":
				body = s(e.who, "name.player") + s(" " + e.text, "observe")
		var gap := "[cell] [/cell][cell] [/cell]" if e.t in ["arrive", "event"] else ""
		out += gap + "[cell][color=%s]%s[/color]  [/cell][cell expand=1]%s[/cell]" % [g[1], g[0], body]
	return out + "[/table]"


## C: distance is indentation (here at the margin, a room away indented,
## further still more), every entry gets air, and older lines fade.
func distance() -> String:
	var out := PackedStringArray()
	var n := LOG.size()
	for i in n:
		var e: Dictionary = LOG[i]
		var far: int = e.get("far", 0)
		var a := lerpf(0.35, 1.0, float(i + 1) / n)
		var line := ""
		match e.t:
			"arrive":
				var spaced := " ".join(e.room.to_upper().split(""))
				line = s(spaced, "room.title", a) + "\n" + s(e.desc, "room", a)
			"scenery":
				line = s(e.text, "scenery", a)
			"speech":
				line = _speech(e, a)
			"event":
				line = s(e.text, "event", a)
			"chime":
				line = s(e.text, "chime.distant" if far else "chime.near", a)
			"move":
				line = s(e.who, "name.player", a) + s(" " + e.text, "observe", a)
		for k in far:
			line = "[indent]%s[/indent]" % line
		if i > 0:
			out.append("")
		out.append(line)
	return "\n".join(out)


## The body of an entry as [bbcode, plain text], for the gutter variants.
func _body(e: Dictionary) -> Array:
	var far: int = e.get("far", 0)
	match e.t:
		"arrive":
			return [s(e.desc + " ", "room") + s(e.extra, "scenery"), e.desc + " " + e.extra]
		"scenery":
			return [s(e.text, "scenery"), e.text]
		"speech":
			return [_speech(e, 0.65 if far else 1.0), "%s %s, \"%s\"" % [e.who, e.verb, e.words]]
		"event":
			return [s(e.text, "event"), e.text]
		"chime":
			return [s(e.text, "chime.distant" if far else "chime.near"), e.text]
		"move":
			return [s(e.who, "name.player") + s(" " + e.text, "observe"), e.who + " " + e.text]
	return ["", ""]


## Rows a paragraph takes when word-wrapped to w columns.
func _rows(text: String, w: int) -> int:
	var rows := 1
	var x := 0
	for word in text.split(" "):
		var n := word.length()
		if x > 0 and x + 1 + n > w:
			rows += 1
			x = n
		else:
			x += (1 if x > 0 else 0) + n
	return rows


const QUIET_GLYPH := {"arrive": ["▸", "#f3d48b"], "speech": ["❝", "#8fd0c0"], "event": ["!", "#e8a0a0"], "chime": ["♪", "#e0b85a"]}


## Subdued gutter: a faint mark only where the kind of message changes, and
## never for background (scenery, comings and goings).
func quiet() -> String:
	var out := "[table=2]"
	var last := ""
	for e in LOG:
		var b := _body(e)
		var mark := ""
		if QUIET_GLYPH.has(e.t) and e.t != last:
			var g: Array = QUIET_GLYPH[e.t]
			var c := Color(g[1])
			c.a = 0.45
			mark = "[color=#%s]%s[/color]" % [c.to_html(true), g[0]]
		last = e.t
		if e.t == "arrive":
			out += "[cell] [/cell][cell] [/cell]" if out != "[table=2]" else ""
			out += "[cell]%s  [/cell][cell expand=1]%s[/cell]" % [mark, s(e.room, "room.title")]
			mark = ""
		out += "[cell]%s [/cell][cell expand=1]%s[/cell]" % [mark if mark != "" else " ", b[0]]
	return out + "[/table]"


## Thread line: each room you enter is a thread. A ring (like the map's)
## starts it, and a thin line runs down the gutter beside everything you
## perceived there. Speech, events and sounds sit on the line as small marks.
func thread() -> String:
	var line_c := Color("#5d5546")
	var rows := PackedStringArray()
	var out := "[table=2]"
	var arrivals := 0
	for e in LOG:
		if e.t == "arrive":
			arrivals += 1
	var seen := 0
	for e in LOG:
		var b := _body(e)
		var n := _rows(b[1], cols - 3)
		var bar := "[color=#%s]│[/color]" % line_c.to_html(false)
		if e.t == "arrive":
			seen += 1
			if seen > 1:
				out += "[cell] [/cell][cell] [/cell]"
			var ring := "[color=#f0b429]●[/color]" if seen == arrivals else "[color=#efe8d4]○[/color]"
			out += "[cell]%s [/cell][cell expand=1]%s[/cell]" % [ring, s(e.room, "room.title")]
			out += "[cell]%s[/cell][cell expand=1]%s[/cell]" % ["\n".join(PackedStringArray([bar]).duplicate() if n == 1 else _repeat(bar, n)), b[0]]
			continue
		var head := bar
		if QUIET_GLYPH.has(e.t):
			var g: Array = QUIET_GLYPH[e.t]
			var c := Color(g[1])
			c.a = 0.6 if e.get("far", 0) else 0.9
			head = "[color=#%s]%s[/color]" % [c.to_html(true), g[0]]
		var cells := _repeat(bar, n)
		cells[0] = head
		out += "[cell]%s[/cell][cell expand=1]%s[/cell]" % ["\n".join(cells), b[0]]
	return out + "[/table]"


func _repeat(t: String, n: int) -> PackedStringArray:
	var a := PackedStringArray()
	for i in n:
		a.append(t)
	return a
