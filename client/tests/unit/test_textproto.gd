extends GutTest
## The text-format reader and writer the updater uses for its files.

const TextProto := preload("res://boot/textproto.gd")
const REPEATED := ["packs", "notes"]


func test_reads_what_go_prototext_writes():
	# As cmd/client-release writes it, with the spacing Go's prototext varies.
	var text := """# proto-message: bellweather.client.v1.Manifest

build:  "0.4.2"
engine: "4.7.2"
notes: "Inventory panel"
notes: "Caf\\303\\251 \\"quotes\\""
packs: {
  file:  "app-1a2b3c4d5e6f.pck"
  sha256: "ab"
  size: 2600000
}
packs {
  file: "fonts-0f.pck"
}
"""
	var m = TextProto.parse(text, REPEATED)
	assert_eq(m.build, "0.4.2")
	assert_eq(m.notes, ["Inventory panel", "Café \"quotes\""])
	assert_eq(m.packs.size(), 2)
	assert_eq(m.packs[0].size, 2600000)
	assert_eq(m.packs[1].file, "fonts-0f.pck")


func test_lists_booleans_and_angle_brackets():
	var m = TextProto.parse('notes: ["a", "b"] confirmed: true current < build: "1" >', REPEATED)
	assert_eq(m.notes, ["a", "b"])
	assert_true(m.confirmed)
	assert_eq(m.current.build, "1")


func test_adjacent_strings_join():
	assert_eq(TextProto.parse('build: "0." "4"', REPEATED).build, "0.4")


func test_repeated_fields_absent_when_empty():
	assert_false(TextProto.parse('build: "1"', REPEATED).has("packs"))


func test_syntax_errors_give_null():
	for bad in ['build "1"', 'build: "1', 'current { build: "1"', 'current }', ': 3']:
		assert_null(TextProto.parse(bad, REPEATED), bad)


func test_round_trip():
	var st := {
		"current": {"build": "0.4.2", "engine": "4.7.2", "packs": [{"file": "a.pck", "sha256": "x\"y", "size": 3}, {"file": "b.pck"}]},
		"confirmed": false,
		"unconfirmed_starts": 1,
	}
	assert_eq(TextProto.parse(TextProto.write(st), REPEATED), st)
