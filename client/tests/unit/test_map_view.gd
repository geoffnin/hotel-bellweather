extends GutTest
## The map keeps a fixed zoom and follows you with a camera dead zone.

var map: MapView


func corridor(n: int, here: int) -> Dictionary:
	var nodes := {}
	var edges := []
	for i in n:
		nodes["r%d" % i] = {"at": [i, 0], "state": "visited"}
		if i > 0:
			edges.append(["r%d" % (i - 1), "r%d" % i])
	return {"nodes": nodes, "edges": edges, "here": "r%d" % here}


func before_each():
	map = MapView.new()
	map.follow_speed = 0.0
	map.size = Vector2(400, 200)
	add_child_autofree(map)
	map.size = Vector2(400, 200)


func test_first_map_centers_on_you():
	map.set_data(corridor(10, 5))
	assert_eq(map.camera, map.node_pos("r5"))


func test_moving_inside_the_dead_zone_keeps_the_camera_still():
	map.set_data(corridor(10, 5))
	var cam := map.camera
	# The dead zone is 40% of 400 px = 160 px wide, so 80 px either side;
	# one step is 36 px.
	map.set_data(corridor(10, 6))
	assert_eq(map.camera, cam)
	map.set_data(corridor(10, 7))
	assert_eq(map.camera, cam)


func test_leaving_the_dead_zone_pulls_the_camera_along():
	map.set_data(corridor(20, 5))
	var cam := map.camera
	map.set_data(corridor(20, 8))
	var p := map.node_pos("r8")
	assert_gt(map.camera.x, cam.x)
	assert_almost_eq(p.x - map.camera.x, map.size.x * map.dead_zone.x / 2.0, 0.01, "you sit on the dead zone's edge")
	assert_eq(map.camera.y, cam.y, "no vertical move for a horizontal walk")


func test_zoom_is_fixed_whatever_the_size_of_the_floor():
	map.set_data(corridor(3, 1))
	var small := map.node_pos("r2") - map.node_pos("r1")
	map.set_data(corridor(1000, 500))
	assert_eq(map.node_pos("r501") - map.node_pos("r500"), small)


func test_only_draws_what_is_in_view():
	map.set_data(corridor(1000, 500))
	map.queue_redraw()
	await wait_process_frames(2)
	assert_gt(map.drawn_nodes, 5)
	assert_lt(map.drawn_nodes, 20)


func test_camera_glides_when_following_speed_is_set():
	map.follow_speed = 10.0
	map.set_data(corridor(40, 5))
	map.set_data(corridor(40, 20))
	assert_ne(map.camera_drawn, map.camera, "starts gliding")
	await wait_seconds(1.0)
	assert_almost_eq(map.camera_drawn.x, map.camera.x, 0.5)


func test_server_colors_for_fill_and_mark():
	assert_eq(MapView._color("#d9534f", MapView.MARK), Color("#d9534f"))
	assert_eq(MapView._color(true, MapView.MARK), MapView.MARK, "true is the default red")
	assert_eq(MapView._color(null, MapView.MARK), null, "no mark unless the server sets one")
	assert_eq(MapView._color(false, MapView.MARK), null)
	assert_eq(MapView._color(null, MapView.SPECIAL, MapView.SPECIAL), MapView.SPECIAL, "special rooms default to blue")
	assert_eq(MapView._color("not a color", MapView.MARK), MapView.MARK, "unreadable falls back")


func test_locked_edges_mark_both_doorways():
	map.data = {"here": "a", "nodes": {"a": {"at": [0, 0]}, "b": {"at": [1, 0]}}, "edges": [["a", "b", "locked"]]}
	var d: Dictionary = map._doors(map.data.nodes)
	assert_eq(d.a.e, "locked")
	assert_eq(d.b.w, "locked")


