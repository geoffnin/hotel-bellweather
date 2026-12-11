extends GutTest


func test_up_and_down_walk_history_and_restore_draft():
	var h := CommandHistory.new()
	h.push("look")
	h.push("north")
	assert_eq(h.up("exa"), "north")
	assert_eq(h.up("north"), "look")
	assert_eq(h.up("look"), "look", "stops at the oldest")
	assert_eq(h.down("look"), "north")
	assert_eq(h.down("north"), "exa", "returns the line being typed")


func test_skips_blank_and_repeated_lines():
	var h := CommandHistory.new()
	h.push("look")
	h.push("look")
	h.push("   ")
	assert_eq(h.entries, ["look"] as Array[String])


func test_capacity():
	var h := CommandHistory.new()
	h.capacity = 3
	for i in 5:
		h.push("c%d" % i)
	assert_eq(h.entries, ["c2", "c3", "c4"] as Array[String])


func test_down_without_up_keeps_line():
	var h := CommandHistory.new()
	h.push("look")
	assert_eq(h.down("typing"), "typing")
