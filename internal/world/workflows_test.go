package world

import (
	"strings"
	"testing"
)

// The hotel elevator is a workflow: its buttons send it events, and the
// loader checks every sender and every write against the workflow.
func TestWorkflowsAreChecked(t *testing.T) {
	const hotel = "../../worlds/hotel"
	w, err := Load(hotel)
	if err != nil {
		t.Fatal(err)
	}
	if wf := w.Workflows["elevator"]; len(wf.Handlers) != 2 || wf.Queue {
		t.Fatalf("elevator workflow = %+v", wf)
	}
	if s := w.Actions["button"]["use"].Send; s == nil || s.To != "elevator" || s.Event != "call" || s.Args["dock"] != "shaft-g" {
		t.Fatalf("call button sends %+v", s)
	}
	const callSend = "to: \"elevator\"\n        event: \"call\""
	const rideSend = "      send: {\n        to: \"elevator\"\n        event: \"ride\""
	for _, tc := range []struct{ name, old, new, want string }{
		{"an event with no handler", callSend, "to: \"elevator\"\n        event: \"summon\"", "no workflow handler"},
		{"a missing argument", "name: \"dock\"", "name: \"floor\"", "without the argument dock"},
		{"an argument the step can't use", "name: \"dock\"\n          value: \"shaft-b\"", "name: \"dock\"\n          value: \"lounge\"", "can only move to a dock"},
		{"an action changing an entity with a workflow", rideSend, "      changes: {\n        entity: \"elevator\"\n        remove: true\n      }\n" + rideSend, "send it an event instead"},
		{"a step with two operations", "wait_ms: 4000", "wait_ms: 4000\n        remove: true", "exactly one operation"},
		{"running on an entity without a workflow", "running: \"elevator\"", "running: \"panel\"", "running condition"},
		{"an argument outside a workflow", "in: \"shaft-g\"", "in: \"$dock\"", "invalid location condition"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string { return strings.Replace(s, tc.old, tc.new, 1) })
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
