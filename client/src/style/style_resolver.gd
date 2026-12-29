class_name StyleResolver
extends RefCounted
## Turns messages into BBCode. Resolution order, highest first: run style,
## message style, the sheet's kind.modifier rule, its kind rule, the default
## for that kind, then the default base. Properties merge field by field.
## The client builds every tag itself; message text is always escaped.

const PROPS := ["font", "size", "color", "bg", "bold", "italic", "underline", "strike", "dim", "effect", "intensity"]
const EFFECTS := ["pulse", "faint", "tremble", "arrive"]
## How long each effect stays on a line before the line settles to plain text.
const EFFECT_MS := {"pulse": 6000, "faint": 6000, "tremble": 2500, "arrive": 700}
const FONTS := {
	"mono": "",
	"mono-bold": "res://fonts/JetBrainsMonoNL-Bold.ttf",
}
const MIN_SIZE := 0.5
const MAX_SIZE := 3.0

var sheet_version := 0
var warnings: Array[String] = []
var effects_enabled := true
var effects_intensity := 1.0
var base_font_size := 17
var _sheet := {}
var _warned := {}


func set_sheet(sheet: Dictionary) -> void:
	var rules: Variant = sheet.get("rules", {})
	_sheet = rules if rules is Dictionary else {}
	sheet_version = int(sheet.get("version", 0))


## Looks up a named rule: the sheet's rule laid over the default one.
func rule(name: String) -> Dictionary:
	var out := {}
	_merge(out, DefaultStyle.RULES.get(name, DefaultStyle.voice(name)))
	_merge(out, _sheet.get(name, {}))
	return out


func message_style(msg: Dictionary) -> Dictionary:
	var kind := str(msg.get("kind", ""))
	var mods: Array[String] = []
	if msg.has("proximity"):
		mods.append(str(msg.proximity))
	if msg.get("pending", false):
		mods.append("pending")
	var out := {}
	# Default layers, then the sheet's, so a sheet's kind rule beats a
	# default kind.modifier rule.
	_merge(out, DefaultStyle.RULES.base)
	_merge(out, _sheet.get("base", {}))
	_merge(out, DefaultStyle.RULES.get(kind, {}))
	for m in mods:
		_merge(out, DefaultStyle.RULES.get(kind + "." + m, {}))
	_merge(out, _sheet.get(kind, {}))
	for m in mods:
		_merge(out, _sheet.get(kind + "." + m, {}))
	_merge(out, _style_value(msg.get("style")))
	return out


func run_style(msg_style: Dictionary, run: Dictionary) -> Dictionary:
	var out := msg_style.duplicate()
	_merge(out, _style_value(run.get("style")))
	return out


## Plain text of a message: what logs and tests compare.
static func plain(msg: Dictionary) -> String:
	if msg.has("runs") and msg.runs is Array:
		var s := ""
		for r in msg.runs:
			if r is Dictionary:
				s += str(r.get("text", ""))
		return s
	return str(msg.get("text", ""))


## BBCode for one message. With effects false, effect tags are left out.
func to_bbcode(msg: Dictionary, effects := true, now_ms := -1) -> String:
	if now_ms < 0:
		now_ms = Time.get_ticks_msec()
	var use_fx := effects and effects_enabled and effects_intensity > 0.0
	var ms := message_style(msg)
	var out := ""
	var runs: Array = msg.runs if msg.get("runs") is Array else [{"text": str(msg.get("text", ""))}]
	for r in runs:
		if not r is Dictionary:
			continue
		out += _wrap(escape(str(r.get("text", ""))), run_style(ms, r), use_fx, now_ms)
	return out


## The effects a message would show, for timing when it settles.
func effect_duration_ms(msg: Dictionary) -> int:
	if not effects_enabled or effects_intensity <= 0.0:
		return 0
	var ms := message_style(msg)
	var longest := 0
	var styles: Array = [ms]
	if msg.get("runs") is Array:
		for r in msg.runs:
			if r is Dictionary:
				styles.append(run_style(ms, r))
	for st in styles:
		for e in _effects(st):
			longest = maxi(longest, EFFECT_MS.get(e.name, 0))
	return longest


