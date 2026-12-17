extends Node
## A tiny HTTP server for tests: serves `files` (path -> PackedByteArray) on
## 127.0.0.1 and answers 404 for anything else. Counts requests per path.

var files := {}
var hits := {}
var port := 0
var _server := TCPServer.new()
var _peers: Array[StreamPeerTCP] = []
var _buffers := {}


func _ready() -> void:
	for p in range(18700, 18800):
		if _server.listen(p, "127.0.0.1") == OK:
			port = p
			break


func url(path: String) -> String:
	return "http://127.0.0.1:%d%s" % [port, path]


func _process(_delta: float) -> void:
	while _server.is_connection_available():
		var peer: StreamPeerTCP = _server.take_connection()
		_peers.append(peer)
		_buffers[peer] = ""
	for peer in _peers.duplicate():
		peer.poll()
		var n: int = peer.get_available_bytes()
		if n > 0:
			_buffers[peer] += peer.get_utf8_string(n)
		var req: String = _buffers[peer]
		if not req.contains("\r\n\r\n"):
			if peer.get_status() != StreamPeerTCP.STATUS_CONNECTED:
				_peers.erase(peer)
			continue
		var path := req.split(" ")[1]
		hits[path] = hits.get(path, 0) + 1
		var body: PackedByteArray = files.get(path, "not found".to_utf8_buffer())
		var status := "200 OK" if files.has(path) else "404 Not Found"
		var head := "HTTP/1.1 %s\r\nContent-Length: %d\r\nContent-Type: application/octet-stream\r\nConnection: close\r\n\r\n" % [status, body.size()]
		peer.put_data(head.to_utf8_buffer())
		peer.put_data(body)
		peer.disconnect_from_host()
		_peers.erase(peer)
		_buffers.erase(peer)


func _exit_tree() -> void:
	_server.stop()
