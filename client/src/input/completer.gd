class_name Completer
extends RefCounted
## Completion of commands, as in a shell: verbs for the first word, then the
## names in reach that the verb acts on (exits, things, people; multi-word
## names too). After a verb that takes words of the player's own (say, ask,
## talk...), only the first name is completed, the person spoken to: what is
## said after it is never completed.
##
## As you type, the matches for the word at the caret are offered: the
## selected one shows as gray text after the caret (ghost()), and the line
## under the prompt lists them all. Up and Down change the selection, Tab
## takes it, and pressing Tab again cycles through the rest.

var _matches: Array = []
## The match on the line while Tab cycles, else -1.
var _i := -1
var _base := ""
var _base_caret := 0
var _last := ""
## What is offered for the line as typed, and which one is selected.
var _offer: Array = []
var _sel := 0
var _offer_line := ""
var _offer_caret := -1
var _offer_rev := -1


## Returns {text, caret} for the line after one Tab press.
func complete(line: String, caret: int, vocab: Vocabulary) -> Dictionary:
	if cycling(line):
		_i = (_i + 1) % _matches.size()
		return _result()
	_refresh_offer(line, caret, vocab)
	_base = line
	_base_caret = caret
	_matches = _find(line.substr(0, caret), vocab)
	if _matches.is_empty():
		_i = -1
		return {"text": line, "caret": caret}
	_i = clampi(_offered_index(), 0, _matches.size() - 1)
	return _result()


## Up (-1) or Down (1). While Tab cycles, puts the previous or next match on
## the line and returns {text, caret}; otherwise moves the selection among
## what is offered and returns {}. Returns null when there is nothing to
## choose between, so the key can walk the history instead.
func move(delta: int, line: String, caret: int, vocab: Vocabulary) -> Variant:
	if cycling(line):
		if _matches.size() < 2:
			return null
		_i = posmod(_i + delta, _matches.size())
		return _result()
	_refresh_offer(line, caret, vocab)
	if _offer.size() < 2:
		return null
	_sel = posmod(_sel + delta, _offer.size())
	return {}


func cycling(line: String) -> bool:
	return _i >= 0 and line == _last


func reset() -> void:
	_i = -1
	_matches = []
	_offer_caret = -1


## What to list under the prompt: {items, styles, selected}, each item's
## style from where it came, a verb or a name in reach. While Tab cycles, the
## matches it cycles through with the one on the line selected; otherwise
## what is offered for the word at the caret. Empty when there is only one
## choice: the gray text says it.
func suggestions(line: String, caret: int, vocab: Vocabulary) -> Dictionary:
	if cycling(line):
		if _matches.size() < 2:
			return {"items": [], "styles": [], "selected": -1}
		return {"items": _matches.map(func(m): return m.text), "styles": _matches.map(func(m): return m.style), "selected": _i}
	_refresh_offer(line, caret, vocab)
	if _offer.size() < 2:
		return {"items": [], "styles": [], "selected": -1}
	return {"items": _offer.map(func(m): return m.text), "styles": _offer.map(func(m): return m.style), "selected": _sel}


## The rest of the selected match after what is typed, shown in gray after
## the caret: "erk" for "talk cl". Empty unless the caret is at the end.
func ghost(line: String, caret: int, vocab: Vocabulary) -> String:
	if caret != line.length() or cycling(line):
		return ""
	_refresh_offer(line, caret, vocab)
	if _offer.is_empty():
		return ""
	var m: Dictionary = _offer[_sel]
	var typed := line.length() - int(m.start)
	return str(m.text).substr(typed)


