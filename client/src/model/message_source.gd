class_name MessageSource
extends Node
## Where server messages come from. FakeServer implements it now; a WebSocket
## source can replace it later without changes to the router or the UI.

## A server message: an event for a stream, a "styles" sheet or a "vocab" list.
signal message_received(msg: Dictionary)


func start() -> void:
	pass


## Sends {type: "intent", id, text}. The client never predicts the outcome.
func send_intent(_id: int, _text: String) -> void:
	pass