static func escape(text: String) -> String:
	var out := ""
	for ch in text:
		if ch == "[":
			out += "[lb]"
		elif ch == "]":
			out += "[rb]"
		else:
			out += ch
	return out


func _wrap(text: String, st: Dictionary, use_fx: bool, now_ms: int) -> String:
	if text.is_empty():
		return ""
	var open := ""
	var close := ""
	var color := _color(st.get("color"), DefaultStyle.FOREGROUND)
	if st.get("dim", false):
		color = color.lerp(DefaultStyle.BACKGROUND, 0.45)
	open += "[color=#%s]" % color.to_html(color.a < 1.0)
	close = "[/color]" + close
	if st.has("bg"):
		var bg := _color(st.bg, Color.TRANSPARENT)
		if bg.a > 0.0:
			open += "[bgcolor=#%s]" % bg.to_html(true)
			close = "[/bgcolor]" + close
	var size := clampf(float(st.get("size", 1.0)), MIN_SIZE, MAX_SIZE)
	if not is_equal_approx(size, 1.0):
		open += "[font_size=%d]" % roundi(base_font_size * size)
		close = "[/font_size]" + close
	var font := str(st.get("font", "mono"))
	if FONTS.has(font) and FONTS[font] != "":
		open += "[font=%s]" % FONTS[font]
		close = "[/font]" + close
	for pair in [["bold", "b"], ["italic", "i"], ["underline", "u"], ["strike", "s"]]:
		if st.get(pair[0], false):
			open += "[%s]" % pair[1]
			close = "[/%s]" % pair[1] + close
	if use_fx:
		for e in _effects(st):
			var tag: String = "hb" + str(e.name)
			var amount := clampf(e.intensity * effects_intensity, 0.0, 1.0)
			open += "[%s t0=%d i=%.3f n=%d]" % [tag, now_ms, amount, text.length()]
			close = "[/%s]" % tag + close
	return open + text + close


func _effects(st: Dictionary) -> Array:
	var out := []
	var raw: Variant = st.get("effect")
	if raw == null:
		return out
	var default_i := clampf(float(st.get("intensity", 0.5)), 0.0, 1.0)
	var items: Array = raw if raw is Array else [raw]
	for item in items:
		var name := ""
		var amount := default_i
		if item is String:
			name = item
		elif item is Dictionary:
			name = str(item.get("name", ""))
			amount = clampf(float(item.get("intensity", default_i)), 0.0, 1.0)
		if EFFECTS.has(name):
			out.append({"name": name, "intensity": amount})
		else:
			_warn("unknown effect %s" % str(item))
	return out


func _style_value(v: Variant) -> Dictionary:
	if v is String:
		return rule(v)
	if v is Dictionary:
		return v
	return {}


func _merge(into: Dictionary, src: Variant) -> void:
	if not src is Dictionary:
		return
	for k in src:
		if not PROPS.has(k):
			_warn("unknown style property %s" % k)
			continue
		var v: Variant = src[k]
		match k:
			"size", "intensity":
				if not (v is float or v is int):
					_warn("bad %s %s" % [k, str(v)])
					continue
			"color", "bg":
				if not (v is String and Color.html_is_valid(v)):
					_warn("bad %s %s" % [k, str(v)])
					continue
			"font":
				if not FONTS.has(str(v)):
					_warn("unknown font %s" % str(v))
					continue
		into[k] = v


func _color(v: Variant, fallback: Color) -> Color:
	if v is String and Color.html_is_valid(v):
		return Color.html(v)
	return fallback


func _warn(text: String) -> void:
	if _warned.has(text):
		return
	_warned[text] = true
	warnings.append(text)
	print("style: ", text)
