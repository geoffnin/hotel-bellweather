package world

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// TestsFile is where an NPC's dialogue test sentences live in a world
// directory.
func TestsFile(npc string) string { return filepath.Join("tests", npc+".textproto") }

// LoadDialogueTests reads an NPC's test sentences. found is false when the
// NPC has no tests file.
func LoadDialogueTests(directory, npc string) (tests *worldpb.DialogueTests, found bool, err error) {
	file := TestsFile(npc)
	data, err := os.ReadFile(filepath.Join(directory, file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	tests = &worldpb.DialogueTests{}
	if err := decodeWorldFile(file, data, tests); err != nil {
		return nil, true, err
	}
	return tests, true, nil
}

// TopicCasesFile is where a character's topic test sentences live in a
// world directory.
func TopicCasesFile(npc string) string { return filepath.Join("tests", npc+".topics.textproto") }

// LoadTopicCases reads a character's topic test sentences; none when the
// file doesn't exist.
func LoadTopicCases(directory, npc string) (*worldpb.TopicCases, error) {
	file := TopicCasesFile(npc)
	data, err := os.ReadFile(filepath.Join(directory, file))
	if errors.Is(err, fs.ErrNotExist) {
		return &worldpb.TopicCases{}, nil
	}
	if err != nil {
		return nil, err
	}
	cases := &worldpb.TopicCases{}
	return cases, decodeWorldFile(file, data, cases)
}
