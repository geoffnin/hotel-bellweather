class_name StreamView
extends VBoxContainer
## Renders one stream's message list. Two labels, so the long history is
## only ever appended to:
##   History  settled lines, plain colored text, append-only. It scrolls by
##            itself and never uses fit_content, which would re-lay-out the
##            whole history on every line.
##   Recent   the last few lines while they still have effects or a pending
##            echo. Small, so it is cheap to redraw.
## A line moves from Recent to History once it settles. History is sized to
## its content until the pane is full, so the prompt sits right under the
## last line, as in a terminal.

## Kinds that pulse the pane's frame when they arrive.
signal attention(msg: Dictionary)

const EFFECTS := [preload("res://src/effects/hb_pulse.gd"), preload("res://src/effects/hb_faint.gd"), preload("res://src/effects/hb_tremble.gd"), preload("res://src/effects/hb_arrive.gd")]

var max_paragraphs := 2000
## History may run this far past max_paragraphs before it is trimmed in one go.
## Trimming rebuilds the label once (about 90 ms for 2,000 lines), which is far
## cheaper than remove_paragraph(0) for every line.
var trim_chunk := 250
## Lines that may wait in Recent before the oldest is forced to settle.
var max_recent := 24
var resolver: StyleResolver
## Line arrival effect on new lines.
var arrival := true
## Kinds that get a blank line before them, such as each new command echo.
var gap_kinds: Array = []
## New lines appear at the bottom and older ones move up, like a log.
var bottom_up := false:
	set(v):
		bottom_up = v
		_spacer.visible = v

## A faint mark in a left gutter for these kinds, shown only where the kind
## changes from the line before. Empty means no gutter. Each mark is colored
## by the style rule "gutter.<kind>".
var gutter: Dictionary = {}

var _spacer := Control.new()
var _last_kind := ""

var history: RichTextLabel
var recent: RichTextLabel
var _recent: Array = []
## Settled messages shown in History, oldest first, for trimming.
var _settled: Array = []
var _history_empty := true
var _fit_queued := false


func _init() -> void:
	add_theme_constant_override("separation", 0)
	mouse_filter = Control.MOUSE_FILTER_IGNORE
	_spacer.name = "Spacer"
	_spacer.size_flags_vertical = Control.SIZE_EXPAND_FILL
	_spacer.mouse_filter = Control.MOUSE_FILTER_IGNORE
	_spacer.visible = false
	add_child(_spacer)
	history = _make_label("History")
	history.fit_content = false
	history.scroll_active = true
	history.scroll_following = true
	history.visible = false
	_hide_scroll_bar(history.get_v_scroll_bar())
	recent = _make_label("Recent")
	recent.visible = false
	resized.connect(_queue_fit)
	# History gets what the others leave, so fit again whenever one of them
	# grows, shrinks, shows or hides: Recent once its new text is laid out,
	# the prompt and the suggestion line below it as you type. Otherwise the
	# pane runs past the bottom of the screen until the next line arrives.
	child_entered_tree.connect(_watch)


func _enter_tree() -> void:
	var p := get_parent()
	if p is Control and not p.resized.is_connected(_queue_fit):
		p.resized.connect(_queue_fit)


func _watch(child: Node) -> void:
	if child == history or not child is Control:
		return
	for sig in [child.minimum_size_changed, child.visibility_changed]:
		if not sig.is_connected(_queue_fit):
			sig.connect(_queue_fit)


func _make_label(label_name: String) -> RichTextLabel:
	var l := RichTextLabel.new()
	l.name = label_name
	l.bbcode_enabled = true
	l.fit_content = true
	l.scroll_active = false
	l.selection_enabled = false
	l.focus_mode = Control.FOCUS_NONE
	l.mouse_filter = Control.MOUSE_FILTER_PASS
	l.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	l.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	for fx in EFFECTS:
		l.install_effect(fx.new())
	add_child(l)
	return l


func _hide_scroll_bar(bar: VScrollBar) -> void:
	var empty := StyleBoxEmpty.new()
	for box in ["scroll", "scroll_focus", "grabber", "grabber_highlight", "grabber_pressed"]:
		bar.add_theme_stylebox_override(box, empty)
	for icon in ["increment", "increment_highlight", "increment_pressed", "decrement", "decrement_highlight", "decrement_pressed"]:
		bar.add_theme_icon_override(icon, ImageTexture.new())
	bar.modulate.a = 0.0


## Scrolls History by a page; dir is -1 (up) or 1 (down).
func page(dir: int) -> void:
	var bar := history.get_v_scroll_bar()
	bar.value += dir * history.size.y * 0.9


func add(msg: Dictionary) -> void:
	_mark(msg)
	var now := Time.get_ticks_msec()
	var fx_ms := resolver.effect_duration_ms(msg)
	if arrival and resolver.effects_enabled:
		fx_ms = maxi(fx_ms, StyleResolver.EFFECT_MS.arrive)
	if fx_ms == 0 and not msg.get("pending", false) and _recent.is_empty():
		_append_history(msg)
		return
	_recent.append({"msg": msg, "t0": now, "until": now + fx_ms})
	while _recent.size() > max_recent:
		_append_history(_recent.pop_front().msg)
	_render_recent()
	var data: Variant = msg.get("data")
	if msg.kind == "event" or (data is Dictionary and data.get("near", false)):
		attention.emit(msg)