func test_a_room_you_havent_entered_shows_the_way_you_know():
	map.data = {"here": "a", "nodes": {"a": {"at": [0, 0]}, "b": {"at": [1, 0], "state": "remembered"}}, "edges": [["a", "b", "fade"]]}
	var d: Dictionary = map._doors(map.data.nodes)
	assert_true(d.a.has("e"))
	assert_true(d.b.has("w"), "the doorway shows on both sides")
	assert_eq(d.b.size(), 1, "its other ways stay closed")


func test_a_named_way_is_not_a_doorway():
	map.data = {"here": "a", "nodes": {"a": {"at": [0, 0]}, "b": {"at": [1, 0]}}, "edges": [["a", "b", "named"]]}
	var d: Dictionary = map._doors(map.data.nodes)
	assert_false(d.get("a", {}).has("e"), "a window leaves the wall closed")
	assert_false(d.get("b", {}).has("w"))


func test_a_new_map_puts_the_camera_on_you():
	map.follow_speed = 10.0
	map.set_data(corridor(40, 30))
	var other := corridor(3, 0)
	other.map = "cellar"
	map.set_data(other)
	assert_eq(map.camera, map.node_pos("r0"))
	assert_eq(map.camera_drawn, map.node_pos("r0"), "no glide from the old floor's position")


func test_rooms_with_ways_off_the_map_draw():
	var d := corridor(3, 1)
	d.nodes.r0.links = [{"kind": "up"}, {"kind": "down", "locked": true}]
	d.nodes.r1.links = [{"kind": "portal"}, {"kind": "named"}]
	d.nodes.r2.links = ["up", {"kind": "unknown"}]
	map.set_data(d)
	map.queue_redraw()
	await wait_frames(2)
	assert_eq(map.drawn_nodes, 3)


func test_icons_are_a_name_from_the_set_or_any_symbol():
	assert_eq(MapView.glyph("bed"), MapView.ICONS.bed)
	assert_eq(MapView.glyph("⚗"), "⚗", "a typed symbol is drawn as is")
	assert_eq(MapView.glyph(null), "")


func test_every_default_text_icon_has_a_glyph_in_the_bundled_fonts():
	for k in MapView.ICONS:
		if MapView.ICONS[k] is Dictionary:
			continue
		var g: String = MapView.ICONS[k]
		var f := MapView.icon_font
		var ok := false
		for font in [f] + Array(f.fallbacks):
			if font.has_char(g.unicode_at(0)):
				ok = true
		assert_true(ok, "%s (%s) has a glyph" % [k, g])


func test_lift_uses_a_tintable_arrow_texture():
	var lift: Texture2D = MapView.resolve("lift")
	assert_true(lift is Texture2D)
	var img := lift.get_image()
	assert_eq(img.get_pixel(14, 40), Color.WHITE, "up arrow stem")
	assert_eq(img.get_pixel(49, 24), Color.WHITE, "down arrow stem")
	assert_eq(img.get_pixel(32, 32).a, 0.0, "arrows are separated")
	MapView.set_server_icons({"lift": "L"})
	assert_eq(MapView.resolve("lift"), "L", "a world can still override the lift icon")
	MapView.set_server_icons({})
	assert_eq(MapView.resolve("lift"), lift)


func test_padlock_fits_the_gap_on_whole_pixels():
	var glyph_size: Vector2 = MapView.svg_texture(MapView.PADLOCK_SVG, true).get_meta("base")
	assert_eq(glyph_size, MapView.PADLOCK_SIZE, "one unit of the drawing is one pixel")
	assert_true(MapView.PADLOCK_SIZE.x <= map.cluster_gap, "as wide as the gap at most")
	assert_lt(MapView.PADLOCK_SIZE.y, map.cluster_radius * map.door * 2.0)


