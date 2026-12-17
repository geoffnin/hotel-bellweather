extends RefCounted
## A small reader and writer for protobuf text format, enough for the update
## files in proto/bellweather/client/v1/updates.proto: strings, integers,
## booleans, nested messages, repeated fields and comments.
##
## Frozen: the updater loads this before any pack, so a pack can't replace it.
## Change it only with a new client download.

## Parses `text` into a Dictionary. Fields named in `repeated` are Arrays
## (absent when empty); any other field keeps its last value. Returns null on
## a syntax error.
static func parse(text: String, repeated: Array = []) -> Variant:
	var toks = _tokenize(text.to_utf8_buffer())
	if toks == null:
		return null
	var pos := [0]
	var msg = _message(toks, pos, "", repeated)
	if msg == null or pos[0] != toks.size():
		return null
	return msg


## Writes a Dictionary as text format: Arrays become repeated fields and
## Dictionaries nested messages. Null values are left out.
static func write(msg: Dictionary, indent := "") -> String:
	var out := ""
	for key in msg:
		var values = msg[key] if msg[key] is Array else [msg[key]]
		for v in values:
			if v == null:
				continue
			if v is Dictionary:
				out += "%s%s {\n%s%s}\n" % [indent, key, write(v, indent + "  "), indent]
			else:
				out += "%s%s: %s\n" % [indent, key, _scalar(v)]
	return out


static func _scalar(v: Variant) -> String:
	if v is bool:
		return "true" if v else "false"
	if v is int:
		return str(v)
	return "\"%s\"" % String(v).c_escape()


# Tokens are [kind, value]: kind is "id", "str", "num" or a punctuation mark.
static func _tokenize(b: PackedByteArray) -> Variant:
	var toks := []
	var i := 0
	var n := b.size()
	while i < n:
		var c := b[i]
		if c == 0x23: # '#': comment to end of line
			while i < n and b[i] != 0x0a:
				i += 1
		elif c in [0x20, 0x09, 0x0a, 0x0d]: # whitespace
			i += 1
		elif c == 0x2c or c == 0x3b: # ',' and ';' separate fields and list items
			if toks.size() > 0 and toks[-1][0] == "str":
				toks[-1][2] = false
			i += 1
		elif c in [0x3a, 0x7b, 0x7d, 0x3c, 0x3e, 0x5b, 0x5d]: # : { } < > [ ]
			toks.append([char(c), null])
			i += 1
		elif c == 0x22 or c == 0x27: # quoted string
			var s := PackedByteArray()
			i += 1
			while true:
				if i >= n:
					return null
				var d := b[i]
				if d == c:
					i += 1
					break
				if d == 0x5c: # backslash escape
					i += 1
					if i >= n:
						return null
					var e := b[i]
					match e:
						0x6e: s.append(0x0a); i += 1 # n
						0x74: s.append(0x09); i += 1 # t
						0x72: s.append(0x0d); i += 1 # r
						0x78: # xHH
							var hex := b.slice(i + 1, i + 3).get_string_from_ascii()
							if not hex.is_valid_hex_number():
								return null
							s.append(hex.hex_to_int())
							i += 3
						_:
							if e >= 0x30 and e <= 0x37: # \NNN octal
								var v := 0
								var k := 0
								while k < 3 and i < n and b[i] >= 0x30 and b[i] <= 0x37:
									v = v * 8 + (b[i] - 0x30)
									i += 1
									k += 1
								s.append(v & 0xff)
							else: # \" \' \\ and anything else: the character itself
								s.append(e)
								i += 1
				else:
					s.append(d)
					i += 1
			# Adjacent strings concatenate.
			if toks.size() > 0 and toks[-1][0] == "str" and toks[-1][2]:
				toks[-1][1] += s.get_string_from_utf8()
			else:
				toks.append(["str", s.get_string_from_utf8(), true])
		else:
			var start := i
			while i < n and not (b[i] in [0x20, 0x09, 0x0a, 0x0d, 0x2c, 0x3b, 0x3a, 0x7b, 0x7d, 0x3c, 0x3e, 0x5b, 0x5d, 0x22, 0x27, 0x23]):
				i += 1
			var word := b.slice(start, i).get_string_from_utf8()
			if word.is_valid_int():
				toks.append(["num", word.to_int()])
			elif word.is_valid_float():
				toks.append(["num", word.to_float()])
			else:
				toks.append(["id", word])
	return toks


static func _message(toks: Array, pos: Array, close: String, repeated: Array) -> Variant:
	var msg := {}
	while pos[0] < toks.size():
		var t: Array = toks[pos[0]]
		if t[0] == close:
			return msg
		if t[0] != "id":
			return null
		var key: String = t[1]
		pos[0] += 1
		var has_colon: bool = pos[0] < toks.size() and toks[pos[0]][0] == ":"
		if has_colon:
			pos[0] += 1
		if pos[0] >= toks.size():
			return null
		# Only a message value may leave out the colon.
		if not has_colon and not (toks[pos[0]][0] in ["{", "<"]):
			return null
		var values := []
		if toks[pos[0]][0] == "[":
			pos[0] += 1
			while pos[0] < toks.size() and toks[pos[0]][0] != "]":
				var v = _value(toks, pos, repeated)
				if v == null:
					return null
				values.append(v)
			if pos[0] >= toks.size():
				return null
			pos[0] += 1
		else:
			var v = _value(toks, pos, repeated)
			if v == null:
				return null
			values.append(v)
		if key in repeated:
			if not msg.has(key):
				msg[key] = []
			msg[key].append_array(values)
		elif values.size() > 0:
			msg[key] = values[-1]
	return msg if close == "" else null


static func _value(toks: Array, pos: Array, repeated: Array) -> Variant:
	var t: Array = toks[pos[0]]
	pos[0] += 1
	match t[0]:
		"str", "num":
			return t[1]
		"id":
			if t[1] == "true" or t[1] == "True" or t[1] == "t":
				return true
			if t[1] == "false" or t[1] == "False" or t[1] == "f":
				return false
			return t[1] # an enum name
		"{", "<":
			var inner = _message(toks, pos, "}" if t[0] == "{" else ">", repeated)
			if inner == null:
				return null
			pos[0] += 1
			return inner
	return null
