package world

import (
	"fmt"
	"path/filepath"

	"google.golang.org/protobuf/proto"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

type rowTable[T any] interface {
	proto.Message
	GetRows() []T
}

// Resolve at load time so gameplay only sees typed rows. Inline lists remain
// valid for small worlds and for output from the v1 converter.
func resolveRows[T any](read func(string, proto.Message) error, field, path string, inline []T, table rowTable[T]) ([]T, error) {
	if path == "" {
		return inline, nil
	}
	if len(inline) > 0 {
		return nil, fmt.Errorf("cannot specify both %s and %s_table", field, field)
	}
	if !filepath.IsLocal(path) {
		return nil, fmt.Errorf("%s_table must be relative to the world: %q", field, path)
	}
	if err := read(path, table); err != nil {
		return nil, fmt.Errorf("%s_table %s: %w", field, path, err)
	}
	return table.GetRows(), nil
}

// ReadDialogue resolves a dialogue and its question rows for the game and editor.
func ReadDialogue(read func(string, proto.Message) error, path string) (*worldpb.Dialogue, error) {
	if !filepath.IsLocal(path) {
		return nil, fmt.Errorf("dialogue must be a relative file within the world: %q", path)
	}
	file := &worldpb.Dialogue{}
	if err := read(path, file); err != nil {
		return nil, err
	}
	rows, err := resolveRows(read, "questions", file.GetQuestionsTable(), file.GetQuestions(), &worldpb.QuestionTable{})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	file.Questions = rows
	file.QuestionsTable = ""
	return file, nil
}
