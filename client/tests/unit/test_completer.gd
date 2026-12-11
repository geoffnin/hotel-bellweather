extends GutTest

var vocab: Vocabulary


func before_each():
	vocab = Vocabulary.new()
	vocab.apply({"verbs": {"examine": "verb", "east": "verb", "talk": "verb.social"},
		"targets": {"clerk": "name.npc", "glove compartment": "item", "guest book": "item", "east": "exit"}})


func test_completes_first_word_from_verbs():
	var c := Completer.new()
	assert_eq(c.complete("exa", 3, vocab), {"text": "examine", "caret": 7})


func test_cycles_through_matches():
	var c := Completer.new()
	var r := c.complete("e", 1, vocab)
	assert_eq(r.text, "east")
	r = c.complete(r.text, r.caret, vocab)
	assert_eq(r.text, "examine")
	r = c.complete(r.text, r.caret, vocab)
	assert_eq(r.text, "east", "wraps around")


func test_completes_targets_after_verb():
	var c := Completer.new()
	assert_eq(c.complete("talk cl", 7, vocab).text, "talk clerk")


func test_completes_multi_word_targets():
	var c := Completer.new()
	assert_eq(c.complete("examine glove com", 17, vocab).text, "examine glove compartment")


func test_keeps_text_after_caret():
	var c := Completer.new()
	assert_eq(c.complete("talk cl now", 7, vocab), {"text": "talk clerk now", "caret": 10})


func test_no_match_leaves_line():
	var c := Completer.new()
	assert_eq(c.complete("xyz", 3, vocab), {"text": "xyz", "caret": 3})


func test_stub_verbs_before_any_vocab():
	var c := Completer.new()
	assert_eq(c.complete("hel", 3, Vocabulary.new()).text, "help")
