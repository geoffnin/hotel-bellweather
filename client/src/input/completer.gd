class_name Completer
extends RefCounted
## Tab completion: verbs for the first word, then exits and visible names
## (multi-word names too). Pressing Tab again cycles through the matches.

var _matches: Array = []
var _i := -1
var _base := ""
var _base_caret := 0
var _last := ""


## Returns {text, caret} for the line after one Tab press.
func complete(line: String, caret: int, vocab: Vocabulary) -> Dictionary:
	if _i >= 0 and line == _last:
		_i = (_i + 1) % _matches.size()
		return _result()
	_base = line
	_base_caret = caret
	_matches = _find(line.substr(0, caret), vocab)
	if _matches.is_empty():
		_i = -1
		return {"text": line, "caret": caret}
	_i = 0
	return _result()


func reset() -> void:
	_i = -1
	_matches = []


static func _find(before: String, vocab: Vocabulary) -> Array:
	var out := []
	var word_start := before.rfind(" ") + 1
	if before.substr(0, word_start).strip_edges().is_empty():
		var prefix := before.substr(word_start).to_lower()
		for v in vocab.verbs.keys():
			if str(v).to_lower().begins_with(prefix):
				out.append({"start": word_start, "text": str(v)})
	else:
		# Word starts after the verb, earliest first, so "glove com" matches
		# "glove compartment" from "glove".
		var starts := []
		var k := before.find(" ") + 1
		while k > 0:
			if k <= before.length() and (k == 0 or before[k - 1] == " "):
				starts.append(k)
			k = before.find(" ", k) + 1
		for t in vocab.targets.keys():
			var tl := str(t).to_lower()
			for s in starts:
				var frag := before.substr(s).to_lower()
				if frag.is_empty() and s != word_start:
					continue
				if tl.begins_with(frag):
					out.append({"start": s, "text": str(t)})
					break
	out.sort_custom(func(a, b): return str(a.text).naturalnocasecmp_to(str(b.text)) < 0)
	return out


func _result() -> Dictionary:
	var m: Dictionary = _matches[_i]
	var head := _base.substr(0, m.start)
	var text: String = head + m.text + _base.substr(_base_caret)
	_last = text
	return {"text": text, "caret": head.length() + str(m.text).length()}
