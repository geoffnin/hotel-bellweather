extends Node
## Player settings. Applied after the server's styles, so they always win.
## Saved to user://settings.cfg by the main scene; tests use the defaults.

signal changed

const PATH := "user://settings.cfg"
const MIN_TEXT_SIZE := 10
const MAX_TEXT_SIZE := 40

var effects_enabled := true
## Scales every text effect, 0 (none) to 1 (as styled).
var effects_intensity := 1.0
var screen_shader := true
## 0 to 1. Pending decision: default strength of the screen shader.
var screen_intensity := 0.6
var text_size := 17
## Sound effects, and their loudness from 0 (silent) to 1.
var sound_enabled := true
var sound_volume := 0.3
## The name you logged in with on the terminal last time.
var player_name := ""


func set_value(key: String, value: Variant) -> void:
	match key:
		"effects_enabled": effects_enabled = bool(value)
		"effects_intensity": effects_intensity = clampf(float(value), 0.0, 1.0)
		"screen_shader": screen_shader = bool(value)
		"screen_intensity": screen_intensity = clampf(float(value), 0.0, 1.0)
		"text_size": text_size = clampi(int(value), MIN_TEXT_SIZE, MAX_TEXT_SIZE)
		"sound_enabled": sound_enabled = bool(value)
		"sound_volume": sound_volume = snappedf(clampf(float(value), 0.0, 1.0), 0.1)
		"player_name": player_name = str(value).strip_edges().left(32)
		_:
			push_warning("unknown setting %s" % key)
			return
	changed.emit()


func load_from_disk() -> void:
	var cfg := ConfigFile.new()
	if cfg.load(PATH) != OK:
		return
	for key in ["effects_enabled", "effects_intensity", "screen_shader", "screen_intensity", "text_size", "sound_enabled", "sound_volume", "player_name"]:
		if cfg.has_section_key("client", key):
			set(key, cfg.get_value("client", key))
	text_size = clampi(text_size, MIN_TEXT_SIZE, MAX_TEXT_SIZE)
	sound_volume = clampf(float(sound_volume), 0.0, 1.0)
	player_name = str(player_name).strip_edges().left(32)
	changed.emit()


func save_to_disk() -> void:
	var cfg := ConfigFile.new()
	for key in ["effects_enabled", "effects_intensity", "screen_shader", "screen_intensity", "text_size", "sound_enabled", "sound_volume", "player_name"]:
		cfg.set_value("client", key, get(key))
	cfg.save(PATH)
