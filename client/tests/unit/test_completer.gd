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
	assert_eq(c.suggestions("e", 1, vocab), {"items": ["east", "examine"], "styles": ["verb", "verb"], "selected": 0})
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
	assert_eq(c.suggestions(r.text, r.caret, vocab).items, ["east", "examine"])
	assert_eq(c.suggestions(r.text, r.caret, vocab).selected, 0)
	r = c.move(1, r.text, r.caret, vocab)
	assert_eq(r.text, "examine")
	assert_eq(c.suggestions(r.text, r.caret, vocab).selected, 1)


func test_speech_completes_only_the_person():
	vocab.apply({"verbs": {"say": "verb.social", "ask": "verb.social", "look": "verb"},
		"targets": {"clerk": "name.npc", "clock": "item", "key": "item"}, "speech": ["say"]})
	var c := Completer.new()
	assert_eq(c.ghost("ask c", 5, vocab), "lerk", "only someone who can answer, not the clock")
	assert_eq(c.suggestions("ask c", 5, vocab).items, [], "the clock is not offered")
	assert_eq(c.ghost("say to cl", 9, vocab), "erk")
	assert_eq(c.suggestions("ask clerk about the k", 21, vocab).items, [], "what is said is free")
	assert_eq(c.ghost("ask clerk about the k", 21, vocab), "")
	assert_eq(c.ghost("say the k", 9, vocab), "")
	assert_eq(c.ghost("look at the k", 13, vocab), "ey", "other verbs complete their targets anywhere")
	assert_eq(c.ghost("ask k", 5, vocab), "ey", "a thing when no one fits")
	assert_eq(c.ghost("say k", 5, vocab), "", "but never after say")


func test_leaves_out_a_word_typed_in_full():
	vocab.apply({"verbs": {"l": "verb", "look": "verb"}})
	var c := Completer.new()
	assert_eq(c.ghost("l", 1, vocab), "ook")
	assert_eq(c.suggestions("talk clerk", 10, vocab).items, [])
	assert_eq(c.ghost("talk clerk", 10, vocab), "")


func test_each_word_keeps_the_style_of_where_it_came_from():
	var c := Completer.new()
	var s := c.suggestions("examine ", 8, vocab)
	assert_eq(s.styles[s.items.find("east")], "exit", "east the exit, not the verb")
	assert_eq(c.suggestions("e", 1, vocab).styles, ["verb", "verb"])


func test_an_article_name_is_dropped_only_when_its_bare_name_is_offered():
	vocab.apply({"verbs": {"look": "verb"}, "targets": {"manager": "name.npc", "the manager": "name.npc", "map": "item"}})
	var c := Completer.new()
	assert_eq(c.ghost("look th", 7, vocab), "e manager")
	assert_eq(c.suggestions("look m", 6, vocab).items, ["manager", "map"])


func test_tab_takes_the_offered_word_not_one_typed_in_full():
	vocab.apply({"verbs": {"l": "verb", "look": "verb"}})
	var c := Completer.new()
	assert_eq(c.complete("l", 1, vocab).text, "look")


func test_each_thing_is_offered_once_by_its_longest_name():
	vocab.apply({"verbs": {"ring": "verb"},
		"targets": {"reception bell": "item.usable", "brass bell": "item.usable", "bell": "item.usable", "book": "item"},
		"names": {"reception bell": "reception bell", "brass bell": "reception bell", "bell": "reception bell", "book": "book"}})
	var c := Completer.new()
	assert_eq(c.suggestions("ring b", 6, vocab).items, ["book", "brass bell"], "one bell, not two")
	assert_eq(c.ghost("ring be", 7, vocab), "ll", "the short name when only it fits")
	assert_eq(c.ghost("ring r", 6, vocab), "eception bell")


func test_a_new_vocabulary_replaces_what_was_offered():
	vocab.apply({"verbs": {"look": "verb"}, "targets": {"bell": "item"}})
	var c := Completer.new()
	assert_eq(c.ghost("look b", 6, vocab), "ell")
	vocab.apply({"verbs": {"look": "verb"}, "targets": {"book": "item"}})
	assert_eq(c.ghost("look b", 6, vocab), "ook")
	assert_eq(c.complete("look b", 6, vocab).text, "look book")


func test_spaces_before_the_verb_change_nothing():
	vocab.apply({"verbs": {"ask": "verb.social"}, "targets": {"clerk": "name.npc", "key": "item"}, "speech": ["ask"]})
	var c := Completer.new()
	assert_eq(c.ghost("  ask cl", 8, vocab), "erk")
	assert_eq(c.ghost("  ask clerk about the k", 23, vocab), "", "what is said is free")
