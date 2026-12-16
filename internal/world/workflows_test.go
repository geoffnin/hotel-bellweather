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
	if wf := w.Workflows["elevator"]; len(wf.Handlers) != 4 || wf.Queue {
		t.Fatalf("elevator workflow = %+v", wf)
	}
	if s := w.Actions["button"]["use"].Send; s == nil || s.Target.Entity != "elevator" || s.Event != "call" || s.Args["dock"] != "shaft-g" {
		t.Fatalf("call button sends %+v", s)
	}
	const rideSend = "event: \"ride\"\n        args: {\n          name: \"dock\"\n          value: \"shaft-b\""
	const query = "with: \"exit\""
	for _, tc := range []struct{ name, old, new, want string }{
		{"an event with no handler", rideSend, strings.Replace(rideSend, "ride", "summon", 1), "no workflow handler"},
		{"a missing argument", rideSend, strings.Replace(rideSend, "dock", "floor", 1), "without the argument dock"},
		{"an argument the step can't use", rideSend, strings.Replace(rideSend, "shaft-b", "lounge", 1), "can only move to a dock"},
		{"an action changing an entity with a workflow", "      send: {\n        to: {\n          entity: \"elevator\"", "      changes: {\n        entity: \"elevator\"\n        remove: true\n      }\n      send: {\n        to: {\n          entity: \"elevator\"", "send it an event instead"},
		{"a non-positive wait", "wait_ms: 4000", "wait_ms: -1", "wait_ms must be positive"},
		{"running on an entity without a workflow", "running: \"elevator\"", "running: \"panel\"", "running condition"},
		{"an argument outside a workflow", "in: \"shaft-g\"", "in: \"$dock\"", "invalid location condition"},
		{"an unknown query field", "field: \"exit.to\"", "field: \"exit.toward\"", "can be compared"},
		{"a query field outside with", "field: \"exit.to\"", "field: \"room.forget_on_exit\"", "component in with"},
		{"a query without its param", query, query + "\n    params: \"floor\"", "needs a value for floor"},
		{"an activity without its param", "params: \"dock\"\n      run:", "params: \"floor\"\n      run:", "isn't one of its params"},
		{"a literal call argument that isn't a dock", "call: {\n          activity: \"ride-to\"\n          args: {\n            name: \"dock\"\n            value: \"$dock\"", "call: {\n          activity: \"ride-to\"\n          args: {\n            name: \"dock\"\n            value: \"lounge\"", "can only move to a dock"},
		{"a workflow sending to itself", "wait_ms: 4000", "send: { to: { self: true } event: \"ride\" }", "to itself"},
		{"an argument condition on a fixed entity", "wait_ms: 4000", "when: { conditions: { entity: \"lounge\" in: \"$dock\" } then: { wait_ms: 4000 } }", "invalid argument condition"},
		{"an argument that can't hold the entity a called activity tests", "wait_ms: 4000", "when: { conditions: { entity: \"bell\" in: \"$dock\" } then: { wait_ms: 4000 } }", "bell can't be in"},
		{"an activity calling itself", "wait_ms: 4000", "call: { activity: \"ride-to\" args: { name: \"dock\" value: \"$dock\" } }", "calls itself"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string { return strings.Replace(s, tc.old, tc.new, 1) })
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
