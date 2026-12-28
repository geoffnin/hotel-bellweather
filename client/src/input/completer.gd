class_name Completer
extends RefCounted
## Tab completion: verbs for the first word, then exits, visible names and
## learned topics (multi-word names too). Pressing Tab again cycles through
## the matches. suggestions() says what Tab would offer, for the line of
## suggestions under the prompt.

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


## What to show under the prompt: {items, selected}. While Tab cycles, the
## matches it cycles through, with the one on the line selected. Otherwise
## what Tab would offer for the word at the caret (selected -1), leaving out
## a word already typed in full; nothing when the line is empty.
func suggestions(line: String, caret: int, vocab: Vocabulary) -> Dictionary:
	if _i >= 0 and line == _last:
		if _matches.size() == 1:
			return {"items": [], "selected": -1}
		return {"items": _matches.map(func(m): return m.text), "selected": _i}
	var before := line.substr(0, caret)
	if before.strip_edges().is_empty():
		return {"items": [], "selected": -1}
	var found := _find(before, vocab)
	# A word already typed in full isn't offered: "l" for "l", "look".
	var typed := found.filter(func(m): return before.substr(m.start).to_lower() == str(m.text).to_lower())
	if not typed.is_empty():
		found = found.filter(func(m): return not typed.has(m))
	return {"items": found.map(func(m): return m.text), "selected": -1}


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
			# "the manager" when "manager" is offered too: one is enough.
			if _bare(tl) != tl and vocab.targets.has(_bare(tl)):
				continue
			for s in starts:
				var frag := before.substr(s).to_lower()
				if frag.is_empty() and s != word_start:
					continue
				if tl.begins_with(frag):
					out.append({"start": s, "text": str(t)})
					break
	# What is in reach before what the party only knows of, then A to Z.
	out.sort_custom(func(a, b):
		var ta: bool = vocab.targets.get(a.text) == "topic"
		var tb: bool = vocab.targets.get(b.text) == "topic"
		if ta != tb:
			return tb
		return str(a.text).naturalnocasecmp_to(str(b.text)) < 0)
	return out


static func _bare(t: String) -> String:
	for a in ["the ", "a ", "an "]:
		if t.begins_with(a):
			return t.substr(a.length())
	return t


func _result() -> Dictionary:
	var m: Dictionary = _matches[_i]
	var head := _base.substr(0, m.start)
	var text: String = head + m.text + _base.substr(_base_caret)
	_last = text
	return {"text": text, "caret": head.length() + str(m.text).length()}
