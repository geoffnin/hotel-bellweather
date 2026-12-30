extends GutTest

var vocab: Vocabulary


func before_each():
	vocab = Vocabulary.new()
	vocab.apply({"verbs": {"examine": "verb", "east": "verb", "talk": "verb.social"},
		"targets": {"clerk": "name.npc", "glove compartment": "item", "guest book": "item", "east": "exit"},
		"acts": {"examine": ["clerk", "glove compartment", "guest book", "east"], "talk": ["clerk"]}})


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


func test_shift_tab_cycles_back():
	var c := Completer.new()
	var r := c.complete("e", 1, vocab)
	assert_eq(r.text, "east")
	r = c.complete(r.text, r.caret, vocab, true)
	assert_eq(r.text, "examine", "back from the first wraps to the last")
	r = c.complete(r.text, r.caret, vocab, true)
	assert_eq(r.text, "east")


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


func test_the_first_match_is_gray_text():
	var c := Completer.new()
	assert_eq(c.ghost("e", 1, vocab), "ast")
	assert_eq(c.ghost("examine gl", 10, vocab), "ove compartment")


func test_no_gray_text_before_a_letter_is_typed():
	var c := Completer.new()
	assert_eq(c.ghost("examine ", 8, vocab), "", "a bare verb shows nothing")
	assert_eq(c.ghost("", 0, vocab), "")
	assert_eq(c.ghost("examine g", 9, vocab), "love compartment", "one letter is enough")
	assert_eq(c.complete("examine ", 8, vocab).text, "examine clerk", "Tab still offers them")


func test_no_gray_text_unless_the_caret_is_at_the_end():
	var c := Completer.new()
	assert_eq(c.ghost("talk cl now", 7, vocab), "")


func test_only_what_the_verb_can_act_on():
	vocab.apply({"verbs": {"go": "verb", "use": "verb", "look": "verb", "shout": "verb.social"},
		"targets": {"north": "exit", "bed sheets": "item", "bell": "item.usable", "clerk": "name.npc"},
		"acts": {"go": ["north"], "use": ["bell"], "look": ["north", "bed sheets", "bell", "clerk"]},
		"speech": ["shout"]})
	var c := Completer.new()
	assert_eq(c.ghost("go n", 4, vocab), "orth")
	assert_eq(c.ghost("go b", 4, vocab), "", "no bed sheets or bell after go")
	assert_eq(c.ghost("use b", 5, vocab), "ell", "the bell, not the bed sheets")
	assert_eq(c.ghost("look b", 6, vocab), "ed sheets")
	assert_eq(c.ghost("shout c", 7, vocab), "", "nothing after a verb the server left out")


func test_speech_completes_only_someone_who_answers():
	vocab.apply({"verbs": {"say": "verb.social", "ask": "verb.social", "look": "verb"},
		"targets": {"clerk": "name.npc", "cat": "name.npc", "cara": "name.player", "clock": "item", "key": "item"},
		"acts": {"say": ["clerk"], "ask": ["clerk"], "look": ["clerk", "cat", "cara", "clock", "key"]},
		"speech": ["say"]})
	var c := Completer.new()
	assert_eq(c.ghost("ask c", 5, vocab), "lerk", "not the cat, Cara or the clock")
	assert_eq(c.complete("ask c", 5, vocab).text, "ask clerk")
	assert_eq(c.complete("ask clerk", 9, vocab).text, "ask clerk", "the only one")
	assert_eq(c.ghost("say to cl", 9, vocab), "erk")
	assert_eq(c.ghost("ask clerk about the k", 21, vocab), "", "what is said is free")
	assert_eq(c.ghost("say the k", 9, vocab), "")
	assert_eq(c.ghost("look at the k", 13, vocab), "ey", "other verbs complete their targets anywhere")


func test_leaves_out_a_word_typed_in_full():
	vocab.apply({"verbs": {"l": "verb", "look": "verb"}})
	var c := Completer.new()
	assert_eq(c.ghost("l", 1, vocab), "ook")
	assert_eq(c.ghost("talk clerk", 10, vocab), "")


func test_an_article_name_is_dropped_only_when_its_bare_name_is_offered():
	vocab.apply({"verbs": {"look": "verb"}, "targets": {"manager": "name.npc", "the manager": "name.npc", "map": "item"},
		"acts": {"look": ["manager", "the manager", "map"]}})
	var c := Completer.new()
	assert_eq(c.ghost("look th", 7, vocab), "e manager")
	var r := c.complete("look m", 6, vocab)
	assert_eq(r.text, "look manager")
	r = c.complete(r.text, r.caret, vocab)
	assert_eq(r.text, "look map")
	assert_eq(c.complete(r.text, r.caret, vocab).text, "look manager", "the manager once")


func test_tab_takes_the_offered_word_not_one_typed_in_full():
	vocab.apply({"verbs": {"l": "verb", "look": "verb"}})
	var c := Completer.new()
	assert_eq(c.complete("l", 1, vocab).text, "look")


func test_each_thing_is_offered_once_by_its_longest_name():
	vocab.apply({"verbs": {"ring": "verb"},
		"targets": {"reception bell": "item.usable", "brass bell": "item.usable", "bell": "item.usable", "book": "item"},
		"names": {"reception bell": "reception bell", "brass bell": "reception bell", "bell": "reception bell", "book": "book"},
		"acts": {"ring": ["reception bell", "brass bell", "bell", "book"]}})
	var c := Completer.new()
	var r := c.complete("ring b", 6, vocab)
	assert_eq(r.text, "ring book")
	r = c.complete(r.text, r.caret, vocab)
	assert_eq(r.text, "ring brass bell")
	assert_eq(c.complete(r.text, r.caret, vocab).text, "ring book", "one bell, not two")
	assert_eq(c.ghost("ring be", 7, vocab), "ll", "the short name when only it fits")
	assert_eq(c.ghost("ring r", 6, vocab), "eception bell")


func test_a_new_vocabulary_replaces_what_was_offered():
	vocab.apply({"verbs": {"look": "verb"}, "targets": {"bell": "item"}, "acts": {"look": ["bell"]}})
	var c := Completer.new()
	assert_eq(c.ghost("look b", 6, vocab), "ell")
	vocab.apply({"verbs": {"look": "verb"}, "targets": {"book": "item"}, "acts": {"look": ["book"]}})
	assert_eq(c.ghost("look b", 6, vocab), "ook")
	assert_eq(c.complete("look b", 6, vocab).text, "look book")


func test_spaces_before_the_verb_change_nothing():
	vocab.apply({"verbs": {"ask": "verb.social"}, "targets": {"clerk": "name.npc", "key": "item"},
		"acts": {"ask": ["clerk"]}, "speech": ["ask"]})
	var c := Completer.new()
	assert_eq(c.ghost("  ask cl", 8, vocab), "erk")
	assert_eq(c.ghost("  ask clerk about the k", 23, vocab), "", "what is said is free")
