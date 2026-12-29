extends GutTest

var r: StyleResolver


func before_each():
	r = StyleResolver.new()


func test_kind_maps_to_default_style():
	assert_eq(r.message_style({"kind": "error"}).color, DefaultStyle.RULES.error.color)
	assert_eq(r.message_style({"kind": "nonsense"}).color, DefaultStyle.RULES.base.color, "unknown kinds use the base")


func test_proximity_modifier():
	var near := r.message_style({"kind": "chime", "proximity": "near"})
	var far := r.message_style({"kind": "chime", "proximity": "distant"})
	assert_true(near.get("bold", false))
	assert_eq(near.effect, "pulse")
	assert_true(far.get("italic", false))
	assert_eq(far.effect, "faint")
	assert_ne(near.color, far.color)


func test_resolution_order():
	r.set_sheet({"version": 1, "rules": {
		"chime": {"color": "#000001", "underline": true},
		"chime.near": {"color": "#000002"},
		"named": {"color": "#000004", "strike": true}}})
	var msg := {"kind": "chime", "proximity": "near"}
	var st := r.message_style(msg)
	assert_eq(st.color, "#000002", "sheet kind.modifier beats sheet kind")
	assert_true(st.underline, "sheet kind still applies")
	assert_true(st.bold, "default kind.modifier fills in")
	assert_eq(st.font, "mono", "default base fills in")
	msg.style = {"color": "#000003"}
	assert_eq(r.message_style(msg).color, "#000003", "message style beats the sheet")
	var run := r.run_style(r.message_style(msg), {"text": "x", "style": "named"})
	assert_eq(run.color, "#000004", "run style beats the message style")
	assert_true(run.strike)


func test_sheet_kind_beats_default_modifier():
	r.set_sheet({"rules": {"chime": {"color": "#123456"}}})
	assert_eq(r.message_style({"kind": "chime", "proximity": "near"}).color, "#123456")


func test_merge_is_field_by_field():
	var st := r.message_style({"kind": "chime", "proximity": "near", "style": {"color": "#ffffff"}})
	assert_eq(st.color, "#ffffff")
	assert_true(st.bold)
	assert_eq(st.effect, "pulse")


func test_named_message_style_comes_from_sheet():
	r.set_sheet({"rules": {"vault-whisper": {"color": "#b8a6e0"}}})
	assert_eq(r.message_style({"kind": "scenery", "style": "vault-whisper"}).color, "#b8a6e0")


func test_each_seat_speaks_in_its_own_voice():
	var one := r.message_style({"kind": "core", "style": "speaker.1"})
	var two := r.message_style({"kind": "core", "style": "speaker.2"})
	var narration := r.message_style({"kind": "core", "style": "observe"})
	assert_ne(one.color, two.color, "two players, two colours")
	assert_ne(one.color, narration.color, "speech stands out from narration")
	var name := r.run_style(two, {"text": "Bo", "style": "speaker.2.name"})
	assert_eq(name.color, two.color, "the name is in the speaker's colour")
	assert_true(name.get("bold", false), "and bold")
	var wrap := DefaultStyle.VOICES.size() + 1
	assert_eq(r.rule("speaker.%d" % wrap).color, one.color, "the voices repeat past the last")
	assert_eq(r.rule("speaker.x"), {}, "only numbered seats are voices")
	r.set_sheet({"rules": {"speaker.2": {"color": "#010203"}}})
	var recoloured := r.message_style({"kind": "core", "style": "speaker.2"})
	assert_eq(recoloured.color, "#010203", "a sheet can recolour a seat")
	assert_eq(r.run_style(recoloured, {"text": "Bo", "style": "speaker.2.name"}).color, "#010203", "and the name follows")


func test_unknown_properties_effects_and_fonts_are_ignored_and_logged():
	var st := r.message_style({"kind": "result", "style": {"blink": true, "font": "comic", "color": "nope", "effect": ["tremble", "explode"]}})
	assert_false(st.has("blink"))
	assert_eq(st.font, "mono")
	assert_eq(st.color, DefaultStyle.RULES.result.color)
	var code := r.to_bbcode({"kind": "result", "text": "x", "style": {"effect": ["tremble", "explode"]}})
	assert_string_contains(code, "[hbtremble")
	assert_false(code.contains("explode"))
	assert_gt(r.warnings.size(), 3)


func test_numeric_values_are_clamped():
	var code := r.to_bbcode({"kind": "result", "text": "x", "style": {"size": 50, "effect": "pulse", "intensity": 9}})
	assert_string_contains(code, "[font_size=%d]" % (r.base_font_size * 3))
	assert_string_contains(code, "i=1.000")


func test_text_is_escaped():
	var code := r.to_bbcode({"kind": "result", "text": "[b]not bold[/b] [url=x]"})
	assert_false(code.contains("[b]"))
	assert_false(code.contains("[url"))
	assert_string_contains(code, "[lb]b[rb]not bold")


func test_runs_are_escaped_and_styled():
	var code := r.to_bbcode({"kind": "speech", "runs": [
		{"text": "Maya", "style": "name.player"}, {"text": " says, "}, {"text": "\"[i]\"", "style": "speech.words"}]})
	assert_string_contains(code, DefaultStyle.RULES["name.player"].color.substr(1).to_lower())
	assert_string_contains(code, "[lb]i[rb]")


func test_plain_joins_runs():
	assert_eq(StyleResolver.plain({"runs": [{"text": "a"}, {"text": "b", "style": "x"}]}), "ab")
	assert_eq(StyleResolver.plain({"text": "hi"}), "hi")


func test_effects_off_removes_effect_tags_but_keeps_distinction():
	r.effects_enabled = false
	var near := r.to_bbcode({"kind": "chime", "proximity": "near", "text": "dong"})
	var far := r.to_bbcode({"kind": "chime", "proximity": "distant", "text": "dong"})
	assert_false(near.contains("[hb"))
	assert_false(far.contains("[hb"))
	assert_string_contains(near, "[b]")
	assert_string_contains(far, "[i]")
	assert_ne(near, far)
	assert_eq(r.effect_duration_ms({"kind": "chime", "proximity": "near"}), 0)


func test_effect_duration():
	assert_eq(r.effect_duration_ms({"kind": "chime", "proximity": "near"}), StyleResolver.EFFECT_MS.pulse)
	assert_eq(r.effect_duration_ms({"kind": "result"}), 0)
	assert_eq(r.effect_duration_ms({"kind": "result", "runs": [{"text": "x", "style": {"effect": "tremble"}}]}), StyleResolver.EFFECT_MS.tremble)
