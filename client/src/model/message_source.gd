class_name MessageSource
extends Node
## Where server messages come from: FakeServer (built in, no network) or
## NetServer (a real server over WebSocket). The router and the UI don't
## know which.

## A server message: an event for a stream, a "styles" sheet or a "vocab" list.
signal message_received(msg: Dictionary)
## The connection's state changed; the status bar shows status().
signal status_changed


func start() -> void:
	pass


## Sends {type: "intent", id, text}. The client never predicts the outcome.
func send_intent(_id: int, _text: String) -> void:
	pass


## A short label for the status bar, such as "FAKE SERVER" or a host name.
func status() -> String:
	return "FAKE SERVER"
