class_name MapFloorDemo
extends RefCounted
## Sample ground floor for the map mockups.


static func build() -> Dictionary:
	var nodes := {}
	var edges := []
	var add := func(id: String, col: int, row: int, state := "visited", npc := false):
		nodes[id] = {"at": [col, row], "state": state, "npc": npc}
	var link := func(chain: Array, fade := false):
		for i in chain.size() - 1:
			edges.append([chain[i], chain[i + 1], "fade"] if fade else [chain[i], chain[i + 1]])
	# Main corridor, west to east, through the foyer.
	var corridor := []
	for x in range(1, 15):
		var id := "c%d" % x
		var st := "special" if x in [3, 10, 14] else "visited"
		add.call(id, x, 3, st, x == 12)
		corridor.append(id)
	link.call(corridor)
	nodes["c8"].name = "Foyer"
	# North of the foyer: reception and the clerk.
	add.call("n1", 8, 2); add.call("n2", 8, 1, "visited", true)
	add.call("n3", 7, 1); add.call("n4", 9, 1)
	link.call(["c8", "n1", "n2"]); link.call(["n3", "n2", "n4"])
	# South of the foyer: a small loop back to the corridor.
	add.call("s1", 8, 4); add.call("s2", 8, 5); add.call("s3", 7, 5); add.call("s4", 6, 5); add.call("s5", 6, 4)
	link.call(["c8", "s1", "s2", "s3", "s4", "s5", "c6"])
	add.call("s6", 5, 5); add.call("s7", 4, 5, "remembered")
	link.call(["s4", "s6", "s7"])
	# West wing: two loops.
	add.call("w1", 2, 2); add.call("w2", 2, 1); add.call("w3", 3, 1); add.call("w4", 4, 1); add.call("w5", 4, 2)
	link.call(["c2", "w1", "w2", "w3", "w4", "w5", "c4"])
	add.call("w6", 1, 1, "remembered"); add.call("w7", 3, 0, "remembered"); add.call("w8", 4, 0, "remembered")
	link.call(["w6", "w2"]); link.call(["w3", "w7", "w8"])
	add.call("w9", 2, 4); add.call("w10", 2, 5); add.call("w11", 3, 5, "remembered")
	link.call(["c2", "w9", "w10", "w11"])
	add.call("w12", 1, 4, "remembered"); link.call(["w12", "w9"])
	# East wing: stairs north, a fading lead, and the ballroom loop.
	add.call("e1", 11, 2); add.call("e2", 11, 1); add.call("e3", 11, 0, "remembered")
	add.call("e4", 12, 0, "remembered"); add.call("e5", 14, 0, "remembered")
	link.call(["c11", "e1", "e2", "e3", "e4"]); link.call(["e4", "e5"], true)
	add.call("b1", 12, 4); add.call("b2", 12, 5); add.call("b3", 13, 5); add.call("b4", 14, 5)
	add.call("b5", 14, 6); add.call("b6", 13, 6, "visited", true); add.call("b7", 12, 6)
	link.call(["c12", "b1", "b2", "b3", "b4", "b5", "b6", "b7", "b2"])
	add.call("v1", 10, 4); add.call("v2", 10, 5, "remembered")
	link.call(["c10", "v1", "v2"])
	return {"nodes": nodes, "edges": edges, "here": "c8"}