func test_svg_icons_are_rasterised_at_the_size_they_are_drawn():
	var small := MapView._svg_mask(MapView.LIFT_SVG, 1.0, true)
	assert_eq(small.get_size(), Vector2i(11, 11), "11 screen pixels, not 64 shrunk")
	assert_eq(small.get_pixel(2, 6), Color.WHITE, "a stem pixel is solid")
	assert_eq(small.get_pixel(5, 6).a, 0.0, "the gap between the arrows is clear")
	var lock := MapView._svg_mask(MapView.PADLOCK_SVG, 1.0, true)
	var rows := []
	for y in lock.get_height():
		var row := ""
		for x in lock.get_width():
			row += "#" if lock.get_pixel(x, y).a > 0.0 else "."
		rows.append(row)
	assert_eq(rows, [".###.", ".#.#.", ".#.#.", "#####", "##.##", "##.##", "#####"], "pixel for pixel")


func test_rooms_with_icons_draw():
	var d := corridor(3, 1)
	d.nodes.r0.icon = "skull"
	d.nodes.r1.icon = "♜"
	d.nodes.r1.icon_color = "#b89cf5"
	d.nodes.r2.icon = "bed"
	d.nodes.r2.links = [{"kind": "down", "icon": "ladder"}]
	map.set_data(d)
	map.queue_redraw()
	await wait_frames(2)
	assert_eq(map.drawn_nodes, 3)


func test_icons_can_be_a_list_and_draw_overrides():
	assert_eq(MapView._list(["key", "", "skull"]), ["key", "skull"])
	assert_eq(MapView._list("bed"), ["bed"])
	assert_eq(MapView._list(null), [])
	var d := corridor(3, 1)
	d.nodes.r0.icon = ["key", "skull"]
	d.nodes.r0.links = [{"kind": "down"}]
	d.nodes.r1.draw = "ladder"
	d.nodes.r1.links = [{"kind": "up"}, {"kind": "portal"}]
	d.nodes.r2.draw = []
	d.nodes.r2.links = [{"kind": "up"}]
	map.set_data(d)
	map.queue_redraw()
	await wait_frames(2)
	assert_eq(map.drawn_nodes, 3)


func test_the_server_can_add_icons_on_connect():
	MapView.set_server_icons({"rook": "♜", "lantern": {"svg": "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'><rect x='4' y='2' width='8' height='12' fill='#f00'/></svg>"}, "bed": "B"})
	assert_eq(MapView.resolve("rook"), "♜")
	assert_true(MapView.resolve("lantern") is Texture2D, "an SVG becomes a texture")
	var img: Image = MapView.resolve("lantern").get_image()
	assert_eq(img.get_pixel(img.get_width() / 2, img.get_height() / 2), Color(1, 1, 1, 1), "drawn white so it tints")
	assert_eq(MapView.resolve("bed"), "B", "the server's icon wins over the client's")
	assert_eq(MapView.resolve("chandelier"), "?", "an unknown name shows up as a question mark")
	assert_eq(MapView.resolve("♜"), "♜")
	MapView.set_server_icons({})
	assert_eq(MapView.resolve("bed"), MapView.ICONS.bed)


func test_link_icons_replace_only_their_own_mark():
	var kinds := {}
	var g := MapView._groups({}, [{"kind": "up", "icon": "ladder"}, {"kind": "down"}], kinds)
	assert_eq(g, [["icon", "ladder", "link"], "stairs"], "the down triangle stays")
	assert_eq(kinds, {"down": false})
	kinds = {}
	g = MapView._groups({}, [{"kind": "portal", "icon": "mirror"}, {"kind": "portal", "icon": "moon", "locked": true}], kinds)
	assert_eq(g, [["icon", "mirror", "link"], ["icon", "moon", "locked"]], "two portals keep both icons")
	kinds = {}
	g = MapView._groups({"icon": "bed", "draw": ["key"]}, [{"kind": "up"}], kinds)
	assert_eq(g, [["icon", "key", "room"]], "draw replaces everything")


func test_ink_is_measured_per_glyph():
	var a := MapView.ink_rect("★", 16)
	assert_gt(a.size.x, 4.0)
	assert_lt(a.position.y, 0.0, "a star sits above the baseline")
	var b := MapView.ink_rect(MapView.ICONS.bed, 16)
	assert_gt(b.size.x, 4.0, "emoji from the fallback font are measured too")


