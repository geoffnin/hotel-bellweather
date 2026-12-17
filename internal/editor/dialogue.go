package editor

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"path"
	"slices"

	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// openTalk returns the working copy of a dialogue file, reading it on first
// use. Only files the loader accepts as dialogue can be opened. The caller
// holds w.mu.
func (w *Workspace) openTalk(file string) (*talkCopy, error) {
	file = path.Clean(file)
	if t := w.talk[file]; t != nil {
		return t, nil
	}
	if !slices.Contains(w.dialogues(), file) {
		return nil, fmt.Errorf("%w: no dialogue file %s", ErrNotFound, file)
	}
	data, err := w.readDisk(file)
	if err != nil {
		return nil, err
	}
	d := &worldpb.Dialogue{}
	if err := world.DecodeFile(file, data, d); err != nil {
		return nil, err
	}
	t := &talkCopy{msg: d, disk: sha256.Sum256(data)}
	w.talk[file] = t
	return t, nil
}

// Dialogue returns a dialogue file's working copy.
func (w *Workspace) Dialogue(file string) (*worldpb.Dialogue, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, err := w.openTalk(file)
	if err != nil {
		return nil, err
	}
	return proto.Clone(t.msg).(*worldpb.Dialogue), nil
}

// UpdateDialogue replaces a dialogue file's working copy. Text whose
// wording changed is stamped as written by the author now.
func (w *Workspace) UpdateDialogue(file string, d *worldpb.Dialogue) error {
	return w.replaceDialogue(file, d, true)
}

// RestoreDialogue puts back an earlier version of a dialogue file exactly,
// for undo and redo.
func (w *Workspace) RestoreDialogue(file string, d *worldpb.Dialogue) error {
	return w.replaceDialogue(file, d, false)
}

func (w *Workspace) replaceDialogue(file string, d *worldpb.Dialogue, edit bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, err := w.openTalk(file)
	if err != nil {
		return err
	}
	if edit {
		prune(d.ProtoReflect())
	}
	if proto.Equal(t.msg, d) {
		return nil
	}
	if edit {
		stamp(t.msg.ProtoReflect(), d.ProtoReflect(), w.provenance())
	}
	data, err := world.MarshalFile(d)
	if err != nil {
		return err
	}
	if len(data) > maxFile {
		return fmt.Errorf("%s would exceed %d bytes", file, maxFile)
	}
	t.msg, t.dirty = d, true
	w.check()
	return nil
}

// DialogueText returns a dialogue file as Save will write it.
func (w *Workspace) DialogueText(file string) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, err := w.openTalk(file)
	if err != nil {
		return nil, err
	}
	data, err := world.MarshalFile(t.msg)
	if err != nil {
		return nil, err
	}
	// Drop the header and blank line, as for entities.
	_, body, _ := bytes.Cut(data, []byte("\n\n"))
	return body, nil
}
