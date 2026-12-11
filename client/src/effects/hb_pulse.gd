@tool
class_name HbPulse
extends RichTextEffect
## A slow brightening pulse, for near chimes. Fades out over its lifetime.

var bbcode := "hbpulse"


func _process_custom_fx(fx: CharFXTransform) -> bool:
	var age := (Time.get_ticks_msec() - float(fx.env.get("t0", 0))) / 1000.0
	var amount := float(fx.env.get("i", 0.5)) * clampf(1.0 - age / 6.0, 0.0, 1.0)
	var wave := 0.5 + 0.5 * sin(age * TAU * 0.9 - fx.relative_index * 0.15)
	fx.color = fx.color.lightened(amount * 0.7 * wave)
	return true
