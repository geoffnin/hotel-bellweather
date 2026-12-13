package game

import "testing"

func TestAfterFields(t *testing.T) {
	for in, want := range map[string]string{
		"ask clerk Where  is the KEY? ": "Where  is the KEY?",
		"  ask\tclerk  hi":              "hi",
		"ask clerk":                     "",
		"ask":                           "",
	} {
		if got := afterFields(in, 2); got != want {
			t.Errorf("afterFields(%q) = %q, want %q", in, got, want)
		}
	}
}
