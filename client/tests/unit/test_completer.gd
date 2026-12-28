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



func test_offers_matches_with_the_first_as_gray_text():
	var c := Completer.new()
	assert_eq(c.suggestions("e", 1, vocab), {"items": ["east", "examine"], "selected": 0})
	assert_eq(c.ghost("e", 1, vocab), "ast")
	assert_eq(c.suggestions("examine g", 9, vocab).items, ["glove compartment", "guest book"])


func test_one_match_is_only_gray_text():
	var c := Completer.new()
	assert_eq(c.suggestions("examine gl", 10, vocab).items, [])
	assert_eq(c.ghost("examine gl", 10, vocab), "ove compartment")


func test_no_gray_text_unless_the_caret_is_at_the_end():
	var c := Completer.new()
	assert_eq(c.ghost("talk cl now", 7, vocab), "")


func test_up_and_down_choose_and_tab_takes_the_choice():
	var c := Completer.new()
	assert_eq(c.move(1, "e", 1, vocab), {})
	assert_eq(c.suggestions("e", 1, vocab).selected, 1)
	assert_eq(c.ghost("e", 1, vocab), "xamine")
	assert_eq(c.move(1, "e", 1, vocab), {}, "wraps around")
	assert_eq(c.ghost("e", 1, vocab), "ast")
	c.move(-1, "e", 1, vocab)
	assert_eq(c.complete("e", 1, vocab).text, "examine")


func test_up_and_down_are_free_for_history_with_one_choice():
	var c := Completer.new()
	assert_null(c.move(1, "exa", 3, vocab))
	assert_null(c.move(1, "", 0, vocab))


func test_up_and_down_step_through_the_tab_cycle():
	var c := Completer.new()
	var r := c.complete("e", 1, vocab)
	assert_eq(r.text, "east")
	assert_eq(c.suggestions(r.text, r.caret, vocab), {"items": ["east", "examine"], "selected": 0})
	r = c.move(1, r.text, r.caret, vocab)
	assert_eq(r.text, "examine")
	assert_eq(c.suggestions(r.text, r.caret, vocab).selected, 1)


func test_speech_completes_only_the_person():
	vocab.apply({"verbs": {"say": "verb.social", "ask": "verb.social", "look": "verb"},
		"targets": {"clerk": "name.npc", "clock": "item", "key": "item"}, "speech": ["say"]})
	var c := Completer.new()
	assert_eq(c.suggestions("ask c", 5, vocab).items, ["clerk", "clock"], "people first")
	assert_eq(c.ghost("say to cl", 9, vocab), "erk")
	assert_eq(c.suggestions("ask clerk about the k", 21, vocab).items, [], "what is said is free")
	assert_eq(c.ghost("ask clerk about the k", 21, vocab), "")
	assert_eq(c.ghost("say the k", 9, vocab), "")
	assert_eq(c.ghost("look at the k", 13, vocab), "ey", "other verbs complete their targets anywhere")


func test_leaves_out_a_word_typed_in_full():
	vocab.apply({"verbs": {"l": "verb", "look": "verb"}})
	var c := Completer.new()
	assert_eq(c.ghost("l", 1, vocab), "ook")
	assert_eq(c.suggestions("talk clerk", 10, vocab).items, [])
	assert_eq(c.ghost("talk clerk", 10, vocab), "")
