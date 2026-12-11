class_name CommandHistory
extends RefCounted
## Up and Down through earlier commands, keeping the line being typed.

var capacity := 200
var entries: Array[String] = []
var _index := -1
var _draft := ""


func push(text: String) -> void:
	reset()
	if text.strip_edges().is_empty():
		return
	if entries.is_empty() or entries[-1] != text:
		entries.append(text)
	while entries.size() > capacity:
		entries.pop_front()


## Returns the earlier command, or current when there is none.
func up(current: String) -> String:
	if entries.is_empty():
		return current
	if _index == -1:
		_draft = current
		_index = entries.size()
	_index = maxi(_index - 1, 0)
	return entries[_index]


func down(current: String) -> String:
	if _index == -1:
		return current
	_index += 1
	if _index >= entries.size():
		_index = -1
		return _draft
	return entries[_index]


func reset() -> void:
	_index = -1
	_draft = ""
