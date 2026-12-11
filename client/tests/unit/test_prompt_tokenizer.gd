extends GutTest

var vocab: Vocabulary


func before_each():
	vocab = Vocabulary.new()
	vocab.apply({"verbs": {"talk": "verb.social", "say": "verb.social", "examine": "verb"},
		"targets": {"Maya": "name.player", "clerk": "name.npc", "glove": "item", "glove compartment": "item"}})


func _plain(runs: Array) -> String:
	return StyleResolver.plain({"runs": runs})


func test_verb_and_target():
	var runs := PromptTokenizer.tokenize("talk Maya", vocab)
	assert_eq(runs, [{"text": "talk", "style": "verb.social"}, {"text": " "}, {"text": "Maya", "style": "name.player"}])


func test_targets_match_case_insensitively_and_keep_typed_case():
	var runs := PromptTokenizer.tokenize("talk maya", vocab)
	assert_eq(runs[2], {"text": "maya", "style": "name.player"})


func test_longest_target_wins():
	var runs := PromptTokenizer.tokenize("examine glove compartment now", vocab)
	assert_eq(runs[2], {"text": "glove compartment", "style": "item"})
	assert_eq(runs[3], {"text": " now"})


func test_target_needs_a_word_boundary():
	var runs := PromptTokenizer.tokenize("examine gloves", vocab)
	assert_eq(runs, [{"text": "examine", "style": "verb"}, {"text": " gloves"}])


func test_unknown_verb_stays_plain():
	var runs := PromptTokenizer.tokenize("dance with Maya", vocab)
	assert_eq(runs[0], {"text": "dance with "})
	assert_eq(runs[1], {"text": "Maya", "style": "name.player"})


func test_speech_words_are_plain():
	var runs := PromptTokenizer.tokenize("say Maya, look at the clerk", vocab)
	assert_eq(runs, [{"text": "say", "style": "verb.social"}, {"text": " Maya, look at the clerk"}])


func test_runs_join_back_to_the_line():
	for line in ["", "   ", "  talk  Maya  ", "examine glove compartment", "say [b]hi[/b]"]:
		assert_eq(_plain(PromptTokenizer.tokenize(line, vocab)), line)
