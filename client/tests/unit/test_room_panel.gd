extends GutTest

var panel: RoomPanel


func before_each():
	panel = RoomPanel.new()
	panel.resolver = StyleResolver.new()
	add_child_autofree(panel)
	panel.size = Vector2(900, 300)


func info() -> Dictionary:
	return {"type": "room", "name": "Foyer",
		"exits": [{"dir": "north", "to": "Hallway"}, {"dir": "east"}],
		"people": [{"name": "the clerk"}],
		"things": [{"name": "guest book"}, {"name": "reception bell", "usable": true}],
		"party": [{"name": "You", "self": true, "where": "Foyer"},
			{"name": "Maya", "where": "Hallway", "seen_s": 125},
			{"name": "Sam", "online": false}]}


func test_lists_exits_people_things_and_party():
	panel.show_info(info())
	var t := panel.get_parsed_text()
	assert_string_contains(t, "Exits   north → Hallway")
	assert_string_contains(t, "        east")
	assert_string_contains(t, "People  ● the clerk")
	assert_string_contains(t, "Things  reception bell")
	assert_string_contains(t, "guest book")
	assert_string_contains(t, "Party   Maya Hallway, 2m")
	assert_string_contains(t, "Sam  away")


func test_usable_things_come_first():
	panel.show_info(info())
	var t := panel.get_parsed_text()
	assert_lt(t.find("reception bell"), t.find("guest book"))


func test_party_leaves_you_out():
	panel.show_info(info())
	assert_false(panel.get_parsed_text().contains("You"))


func test_empty_sections_are_left_out():
	panel.show_info({"name": "Vault", "exits": [{"dir": "west"}]})
	var t := panel.get_parsed_text()
	assert_false(t.contains("People"))
	assert_false(t.contains("Things"))
	assert_false(t.contains("Party"))


func test_long_names_are_shortened_not_wrapped():
	panel.size = Vector2(200, 300)
	panel.show_info({"exits": [{"dir": "east", "to": "The very long unnumbered corridor"}]})
	var line: String = panel.get_parsed_text().split("\n")[0]
	assert_true(line.ends_with("…"))
	assert_eq(panel.get_line_count(), 1)


func test_text_is_escaped():
	panel.show_info({"people": [{"name": "[b]Eve[/b]"}]})
	assert_string_contains(panel.get_parsed_text(), "[b]Eve[/b]")


func test_ago():
	assert_eq(RoomPanel._ago(5), "5s")
	assert_eq(RoomPanel._ago(125), "2m")
	assert_eq(RoomPanel._ago(7300), "2h")
