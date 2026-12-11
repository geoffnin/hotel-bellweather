@tool
class_name HbArrive
extends RichTextEffect
## Line arrival: a quick typewriter reveal with a brief brightness.

var bbcode := "hbarrive"


func _process_custom_fx(fx: CharFXTransform) -> bool:
	var age := Time.get_ticks_msec() - float(fx.env.get("t0", 0))
	var n := maxf(float(fx.env.get("n", 1)), 1.0)
	# The whole line shows within 350 ms, at no less than 120 characters a second.
	var per_char := minf(350.0 / n, 1000.0 / 120.0)
	var at := fx.relative_index * per_char
	if age < at:
		fx.visible = false
		return true
	var glow := clampf(1.0 - (age - at) / 450.0, 0.0, 1.0) * float(fx.env.get("i", 1.0))
	fx.color = fx.color.lightened(glow * 0.6)
	return true
