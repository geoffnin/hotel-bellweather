class_name Vocabulary
extends RefCounted
## Verbs and targets from the server's vocab message, used for live
## highlighting and tab completion. Values are style rule names.

## Verbs whose words after them are the player's own, never highlighted.
const DEFAULT_SPEECH := ["say", "shout", "whisper"]
## Until the server sends a vocabulary, completion still knows these.
const STUB_VERBS := {"look": "verb", "examine": "verb", "open": "verb", "help": "verb", "say": "verb.social"}

var verbs := {}
var targets := {}
## Each target word to the name of the thing it names.
var names := {}
var speech: Array = DEFAULT_SPEECH.duplicate()
## Counts each apply, so what was offered from an older vocabulary is
## worked out again.
var revision := 0


func _init() -> void:
	verbs = STUB_VERBS.duplicate()


func apply(msg: Dictionary) -> void:
	revision += 1
	if msg.get("verbs") is Dictionary:
		verbs = msg.verbs.duplicate()
	if msg.get("targets") is Dictionary:
		targets = msg.targets.duplicate()
		names = msg.get("names", {}).duplicate() if msg.get("names") is Dictionary else {}
	if msg.get("speech") is Array:
		speech = msg.speech.duplicate()


func verb_style(word: String) -> String:
	for v in verbs:
		if str(v).to_lower() == word.to_lower():
			return str(verbs[v])
	return ""


## Targets, longest first, so "glove compartment" beats "glove".
func targets_by_length() -> Array:
	var keys := targets.keys()
	keys.sort_custom(func(a, b): return str(a).length() > str(b).length())
	return keys
