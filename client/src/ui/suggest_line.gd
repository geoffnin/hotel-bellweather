class_name SuggestLine
extends RichTextLabel
## The line under the prompt: what Tab would complete the word at the
## caret to, filtered as you type, each in its own style (a verb, an exit, a
## thing, a topic). While Tab cycles, the one on the prompt is shown
## inverted. Hidden when there is nothing to offer.

## At most this many; the rest are counted.
const MAX_SHOWN := 8

var resolver: StyleResolver


func _init() -> void:
	name = "SuggestLine"
	bbcode_enabled = true
	fit_content = true
	scroll_active = false
	focus_mode = Control.FOCUS_NONE
	mouse_filter = Control.MOUSE_FILTER_IGNORE
	autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	size_flags_horizontal = Control.SIZE_EXPAND_FILL
	visible = false


## items are the words offered; selected is the one Tab put on the line,
## or -1. styles maps a word (lower case) to its style rule name.
func show_items(items: Array, selected: int, styles: Dictionary) -> void:
	visible = not items.is_empty() and resolver != null
	if not visible:
		text = ""
		return
	var first := 0
	if selected >= MAX_SHOWN:
		first = selected - MAX_SHOWN + 1
	var parts := PackedStringArray()
	for i in range(first, mini(items.size(), first + MAX_SHOWN)):
		parts.append(_item(str(items[i]), i == selected, str(styles.get(str(items[i]).to_lower(), ""))))
	var out := "   ".join(parts)
	var rest := items.size() - first - parts.size()
	if rest > 0:
		out += _faint("   +%d more" % rest)
	if first > 0:
		out = _faint("…   ") + out
	# Indented under the typed text, wrapped lines too.
	text = "[indent]%s[/indent]" % out


func _item(word: String, selected: bool, style: String) -> String:
	var st := resolver.run_style(resolver.message_style({"kind": "result"}), {"style": style})
	if not selected:
		return resolver.to_bbcode({"kind": "result", "runs": [{"text": word, "style": st}]}, false)
	var fg := Color.html(str(st.get("color"))) if Color.html_is_valid(str(st.get("color", ""))) else DefaultStyle.FOREGROUND
	return "[bgcolor=#%s][color=#%s]%s[/color][/bgcolor]" % [fg.to_html(false), DefaultStyle.BACKGROUND.to_html(false), StyleResolver.escape(word)]


func _faint(t: String) -> String:
	return "[color=#%s]%s[/color]" % [Color(DefaultStyle.FOREGROUND, 0.45).to_html(true), StyleResolver.escape(t)]
