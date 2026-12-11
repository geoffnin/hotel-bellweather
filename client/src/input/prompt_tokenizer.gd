class_name PromptTokenizer
extends RefCounted
## Splits a typed line into verb, targets and free text, as styled runs.
## The same runs feed the live prompt and the frozen echo.


static func tokenize(line: String, vocab: Vocabulary) -> Array:
	var runs := []
	var n := line.length()
	var i := 0
	# Leading spaces.
	while i < n and line[i] == " ":
		i += 1
	_add(runs, line.substr(0, i), "")
	if i >= n:
		return runs
	var end := line.find(" ", i)
	if end == -1:
		end = n
	var verb := line.substr(i, end - i)
	var vstyle := vocab.verb_style(verb)
	_add(runs, verb, vstyle)
	i = end
	if vstyle != "" and vocab.speech.has(verb.to_lower()):
		_add(runs, line.substr(i), "")
		return runs
	var lower := line.to_lower()
	var targets := vocab.targets_by_length()
	while i < n:
		if line[i] == " ":
			_add(runs, " ", "")
			i += 1
			continue
		var matched := ""
		for t in targets:
			var tl := str(t).to_lower()
			if lower.substr(i, tl.length()) == tl and _boundary(line, i + tl.length()):
				matched = str(t)
				break
		if matched != "":
			_add(runs, line.substr(i, matched.length()), str(vocab.targets[matched]))
			i += matched.length()
		else:
			var e := line.find(" ", i)
			if e == -1:
				e = n
			_add(runs, line.substr(i, e - i), "")
			i = e
	return runs


static func _boundary(line: String, at: int) -> bool:
	if at >= line.length():
		return true
	return not (line[at].is_valid_identifier() or line[at].is_valid_int())


## Appends a run, merging plain text into the previous plain run.
static func _add(runs: Array, text: String, style: String) -> void:
	if text.is_empty():
		return
	if style == "" and not runs.is_empty() and not runs[-1].has("style"):
		runs[-1].text += text
		return
	var r := {"text": text}
	if style != "":
		r.style = style
	runs.append(r)
