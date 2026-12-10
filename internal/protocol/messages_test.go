package protocol

import (
	"strings"
	"testing"
)

func TestProtocolEvolutionAndValidation(t *testing.T) {
	r, err := Decode([]byte(`{"id":"one","op":"login","version":1,"name":"Alice","futureField":42}`))
	if err != nil || r.Name != "Alice" {
		t.Fatal("additive field rejected", err)
	}
	for _, raw := range []string{`null`, `[]`, `{"op":"create"}`, `{"id":"1","op":"login","name":"A","version":2}`, `{"id":"1","op":"advanceClock"}`, `{"id":"1","op":"command","text":"\u001b[31m"}`, `{"id":"1","op":"join","code":"not-code"}`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
func TestRejectedLongIDIsKeptForCorrelation(t *testing.T) {
	id := strings.Repeat("a", 81)
	r, err := Decode([]byte(`{"id":"` + id + `","op":"create"}`))
	if err == nil || r.ID != id {
		t.Fatalf("id %q, err %v", r.ID, err)
	}
}
