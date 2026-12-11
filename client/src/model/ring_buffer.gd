class_name RingBuffer
extends RefCounted
## Fixed-capacity list that drops its oldest item when full.

var capacity: int
var _items: Array = []
var _start := 0


func _init(cap: int = 2000) -> void:
	capacity = maxi(cap, 1)


func push(item: Variant) -> Variant:
	## Appends item. Returns the item that was dropped, or null.
	if _items.size() < capacity:
		_items.append(item)
		return null
	var dropped: Variant = _items[_start]
	_items[_start] = item
	_start = (_start + 1) % capacity
	return dropped


func size() -> int:
	return _items.size()


func at(i: int) -> Variant:
	return _items[(_start + i) % _items.size()]


func to_array() -> Array:
	var out := []
	for i in _items.size():
		out.append(at(i))
	return out


func clear() -> void:
	_items.clear()
	_start = 0
