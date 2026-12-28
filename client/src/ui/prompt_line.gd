class_name PromptLine
extends RichTextLabel
## The live prompt: "> ", the typed text with live highlighting, and a block
## cursor drawn in inverted colors. It only draws; InputCapture owns the keys.

var resolver: StyleResolver
var blink_on := true
var window_focused := true
var _text := ""
var _caret := 0
var _runs: Array = []
## The rest of a suggested completion, drawn in gray after the caret.
var _ghost := ""


func _init() -> void:
	name = "PromptLine"
	bbcode_enabled = true
	fit_content = true
	scroll_active = false
	focus_mode = Control.FOCUS_NONE
	mouse_filter = Control.MOUSE_FILTER_PASS
	autowrap_mode = TextServer.AUTOWRAP_ARBITRARY
	size_flags_horizontal = Control.SIZE_EXPAND_FILL


func show_line(line: String, caret: int, runs: Array, ghost := "") -> void:
	_text = line
	_caret = clampi(caret, 0, line.length())
	_runs = runs
	_ghost = ghost if _caret == line.length() else ""
	_render()


func set_blink(on: bool) -> void:
	if on != blink_on:
		blink_on = on
		_render()


func set_window_focused(on: bool) -> void:
	window_focused = on
	_render()


func _render() -> void:
	if resolver == null:
		return
	var base := resolver.message_style({"kind": "echo"})
	var out := resolver.to_bbcode({"kind": "prompt", "text": "> "}, false)
	var pos := 0
	var runs := _runs if not _runs.is_empty() else [{"text": _text}]
	for r in runs:
		var t: String = r.text
		var st := resolver.run_style(resolver.message_style({"kind": "result"}), r)
		if _caret >= pos and _caret < pos + t.length():
			var k := _caret - pos
			out += _span(t.substr(0, k), st)
			out += _cursor(t[k], st)
			out += _span(t.substr(k + 1), st)
		else:
			out += _span(t, st)
		pos += t.length()
	if _caret >= _text.length():
		if _ghost.is_empty():
			out += _cursor(" ", base)
		else:
			# The cursor sits on the first suggested letter; the rest is gray.
			var gray := {"color": "#%s" % Color(DefaultStyle.FOREGROUND, 0.4).to_html(true)}
			out += _cursor(_ghost[0], base)
			out += _span(_ghost.substr(1), gray)
	text = out


func _span(t: String, st: Dictionary) -> String:
	return resolver.to_bbcode({"kind": "result", "runs": [{"text": t, "style": st}]}, false)


func _cursor(ch: String, st: Dictionary) -> String:
	var fg := Color.html(str(st.get("color", "#d6ccb4"))) if Color.html_is_valid(str(st.get("color", ""))) else DefaultStyle.FOREGROUND
	var shown := StyleResolver.escape(ch)
	if not window_focused:
		# Hollow cursor: a faint block with an underline.
		return "[bgcolor=#%s][u]%s[/u][/bgcolor]" % [Color(fg, 0.25).to_html(true), shown]
	if not blink_on:
		return "[color=#%s]%s[/color]" % [fg.to_html(false), shown]
	return "[bgcolor=#%s][color=#%s]%s[/color][/bgcolor]" % [fg.to_html(false), DefaultStyle.BACKGROUND.to_html(false), shown]
