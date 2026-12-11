@tool
class_name HbFaint
extends RichTextEffect
## A soft flicker in and out, for distant sounds.

var bbcode := "hbfaint"


func _process_custom_fx(fx: CharFXTransform) -> bool:
	var age := (Time.get_ticks_msec() - float(fx.env.get("t0", 0))) / 1000.0
	var amount := float(fx.env.get("i", 0.5)) * clampf(1.0 - age / 6.0, 0.0, 1.0)
	var wave := 0.5 + 0.5 * sin(age * 2.2 + fx.relative_index * 0.45)
	fx.color.a *= 1.0 - amount * 0.65 * wave
	return true
