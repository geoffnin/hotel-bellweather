package world

import (
	"strings"
	"testing"
)

// The hotel elevator is a behaviour that listens to its buttons, and the
// loader checks every button and every write against the behaviour.
func TestBehavioursAreChecked(t *testing.T) {
	const hotel = "../../worlds/hotel"
	w, err := Load(hotel)
	if err != nil {
		t.Fatal(err)
	}
	if wf := w.Behaviours["elevator"]; len(wf.Handlers) != 2 || wf.Queue {
		t.Fatalf("elevator behaviour = %+v", wf)
	}
	if w.Buttons["button"] != "shaft-g" || len(w.Sources("elevator", w.Behaviours["elevator"].Handlers[0])) != 6 {
		t.Fatalf("buttons = %v", w.Buttons)
	}
	const query = "with: \"exit\""
	const bValue = "button: {\n    value: \"shaft-b\""
	const allButtons = "name: \"elevator-buttons\"\n      with: \"button\""
	for _, tc := range []struct{ name, old, new, want string }{
		{"a button value the handler can't move to", bValue, strings.Replace(bValue, "shaft-b", "lounge", 1), "b-button gives $value"},
		{"a pressed handler without from", "      from: {\n        query: {\n          query: \"elevator-buttons\"\n        }\n      }\n", "", "a handler for pressed needs from"},
		{"a pressed handler using another argument", "value: \"$value\"", "value: \"$floor\"", "pressed events carry $button, $value, $works, not $floor"},
		{"from that finds nothing", allButtons, allButtons + "\n      where: { field: \"button.value\" equals: \"lounge\" }", "from finds no button"},
		{"an action changing an entity with a behaviour", "      state: \"powered\"\n      requires_item: \"key\"", "      state: \"powered\"\n      requires_item: \"key\"\n      changes: {\n        entity: \"elevator\"\n        remove: true\n      }", "send it an event instead"},
		{"a direct send of pressed", "      state: \"powered\"\n      requires_item: \"key\"", "      state: \"powered\"\n      requires_item: \"key\"\n      send: {\n        to: {\n          entity: \"elevator\"\n        }\n        event: \"pressed\"\n      }", "only the engine raises pressed"},
		{"a non-positive wait", "wait: \"$ms\"", "wait_ms: -1", "wait_ms must be positive"},
		{"a wait that isn't a number", "wait: \"$ms\"", "wait: \"soon\"", "is not a number"},
		{"a wait of zero", "wait: \"$ms\"", "wait: \"0\"", "must be from 1"},
		{"a let read by a parallel sibling", "wait: \"$ms\"", "parallel: { steps: { let: { as: \"d\" product: { a: \"4\" b: \"1000\" } } } steps: { wait: \"$d\" } }", "uses $d"},
		{"a let read after its own sequence", "wait: \"$ms\"", "sequence: { steps: { sequence: { steps: { let: { as: \"d\" product: { a: \"4\" b: \"1000\" } } } } } steps: { wait: \"$d\" } }", "uses $d"},
		{"a tell naming an unknown argument", "{by}'s finger", "{who}'s finger", "uses $who"},
		{"a level of an unknown entity", "level: \"$from\"", "level: \"attic\"", "level of unknown entity"},
		{"an ask straight to an entity without the handler", "wait: \"$ms\"", "ask: { to: { entity: \"panel\" } event: \"shut\" }", "no behaviour handler"},
		{"running on an entity without a behaviour", "wait: \"$ms\"", "when: { conditions: { running: \"panel\" } then: { wait_ms: 4000 } }", "running condition"},
		{"a compare with one side", "wait: \"$ms\"", "when: { conditions: { value: \"$to\" } then: { wait_ms: 4000 } }", "needs value and equals"},
		{"a compare that also names an entity", "wait: \"$ms\"", "when: { conditions: { entity: \"panel\" value: \"$to\" equals: \"x\" } then: { wait_ms: 4000 } }", "needs value and equals"},
		{"a compare of an unknown argument", "wait: \"$ms\"", "when: { conditions: { value: \"$floor\" equals: \"x\" } then: { wait_ms: 4000 } }", "uses $floor"},
		{"a compare outside a behaviour", "in: \"shaft-g\"", "value: \"a\"\n        equals: \"b\"", "only a behaviour can compare"},
		{"a button that works on an unknown state", "works_if: {\n      entity: \"panel\"\n      state: \"powered\"", "works_if: {\n      entity: \"panel\"\n      state: \"lit\"", "unknown state panel.lit"},
		{"an argument outside a behaviour", "in: \"shaft-g\"", "in: \"$dock\"", "invalid location condition"},
		{"an unknown query field", "field: \"exit.to\"", "field: \"exit.toward\"", "can be compared"},
		{"a query field outside with", "field: \"exit.to\"", "field: \"room.forget_on_exit\"", "component in with"},
		{"a query without its param", query, query + "\n    params: \"floor\"", "needs a value for floor"},
		{"an activity without its param", "params: \"to\"\n      run:", "params: \"floor\"\n      run:", "isn't one of its params"},
		{"a literal call argument that isn't a dock", "value: \"$value\"", "value: \"lounge\"", "can only move to a dock"},
		{"a behaviour sending to itself", "wait: \"$ms\"", "send: { to: { self: true } event: \"ride\" }", "to itself"},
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
