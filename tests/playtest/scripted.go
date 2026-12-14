package playtest

import (
	"context"
	"encoding/json"
)

// Scripted is a mind with no model: it types one scripted command per turn,
// then says it is done. Tests and the intended-path check use it.
type Scripted struct {
	Commands []string
	next     int
}

func (s *Scripted) Think(_ context.Context, p Prompt) (Plan, string, Usage, error) {
	plan := Plan{Goal: "follow the script", NoteKind: "none", InterruptOn: []string{}}
	if s.next < len(s.Commands) {
		plan.Commands = []string{s.Commands[s.next]}
		s.next++
	}
	plan.Done = s.next >= len(s.Commands) && len(plan.Commands) == 0
	reply, err := json.Marshal(plan)
	return plan, string(reply), Usage{}, err
}

func (s *Scripted) WorstCase(Prompt) float64 { return 0 }
