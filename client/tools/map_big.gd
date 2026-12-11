extends SceneTree
## Renders the floor map alone, wide, like the reference.

func _initialize() -> void:
	root.size = Vector2i(1280, 460)
	var cell = root.get_node("Cell")
	var bg := ColorRect.new(); bg.color = DefaultStyle.BACKGROUND; bg.size = Vector2(1280, 460); root.add_child(bg)
	var f := TermFrame.new()
	f.title = "GROUND FLOOR · Foyer"
	f.position = Vector2(cell.size.x, cell.size.y * 0.5)
	f.size = Vector2(1280 - cell.size.x * 2, 460 - cell.size.y)
	f.set_metrics(cell.font, cell.font_size, cell.size)
	f.color = DefaultStyle.FRAME
	root.add_child(f)
	var mv := MapView.new()
	mv.spacing = Vector2(80, 56)
	mv.radius = 12.0
	mv.ring = 3.0
	mv.gap = 2.5
	mv.data = MapFloorDemo.build()
	f.add_child(mv)
	for i in 5: await process_frame
	await RenderingServer.frame_post_draw
	root.get_texture().get_image().save_png(OS.get_cmdline_user_args()[0])
	print("saved")
	quit()
