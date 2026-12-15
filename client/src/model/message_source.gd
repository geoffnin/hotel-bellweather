class_name MessageSource
extends Node
## Where server messages come from: FakeServer (built in, no network) or
## NetServer (a real server over WebSocket). The router and the UI don't
## know which.

## A server message: an event for a stream, a "styles" sheet or a "vocab" list.
signal message_received(msg: Dictionary)
## The connection's state changed; the status bar shows status().
signal status_changed
## The worlds this server offers arrived; see worlds.
signal worlds_changed
## A game was created or joined: the screen can leave the terminal.
signal game_joined

## The worlds a game can be started from, [{id, name}], the default first.
var worlds: Array = []


func start() -> void:
	pass


## Sends {type: "intent", id, text}. The client never predicts the outcome.
func send_intent(_id: int, _text: String) -> void:
	pass


## A short label for the status bar, such as "FAKE SERVER" or a host name.
func status() -> String:
	return "FAKE SERVER"


## Creates a new game of a world (by id) once connected.
func create_game_of(_world_id: String) -> void:
	pass


## Joins a friend's game by its invite code once connected.
func join_game(_code: String) -> void:
	pass
