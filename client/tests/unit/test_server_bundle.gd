extends GutTest

const DIR := "user://test-server-bundle"


func after_each():
	ServerBundle._remove_tree(DIR)


func _unpacked(name: String) -> void:
	var d := ServerBundle.root(DIR).path_join(name)
	DirAccess.make_dir_recursive_absolute(d)
	FileAccess.open(d.path_join(ServerBundle.binary_name()), FileAccess.WRITE).store_string("x")


func test_platform_names_os_and_cpu():
	assert_string_contains(ServerBundle.platform(), "-")
	assert_eq(ServerBundle.platform(), ServerBundle.platform().to_lower())


func test_picks_this_platform():
	var m := {"servers": [{"platform": "plan9-mips", "file": "a.zip"}, {"platform": ServerBundle.platform(), "file": "b.zip"}]}
	assert_eq(ServerBundle.for_platform(m).file, "b.zip")
	assert_eq(ServerBundle.for_platform({}), {})


func test_keeps_the_current_and_previous_builds_servers():
	for b in [["1.0", "server-a"], ["1.1", "server-b"], ["1.2", "server-c"]]:
		_unpacked(b[1])
		assert_true(ServerBundle.record(DIR, b[0], {"file": b[1] + ".zip"}))
	assert_ne(ServerBundle.binary_for(DIR, "1.2"), "")
	assert_ne(ServerBundle.binary_for(DIR, "1.1"), "")
	assert_eq(ServerBundle.binary_for(DIR, "1.0"), "")
	assert_false(DirAccess.dir_exists_absolute(ServerBundle.root(DIR).path_join("server-a")), "removed")


func test_manifest_servers_are_checked():
	var ok := 'build: "1"\nengine: "4.7.2"\npacks { file: "a.pck" sha256: "%s" size: 1 }\n' % "a".repeat(64)
	assert_eq(UpdateClient.parse_manifest(ok).manifest.servers, [])
	var bad := ok + 'servers { platform: "linux-x86_64" file: "../x.zip" sha256: "%s" size: 1 }\n' % "b".repeat(64)
	assert_true(UpdateClient.parse_manifest(bad).has("error"))
	var good := ok + 'servers { platform: "linux-x86_64" file: "server-1.zip" sha256: "%s" size: 1 }\n' % "b".repeat(64)
	assert_eq(UpdateClient.parse_manifest(good).manifest.servers.size(), 1)
