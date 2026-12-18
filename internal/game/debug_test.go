package game

import (
	"testing"

	"hotel-bellweather/internal/world"
)

func TestDescribeSteps(t *testing.T) {
	cases := map[string]*world.Step{
		"wait 2000 ms":    {Kind: world.StepWait, WaitMS: 2000},
		"wait $time":      {Kind: world.StepWait, Wait: "$time"},
		"move offstage":   {Kind: world.StepMove, Offstage: true},
		"move to hallway": {Kind: world.StepMove, MoveTo: "hallway"},
		"do ride-to":      {Kind: world.StepCall, Activity: "ride-to"},
		"set open":        {Kind: world.StepSet, Key: "open"},
		"?":               nil,
	}
	for want, st := range cases {
		if got := describeStep(st); got != want {
			t.Errorf("describeStep = %q, want %q", got, want)
		}
	}
	got := describeLater(world.Later{Changes: []world.Change{{Entity: "door", Set: "open"}, {Entity: "key", MoveTo: "vault"}}})
	if got != "set door.open, move key to vault" {
		t.Errorf("describeLater = %q", got)
	}
	if got := describeStep(&world.Step{Kind: world.StepSend, Event: "pressed", Target: &world.Target{Entity: "car"}}); got != "send pressed to car" {
		t.Errorf("send: %q", got)
	}
}
