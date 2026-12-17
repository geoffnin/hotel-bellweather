package world

import (
	"strings"
	"testing"
)

// The hotel elevator is a workflow that listens to its buttons, and the
// loader checks every button and every write against the workflow.
func TestWorkflowsAreChecked(t *testing.T) {
	const hotel = "../../worlds/hotel"
	w, err := Load(hotel)
	if err != nil {
		t.Fatal(err)
	}
	if wf := w.Workflows["elevator"]; len(wf.Handlers) != 6 || wf.Queue {
		t.Fatalf("elevator workflow = %+v", wf)
	}
	if w.Buttons["button"] != "shaft-g" || len(w.Sources("elevator", w.Workflows["elevator"].Handlers[0])) != 3 {
		t.Fatalf("buttons = %v", w.Buttons)
	}
	const query = "with: \"exit\""
	const bValue = "button: {\n    value: \"shaft-b\""
	const carButtons = "field: \"location.in\"\n        equals: \"elevator\"\n      }\n    }"
	for _, tc := range []struct{ name, old, new, want string }{
		{"a button value the handler can't move to", bValue, strings.Replace(bValue, "shaft-b", "lounge", 1), "button b-button"},
		{"a pressed handler without from", "      from: {\n        query: {\n          query: \"car-buttons\"\n        }\n      }\n", "", "needs from exactly when"},
		{"a pressed handler using another argument", "value: \"$value\"", "value: \"$floor\"", "carry only $button and $value"},
		{"from that finds nothing", carButtons, strings.Replace(carButtons, "elevator", "lounge", 1), "from finds no button"},
		{"an action changing an entity with a workflow", "      state: \"powered\"\n      requires_item: \"key\"", "      state: \"powered\"\n      requires_item: \"key\"\n      changes: {\n        entity: \"elevator\"\n        remove: true\n      }", "send it an event instead"},
		{"a direct send of pressed", "      state: \"powered\"\n      requires_item: \"key\"", "      state: \"powered\"\n      requires_item: \"key\"\n      send: {\n        to: {\n          entity: \"elevator\"\n        }\n        event: \"pressed\"\n      }", "no workflow handler for it"},
		{"a non-positive wait", "wait: \"$ms\"", "wait_ms: -1", "wait_ms must be positive"},
		{"a wait that isn't a number", "wait: \"$ms\"", "wait: \"soon\"", "is not a number"},
		{"a wait of zero", "wait: \"$ms\"", "wait: \"0\"", "must be from 1"},
		{"a let read by a parallel sibling", "wait: \"$ms\"", "parallel: { steps: { let: { as: \"d\" product: { a: \"4\" b: \"1000\" } } } steps: { wait: \"$d\" } }", "uses $d"},
		{"a let read after its own sequence", "wait: \"$ms\"", "sequence: { steps: { sequence: { steps: { let: { as: \"d\" product: { a: \"4\" b: \"1000\" } } } } } steps: { wait: \"$d\" } }", "uses $d"},
		{"a tell naming an unknown argument", "{by}'s finger", "{who}'s finger", "uses $who"},
		{"a level of an unknown entity", "level: \"$from\"", "level: \"attic\"", "level of unknown entity"},
		{"an ask straight to an entity without the handler", "wait: \"$ms\"", "ask: { to: { entity: \"panel\" } event: \"shut\" }", "no workflow handler"},
		{"running on an entity without a workflow", "        entity: \"panel\"\n        state: \"powered\"\n        unset: true\n      }\n      run:", "        running: \"panel\"\n      }\n      run:", "running condition"},
		{"an argument outside a workflow", "in: \"shaft-g\"", "in: \"$dock\"", "invalid location condition"},
		{"an unknown query field", "field: \"exit.to\"", "field: \"exit.toward\"", "can be compared"},
		{"a query field outside with", "field: \"exit.to\"", "field: \"room.forget_on_exit\"", "component in with"},
		{"a query without its param", query, query + "\n    params: \"floor\"", "needs a value for floor"},
		{"an activity without its param", "params: \"to\"\n      run:", "params: \"floor\"\n      run:", "isn't one of its params"},
		{"a literal call argument that isn't a dock", "value: \"$value\"", "value: \"lounge\"", "can only move to a dock"},
		{"a workflow sending to itself", "wait: \"$ms\"", "send: { to: { self: true } event: \"ride\" }", "to itself"},
		{"an argument condition on a fixed entity", "wait: \"$ms\"", "when: { conditions: { entity: \"lounge\" in: \"$to\" } then: { wait_ms: 4000 } }", "invalid argument condition"},
		{"an argument that can't hold the entity a called activity tests", "wait: \"$ms\"", "when: { conditions: { entity: \"bell\" in: \"$to\" } then: { wait_ms: 4000 } }", "bell can't be in"},
		{"an activity calling itself", "wait: \"$ms\"", "call: { activity: \"ride\" args: { name: \"from\" value: \"$from\" } args: { name: \"to\" value: \"$to\" } }", "calls itself"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyWorld(t, hotel, manifestFile, func(s string) string { return strings.Replace(s, tc.old, tc.new, 1) })
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error containing %q, got %v", tc.want, err)
			}
		})
	}
}
