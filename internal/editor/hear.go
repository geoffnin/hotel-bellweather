package editor

import (
	"fmt"
	"path"
	"slices"

	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/world"
)

// Hearing is how the NPC who speaks a dialogue file takes a phrase.
type Hearing struct {
	// Speaker is the NPC the phrase was tried on.
	Speaker string `json:"speaker"`
	game.Heard
	// Unknown is what the phrase would be about if the party knew every
	// topic, when that differs: a name the party hasn't learned yet.
	Unknown *game.Heard `json:"unknown,omitempty"`
}

// Hear tries a phrase on the first NPC who speaks a dialogue file, unsaved
// edits included, with the game's own matching. The party knows the topics
// listed, or every topic when all is set.
func (w *Workspace) Hear(file, phrase string, known []string, all bool) (*Hearing, error) {
	file = path.Clean(file)
	pw, _, err := w.Playable()
	if err != nil {
		return nil, fmt.Errorf("the world doesn't load: %w", err)
	}
	speaker := ""
	for _, id := range world.Keys(pw.Speech) {
		if sp, ok := pw.Speech[id]; ok && path.Clean(sp.Dialogue) == file {
			speaker = id
			break
		}
	}
	if speaker == "" {
		return nil, fmt.Errorf("no one speaks %s, so nothing can hear it", file)
	}
	heard, unknown, err := game.Compile(pw).HearTopic(speaker, phrase, func(id string) bool { return all || slices.Contains(known, id) })
	if err != nil {
		return nil, err
	}
	out := &Hearing{Speaker: speaker, Heard: heard}
	if unknown.Topic != "" {
		out.Unknown = &unknown
	}
	return out, nil
}
