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


func test_suggests_what_tab_would_offer_as_you_type():
	var c := Completer.new()
	assert_eq(c.suggestions("e", 1, vocab), {"items": ["east", "examine"], "selected": -1})
	assert_eq(c.suggestions("examine g", 9, vocab).items, ["glove compartment", "guest book"])
	assert_eq(c.suggestions("examine gl", 10, vocab).items, ["glove compartment"])


func test_suggests_topics_from_the_vocab():
	vocab.apply({"targets": {"clerk": "name.npc", "manager": "topic", "the manager": "topic", "lounge": "topic"}})
	var c := Completer.new()
	assert_eq(c.suggestions("talk clerk about the man", 24, vocab).items, ["manager"])


func test_suggests_nothing_for_an_empty_line_or_a_finished_word():
	var c := Completer.new()
	assert_eq(c.suggestions("", 0, vocab).items, [])
	assert_eq(c.suggestions("talk clerk", 10, vocab).items, [])


func test_suggestions_follow_the_tab_cycle():
	var c := Completer.new()
	var r := c.complete("e", 1, vocab)
	assert_eq(c.suggestions(r.text, r.caret, vocab), {"items": ["east", "examine"], "selected": 0})
	r = c.complete(r.text, r.caret, vocab)
	assert_eq(c.suggestions(r.text, r.caret, vocab).selected, 1)
	assert_eq(c.suggestions(r.text + "x", r.caret + 1, vocab).selected, -1, "typing ends the cycle")


func test_suggests_what_is_in_reach_before_topics():
	vocab.apply({"targets": {"clerk": "name.npc", "manager": "topic", "map": "item"}})
	var c := Completer.new()
	assert_eq(c.suggestions("look m", 6, vocab).items, ["map", "manager"])


func test_leaves_out_a_word_typed_in_full():
	vocab.apply({"verbs": {"l": "verb", "look": "verb"}})
	var c := Completer.new()
	assert_eq(c.suggestions("l", 1, vocab).items, ["look"])