func _refresh_offer(line: String, caret: int, vocab: Vocabulary) -> void:
	if line == _offer_line and caret == _offer_caret and vocab.revision == _offer_rev:
		return
	var keep: String = str(_offer[_sel].text) if _sel < _offer.size() else ""
	_offer_line = line
	_offer_caret = caret
	_offer_rev = vocab.revision
	var before := line.substr(0, caret)
	_offer = [] if before.strip_edges().is_empty() else _find(before, vocab)
	# A word typed in full isn't offered again: "l" for "l", "look".
	var typed := _offer.filter(func(m): return before.substr(m.start).to_lower() == str(m.text).to_lower())
	if not typed.is_empty():
		_offer = _offer.filter(func(m): return not typed.has(m))
	# Typing on keeps the selection when it still matches.
	_sel = 0
	for k in _offer.size():
		if str(_offer[k].text) == keep:
			_sel = k


func _offered_index() -> int:
	if _sel >= _offer.size():
		return 0
	var want: String = str(_offer[_sel].text)
	for k in _matches.size():
		if str(_matches[k].text) == want:
			return k
	return 0


static func _find(before: String, vocab: Vocabulary) -> Array:
	var out := []
	var word_start := before.rfind(" ") + 1
	if before.substr(0, word_start).strip_edges().is_empty():
		var prefix := before.substr(word_start).to_lower()
		for v in vocab.verbs.keys():
			if str(v).to_lower().begins_with(prefix):
				out.append({"start": word_start, "text": str(v), "style": str(vocab.verbs[v])})
	else:
		# Spaces before the verb are allowed: the server drops them.
		var lead := before.length() - before.lstrip(" ").length()
		var verb_end := before.find(" ", lead)
		var verb := before.substr(lead, verb_end - lead).to_lower()
		var starts := []
		if _takes_words(verb, vocab):
			# Only the person spoken to, right after the verb or "to".
			var s := verb_end + 1
			while s < before.length() and before[s] == " ":
				s += 1
			if before.substr(s).to_lower().begins_with("to "):
				s += 3
			starts.append(s)
		else:
			# Word starts after the verb, earliest first, so "glove com"
			# matches "glove compartment" from "glove".
			var k := verb_end + 1
			while k > 0:
				if k <= before.length() and before[k - 1] == " ":
					starts.append(k)
				k = before.find(" ", k) + 1
		for t in vocab.targets.keys():
			var tl := str(t).to_lower()
			for s in starts:
				var frag := before.substr(s).to_lower()
				if frag.is_empty() and s != word_start:
					continue
				if tl.begins_with(frag):
					out.append({"start": s, "text": str(t), "style": str(vocab.targets[t])})
					break
		# Speech goes to someone who can answer, never to the clock. Other
		# verbs that take words ("show glove to tess") offer things when
		# no one fits.
		if _takes_words(verb, vocab):
			var people := out.filter(func(m): return str(vocab.targets[m.text]).begins_with("name."))
			if not people.is_empty() or vocab.speech.has(verb):
				out = people
		out = _one_each(out, vocab)
	out.sort_custom(func(a, b): return str(a.text).naturalnocasecmp_to(str(b.text)) < 0)
	return out


## One word for each thing, so "brass bell" and "bell" don't read as two
## bells: its own name if that matches, else the longest word that does.
## Without names from the server, "the clerk" goes when "clerk" matches.
static func _one_each(found: Array, vocab: Vocabulary) -> Array:
	var best := {}
	var order := []
	for m in found:
		var tl := str(m.text).to_lower()
		var key := str(vocab.names.get(m.text, _bare(tl)))
		if not best.has(key):
			order.append(key)
		elif _rank(tl, key) <= _rank(str(best[key].text).to_lower(), key):
			continue
		best[key] = m
	return order.map(func(k): return best[k])


## The name itself first, then longer words, a word without its article
## ahead of the same word with one.
static func _rank(word: String, name: String) -> int:
	if word == name:
		return 100000
	return _bare(word).length() * 2 + (1 if _bare(word) == word else 0)


## Whether the words after a verb are the player's own: say, or a verb such
## as ask or talk that takes a person and then what is said.
static func _takes_words(verb: String, vocab: Vocabulary) -> bool:
	return vocab.speech.has(verb) or vocab.verb_style(verb) == "verb.social"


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
