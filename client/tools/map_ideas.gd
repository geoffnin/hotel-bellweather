extends SceneTree

const AMBER := "#f0c95e"
const NPC := "#d7a6c8"
const DIM := "#5d5546"
const DIM2 := "#857c68"
const ITEM := "#e3b27a"
const FG := "#d6ccb4"

const SHEET := [
	"#ROOMS FULL OF THINGS",
	"",
	"  A  One mark        B  A count          C  Item glyphs (up to 3)",
	"",
	"     [ @ c ∴ ]          [ @ c 4 ]          [ @ c ⌐ ¤ ♪ ]",
	"       Foyer              Foyer              Foyer",
	"",
	"%  A: 'there is stuff here'; look lists it. B: how many things you've",
	"%  seen, so a crowded room stands out. C: a few glyphs by kind (key,",
	"%  money, sound); busy rooms fall back to a count.",
	"",
	"#BIG ROOMS MADE OF SEVERAL SPACES",
	"",
	"  A  One wide room                   B  Linked bays",
	"",
	"     ┌─────────────────┐                [ @ ]┈┈[   ]┈┈[ c ]",
	"     │ @            c  │                   Ballroom: west · mid · east",
	"     │                 │─────[   ]",
	"     └───────┬─────────┘",
	"             │   Ballroom",
	"",
	"%  A: one shape sized to the room, with exits on whichever side they",
	"%  really are, and you see where in the room people stand.",
	"%  B: each space is its own small room joined by dotted links, so",
	"%  moving between them reads like moving.",
	"",
	"  C  Zoom in: on the hotel map a big room is one bracket [ Ballroom ].",
	"%     Step inside and the map pane switches to that room's own grid.",
]

func c(t: String, col: String, bold := false) -> String:
	var s := "[color=%s]%s[/color]" % [col, t.replace("[", "[lb]")]
	return "[b]%s[/b]" % s if bold else s

func line_code(line: String) -> String:
	if line.begins_with("#"):
		return c(line.substr(1), AMBER, true)
	if line.begins_with("%"):
		return c(line.substr(1), "#a39a86")
	var s := ""
	var opt := RegEx.new(); opt.compile("^  ([ABC])  ")
	for i in line.length():
		var ch := line[i]
		var col := DIM2
		var b := false
		if ch == "@": col = AMBER; b = true
		elif ch == "c" and (i + 1 >= line.length() or line[i + 1] == " ") and i > 0 and line[i - 1] == " ": col = NPC; b = true
		elif "∴⌐¤♪0123456789".contains(ch): col = ITEM
		elif "│─┌┐└┘┬┴┈".contains(ch): col = DIM
		if "ABC".contains(ch) and i + 2 < line.length() and line.substr(i + 1, 2) == "  " and (i == 0 or line[i - 1] == " "): col = AMBER; b = true
		if ch == "3" and line.contains("up to"): col = DIM2
		s += c(ch, col, b) if ch != " " else " "
	# Option titles in brighter text.
	return s

func _initialize() -> void:
	root.size = Vector2i(1280, 800)
	var cell = root.get_node("Cell")
	var bg := ColorRect.new(); bg.color = DefaultStyle.BACKGROUND; bg.size = Vector2(1280, 800); root.add_child(bg)
	var f := TermFrame.new()
	f.title = "MAP IDEAS"
	f.position = Vector2(cell.size.x, cell.size.y * 0.5)
	f.size = Vector2(1280 - cell.size.x * 2, 800 - cell.size.y)
	f.set_metrics(cell.font, cell.font_size, cell.size)
	f.color = DefaultStyle.FRAME
	root.add_child(f)
	var l := RichTextLabel.new()
	l.bbcode_enabled = true
	l.autowrap_mode = TextServer.AUTOWRAP_OFF
	l.add_theme_font_override("normal_font", cell.FONTS.regular)
	l.add_theme_font_override("bold_font", cell.FONTS.bold)
	l.add_theme_font_size_override("normal_font_size", cell.font_size)
	l.add_theme_font_size_override("bold_font_size", cell.font_size)
	l.add_theme_constant_override("line_separation", 0)
	var out := []
	for line in SHEET: out.append(line_code(line))
	l.text = "\n".join(out)
	f.add_child(l)
	for i in 5: await process_frame
	await RenderingServer.frame_post_draw
	root.get_texture().get_image().save_png(OS.get_cmdline_user_args()[0])
	print("saved")
	quit()