## A message in the list changed, such as a pending echo getting its reply.
func refresh(msg: Dictionary) -> void:
	for e in _recent:
		if e.msg.seq == msg.seq:
			_render_recent()
			settle()
			return


## Moves lines that are done from Recent into History, oldest first.
func settle(now := -1) -> void:
	if now < 0:
		now = Time.get_ticks_msec()
	var moved := false
	while not _recent.is_empty():
		var e: Dictionary = _recent[0]
		if e.until > now or e.msg.get("pending", false):
			break
		_recent.pop_front()
		_append_history(e.msg)
		moved = true
	if moved:
		_render_recent()


## Re-renders everything from the model, after a restyle or a text size change.
func rebuild(messages: Array) -> void:
	_recent.clear()
	_last_kind = ""
	for m in messages:
		_mark(m)
	var settled := []
	for m in messages:
		if m.get("pending", false):
			_recent.append({"msg": m, "t0": 0, "until": 0})
		else:
			settled.append(m)
	_rebuild_history(settled)
	_render_recent()


func plain_text() -> String:
	# From the messages, not the label, so gutter marks and table layout
	# stay out of it.
	var parts := []
	if not _history_empty:
		for m in _settled:
			parts.append(_gap(m) + StyleResolver.plain(m))
	for e in _recent:
		parts.append(_gap(e.msg) + StyleResolver.plain(e.msg))
	return "\n".join(parts)


func recent_count() -> int:
	return _recent.size()


func _process(_delta: float) -> void:
	if not _recent.is_empty():
		settle()


func _append_history(msg: Dictionary) -> void:
	var code := _gap(msg) + _line(msg, resolver.to_bbcode(msg, false))
	history.append_text(code if _history_empty else "\n" + code)
	_history_empty = false
	history.visible = true
	_settled.append(msg)
	if history.get_paragraph_count() > max_paragraphs + trim_chunk:
		_rebuild_history(_settled)
	_queue_fit()


## Replaces History with the newest messages that fit in max_paragraphs.
func _rebuild_history(messages: Array) -> void:
	var keep := []
	var paras := 0
	for i in range(messages.size() - 1, -1, -1):
		var m: Dictionary = messages[i]
		paras += StyleResolver.plain(m).count("\n") + 1 + _gap(m).length()
		if paras > max_paragraphs:
			break
		keep.append(m)
	keep.reverse()
	_settled = keep
	var parts := PackedStringArray()
	for m in keep:
		parts.append(_gap(m) + _line(m, resolver.to_bbcode(m, false)))
	history.clear()
	history.append_text("\n".join(parts))
	_history_empty = keep.is_empty()
	history.visible = not _history_empty
	_queue_fit()


## Decides a message's gutter mark once, when it arrives, from the kind of
## the message before it.
func _mark(msg: Dictionary) -> void:
	if gutter.is_empty():
		return
	var kind := str(msg.get("kind", ""))
	msg["_mark"] = gutter[kind] if gutter.has(kind) and kind != _last_kind else ""
	_last_kind = kind


## Puts a line beside its gutter mark, so wrapped text hangs clear of it.
func _line(msg: Dictionary, code: String) -> String:
	if gutter.is_empty():
		return code
	var mark := str(msg.get("_mark", ""))
	if mark != "":
		var c := Color.from_string(str(resolver.rule("gutter." + str(msg.get("kind", ""))).get("color", "")), DefaultStyle.FRAME)
		mark = "[color=#%s]%s[/color]" % [c.to_html(c.a < 1.0), StyleResolver.escape(mark)]
	else:
		mark = " "
	return "[table=2][cell]%s [/cell][cell expand=1]%s[/cell][/table]" % [mark, code]


func _gap(msg: Dictionary) -> String:
	return "\n" if gap_kinds.has(msg.get("kind")) else ""


func _queue_fit() -> void:
	if not _fit_queued:
		_fit_queued = true
		_fit.call_deferred()


## The height the pane gives this view. Not size.y: once the lines below
## History grow, the view's minimum runs past the pane and size.y with it,
## so History would never shrink back.
func _height() -> float:
	var p := get_parent()
	if p != null and p.has_method("inner_rect"):
		return p.inner_rect().size.y
	return size.y


## History takes the height of its content, up to what the pane has left
## after Recent and anything below it (the prompt).
func _fit() -> void:
	_fit_queued = false
	var others := 0.0
	for c in get_children():
		if c != history and c != _spacer and c is Control and c.visible:
			others += c.get_combined_minimum_size().y
	var room := maxf(_height() - others, 0.0)
	var want: float = 0.0 if _history_empty else float(history.get_content_height())
	history.custom_minimum_size.y = minf(want, room)


func _render_recent() -> void:
	_queue_fit()
	recent.visible = not _recent.is_empty()
	if _recent.is_empty():
		recent.text = ""
		return
	var parts := PackedStringArray()
	var now := Time.get_ticks_msec()
	for e in _recent:
		var live: bool = e.until > now
		var code := resolver.to_bbcode(e.msg, live, e.t0)
		if live and arrival and resolver.effects_enabled and now - e.t0 < StyleResolver.EFFECT_MS.arrive:
			var n := StyleResolver.plain(e.msg).length()
			code = "[hbarrive t0=%d i=%.2f n=%d]%s[/hbarrive]" % [e.t0, resolver.effects_intensity, n, code]
		parts.append(_gap(e.msg) + _line(e.msg, code))
	recent.text = "\n".join(parts)
