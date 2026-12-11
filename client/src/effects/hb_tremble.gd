@tool
class_name HbTremble
extends RichTextEffect
## Shaking letters that calm down, for a triggered event.

var bbcode := "hbtremble"


func _process_custom_fx(fx: CharFXTransform) -> bool:
	var age := (Time.get_ticks_msec() - float(fx.env.get("t0", 0))) / 1000.0
	var amount := float(fx.env.get("i", 0.5)) * clampf(1.0 - age / 2.5, 0.0, 1.0)
	var i := float(fx.relative_index)
	fx.offset += Vector2(sin(age * 41.0 + i * 1.7), cos(age * 37.0 + i * 2.3)) * amount * 2.5
	return true