func test_glyph_stack_says_what_a_cell_shows():
	var nodes := {"hall": {"at": [0, 0], "state": "visited", "fill": "#ffffff", "glyphs": [
		{"glyph": "box", "owner": "hall", "shape": "box"},
		{"glyph": "fill", "owner": "hall", "shape": "fill", "color": "#3a2f22"},
		{"glyph": "door-n", "owner": "hall-n", "shape": "doorway", "side": "n"},
		{"glyph": "locked-w", "owner": "hall-w", "shape": "locked", "side": "w"},
		{"glyph": "key", "owner": "key", "shape": "icon", "symbol": "key", "color": "#e0b54a"},
		{"glyph": "up-e", "owner": "hall-up", "shape": "stairs_up", "side": "e"},
	]}, "bare": {"at": [1, 1], "state": "remembered", "glyphs": []}}
	var out := MapView._glyph_nodes(nodes)
	var hall: Dictionary = out.hall
	assert_true(hall.box)
	assert_eq(hall.fill, "#3a2f22", "the fill glyph's colour, not the node's")
	assert_eq(hall.sides, {"n": true, "w": "locked"})
	assert_eq(hall.draw, [["key", "#e0b54a"]], "each icon keeps its own colour")
	assert_eq(hall.links, [{"kind": "up", "side": "e"}])
	assert_false(out.bare.box, "no box glyph, no outline")
	assert_false(out.bare.has("fill"))


func test_an_empty_room_is_a_dotted_outline():
	var out := MapView._glyph_nodes({"shaft": {"at": [0, 0], "state": "visited", "glyphs": [
		{"glyph": "shaft", "owner": "shaft", "shape": "empty"}]}})
	assert_true(out.shaft.box, "it still has an outline")
	assert_true(out.shaft.get("empty", false), "drawn dotted")
	assert_eq(out.shaft.draw, [], "with nothing inside")


func test_draws_a_glyph_map():
	map.set_data({"nodes": {"hall": {"at": [0, 0], "state": "visited", "glyphs": [
		{"glyph": "box", "owner": "hall", "shape": "box"},
		{"glyph": "locked-w", "owner": "hall-w", "shape": "locked", "side": "w"}]}},
		"edges": [], "here": "hall", "glyphs": true})
	await wait_process_frames(2)
	assert_eq(map.drawn_nodes, 1)


func test_an_uncoloured_icon_uses_the_ink_beside_a_coloured_one():
	var out := MapView._glyph_nodes({"car": {"at": [0, 0], "state": "visited", "glyphs": [
		{"glyph": "lift", "owner": "car", "shape": "icon", "symbol": "lift"},
		{"glyph": "key", "owner": "key", "shape": "icon", "symbol": "key", "color": "#e0b54a"}]}})
	var ink := Color("#efe8d4")
	var draw: Array = out.car.draw
	assert_eq(MapView._icon_tint(draw[0][1], ink), ink)
	assert_eq(MapView._icon_tint(draw[1][1], ink), Color("#e0b54a"))


func test_an_anchored_glyph_is_placed_on_its_own():
	var out := MapView._glyph_nodes({"hall": {"at": [0, 0], "state": "visited", "glyphs": [
		{"glyph": "box", "owner": "hall", "shape": "box"},
		{"glyph": "bell", "owner": "bell", "shape": "icon", "symbol": "bell", "anchor": "sw", "offset": [10, -250]},
		{"glyph": "dot", "owner": "hall", "shape": "mark", "anchor": "nw"}]}})
	var hall: Dictionary = out.hall
	assert_eq(hall.draw, [], "an anchored icon isn't in the row")
	assert_false(hall.has("mark"), "nor is an anchored mark the corner dot")
	assert_eq(hall.placed.size(), 2)
	assert_eq(hall.placed[0].anchor, "sw")
	assert_eq(hall.placed[0].offset, Vector2(10, -250), "an offset may leave the cell")
	assert_eq(hall.placed[1].kind, "mark")
