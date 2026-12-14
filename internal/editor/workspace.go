// Package editor is the local world editor: a working copy of a world's
// entity table that a browser UI edits through a small JSON API. The world
// loader is the only validator, and nothing reaches disk until the whole
// world loads.
package editor

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// maxFile matches the loader's limit on a world file.
const maxFile = 2 << 20

// collection is one entity file of the world as it is being edited.
type collection struct {
	path string
	data *worldpb.Collection
	// disk is the hash of the file when it was read or last saved, so a save
	// never overwrites a change made outside the editor.
	disk  [sha256.Size]byte
	dirty bool
}

// Workspace is the working copy of one world directory. Its methods are
// safe for concurrent use.
type Workspace struct {
	mu     sync.Mutex
	dir    string
	root   *os.Root
	author string
	now    func() time.Time
	files  []*collection
	// problem is the loader's error for the working copy, or "".
	problem  string
	revision int
}

// Open reads the world's collection files: world.textproto and the files it
// includes.
func Open(dir, author string) (*Workspace, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	w := &Workspace{dir: dir, root: root, author: author, now: time.Now}
	if err := w.load(); err != nil {
		root.Close()
		return nil, err
	}
	return w, nil
}

// Close releases the world directory.
func (w *Workspace) Close() error { return w.root.Close() }

func (w *Workspace) readDisk(file string) ([]byte, error) {
	if !filepath.IsLocal(file) {
		return nil, fmt.Errorf("world file escapes directory: %s", file)
	}
	f, err := w.root.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular world file: %s", file)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFile {
		return nil, fmt.Errorf("world file exceeds %d bytes: %s", maxFile, file)
	}
	return data, nil
}

func (w *Workspace) readCollection(file string) (*collection, error) {
	data, err := w.readDisk(file)
	if err != nil {
		return nil, err
	}
	c := &worldpb.Collection{}
	if err := world.DecodeFile(file, data, c); err != nil {
		return nil, err
	}
	return &collection{path: file, data: c, disk: sha256.Sum256(data)}, nil
}

// load reads every collection from disk, dropping unsaved edits.
func (w *Workspace) load() error {
	root, err := w.readCollection(world.ManifestFile)
	if err != nil {
		return err
	}
	files := []*collection{root}
	for _, inc := range root.data.GetInclude() {
		c, err := w.readCollection(inc)
		if err != nil {
			return err
		}
		files = append(files, c)
	}
	w.files = files
	w.check()
	return nil
}

// check loads the working copy with the real loader and records its error.
func (w *Workspace) check() {
	w.revision++
	_, err := world.LoadFrom(func(file string) ([]byte, error) {
		for _, c := range w.files {
			if c.path == file {
				data, err := world.MarshalFile(c.data)
				if err == nil && len(data) > maxFile {
					err = fmt.Errorf("world file exceeds %d bytes: %s", maxFile, file)
				}
				return data, err
			}
		}
		return w.readDisk(file)
	}, nil)
	w.problem = ""
	if err != nil {
		w.problem = err.Error()
	}
}

// find returns the file and index of an entity.
func (w *Workspace) find(id string) (*collection, int) {
	for _, c := range w.files {
		for i, e := range c.data.GetEntities() {
			if e.GetId() == id {
				return c, i
			}
		}
	}
	return nil, -1
}

func (w *Workspace) file(name string) *collection {
	for _, c := range w.files {
		if c.path == name {
			return c
		}
	}
	return nil
}

// ErrNotFound means no entity has the id.
var ErrNotFound = errors.New("no such entity")

// Update replaces an entity. Its id can't change here: other entities refer
// to it by id. Text whose wording changed is stamped as written by the
// author now.
func (w *Workspace) Update(id string, e *worldpb.Entity) error {
	return w.replace(id, e, true)
}

// Restore puts back an earlier version of an entity exactly, provenance
// included, for undo and redo.
func (w *Workspace) Restore(id string, e *worldpb.Entity) error {
	return w.replace(id, e, false)
}

func (w *Workspace) replace(id string, e *worldpb.Entity, edit bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e.GetId() != id {
		return fmt.Errorf("changing an entity's id is not supported yet")
	}
	c, i := w.find(id)
	if c == nil {
		return ErrNotFound
	}
	old := c.data.Entities[i]
	prune(e.ProtoReflect())
	if proto.Equal(old, e) {
		return nil
	}
	if edit {
		stamp(old.ProtoReflect(), e.ProtoReflect(), w.provenance())
	}
	c.data.Entities[i] = e
	c.dirty = true
	w.check()
	return nil
}

// Insert adds an entity to a file at an index (clamped; -1 appends).
func (w *Workspace) Insert(file string, index int, e *worldpb.Entity) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.insert(file, index, e)
}

func (w *Workspace) insert(file string, index int, e *worldpb.Entity) error {
	c := w.file(file)
	if c == nil {
		return fmt.Errorf("%s is not one of the world's entity files", file)
	}
	if e.GetId() == "" {
		return fmt.Errorf("an entity needs an id")
	}
	if other, _ := w.find(e.GetId()); other != nil {
		return fmt.Errorf("an entity named %s already exists in %s", e.GetId(), other.path)
	}
	if index < 0 || index > len(c.data.Entities) {
		index = len(c.data.Entities)
	}
	c.data.Entities = slices.Insert(c.data.Entities, index, e)
	c.dirty = true
	w.check()
	return nil
}

// Removed is a deleted entity and where it was, so it can be put back.
type Removed struct {
	File   string
	Index  int
	Entity *worldpb.Entity
}

// Delete removes an entity. Anything that refers to it will fail to load
// until it is pointed elsewhere.
func (w *Workspace) Delete(id string) (Removed, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c, i := w.find(id)
	if c == nil {
		return Removed{}, ErrNotFound
	}
	r := Removed{File: c.path, Index: i, Entity: c.data.Entities[i]}
	c.data.Entities = slices.Delete(c.data.Entities, i, i+1)
	c.dirty = true
	w.check()
	return r, nil
}

// NewEntity is a request for a new entity built from a kind's template.
type NewEntity struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// In is the zone or room the new entity goes in; for an exit, the room
	// it leads from.
	In string `json:"in"`
}

// Create adds an entity from its kind's template, in the file of the
// entity it goes in (or world.textproto), and returns the entity.
func (w *Workspace) Create(n NewEntity) (*worldpb.Entity, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e := &worldpb.Entity{Id: n.ID}
	if n.Name != "" {
		e.Name = &worldpb.Text{Value: n.Name, Provenance: w.provenance()}
	}
	text := func(s string) *worldpb.Text { return &worldpb.Text{Value: s} }
	switch n.Kind {
	case "zone":
		e.Zone = &worldpb.Zone{}
	case "room":
		e.Room = &worldpb.Room{}
		e.Location = &worldpb.Location{In: n.In}
		e.Description = &worldpb.Description{Text: text("Describe what players see here.")}
	case "item":
		e.Location = &worldpb.Location{In: n.In}
		e.Description = &worldpb.Description{Text: text("Describe it up close.")}
	case "npc":
		e.Location = &worldpb.Location{In: n.In}
		e.Speech = &worldpb.Speech{}
		if d := w.dialogues(); len(d) > 0 {
			e.Speech.Dialogue = d[0]
		}
	case "exit":
		e.Exit = &worldpb.Exit{From: n.In}
	default:
		return nil, "", fmt.Errorf("can't create a %q entity", n.Kind)
	}
	if n.In == "" {
		e.Location = nil
	}
	file := world.ManifestFile
	if c, _ := w.find(n.In); c != nil {
		file = c.path
	}
	if err := w.insert(file, -1, e); err != nil {
		return nil, "", err
	}
	return e, file, nil
}

// Save writes every changed file, but only when the whole world loads and
// no file changed on disk since it was read.
func (w *Workspace) Save() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Every collection must still match what the editor read, clean or not:
	// a clean one changed on disk is part of the world being saved too.
	original := map[string][]byte{}
	for _, c := range w.files {
		current, err := w.readDisk(c.path)
		if err != nil {
			return err
		}
		original[c.path] = current
		if sha256.Sum256(current) != c.disk {
			return fmt.Errorf("%s changed on disk since the editor read it; revert to load it, then redo your edits", c.path)
		}
	}
	// Check again now: other files, such as dialogue, may have changed since
	// the last edit.
	w.check()
	if w.problem != "" {
		return fmt.Errorf("the world doesn't load, so nothing was saved: %s", w.problem)
	}
	type pending struct {
		c    *collection
		data []byte
	}
	var out []pending
	for _, c := range w.files {
		if !c.dirty {
			continue
		}
		data, err := world.MarshalFile(c.data)
		if err != nil {
			return err
		}
		out = append(out, pending{c, data})
	}
	// Stage every file before replacing any, so a failure while writing
	// leaves the world as it was.
	staged := make([]string, 0, len(out))
	cleanup := func() {
		for _, tmp := range staged {
			_ = w.root.Remove(tmp)
		}
	}
	for _, p := range out {
		tmp, err := w.stage(p.c.path, p.data)
		if err != nil {
			cleanup()
			return err
		}
		staged = append(staged, tmp)
	}
	if testHookStaged != nil {
		testHookStaged()
	}
	for i, p := range out {
		if err := w.root.Rename(staged[i], p.c.path); err != nil {
			cleanup()
			// Put back the files already replaced, so the world on disk
			// stays one that loads.
			var lost []string
			for _, done := range out[:i] {
				tmp, rerr := w.stage(done.c.path, original[done.c.path])
				if rerr == nil {
					if rerr = w.root.Rename(tmp, done.c.path); rerr != nil {
						_ = w.root.Remove(tmp)
					}
				}
				if rerr != nil {
					lost = append(lost, done.c.path)
					// The file still holds this Save's bytes; record them so
					// the next Save rewrites it instead of calling it changed.
					done.c.disk = sha256.Sum256(done.data)
				}
			}
			if len(lost) > 0 {
				return fmt.Errorf("saving %s failed (%w), and restoring %s failed too; the editor still holds your edits, so save again", p.c.path, err, strings.Join(lost, ", "))
			}
			return fmt.Errorf("saving %s failed, so nothing was saved: %w", p.c.path, err)
		}
	}
	for _, p := range out {
		p.c.disk = sha256.Sum256(p.data)
		p.c.dirty = false
	}
	w.revision++
	return nil
}

// testHookStaged runs after every file is staged, before any is replaced.
var testHookStaged func()

// stage writes data to a new temporary file next to file and returns its
// name. The name is random, so a leftover from a crash never blocks a save.
func (w *Workspace) stage(file string, data []byte) (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.%x.edit-tmp", file, buf)
	f, err := w.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = w.root.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = w.root.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// Revert drops unsaved edits and reads the world from disk again.
func (w *Workspace) Revert() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.load()
}

// Text returns one entity as it is written in its file.
func (w *Workspace) Text(id string) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c, i := w.find(id)
	if c == nil {
		return nil, ErrNotFound
	}
	data, err := world.MarshalFile(c.data.Entities[i])
	if err != nil {
		return nil, err
	}
	// Drop the header and blank line: this is an excerpt, not a file.
	_, body, _ := bytes.Cut(data, []byte("\n\n"))
	return body, nil
}

// dialogues lists the dialogue files in the world's dialogue/ folder.
func (w *Workspace) dialogues() []string {
	d, err := w.root.Open("dialogue")
	if err != nil {
		return nil
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range names {
		if strings.HasSuffix(n, ".textproto") {
			out = append(out, "dialogue/"+n)
		}
	}
	sort.Strings(out)
	return out
}

// provenance marks text the person at the keyboard wrote.
func (w *Workspace) provenance() *worldpb.Provenance {
	return &worldpb.Provenance{Origin: worldpb.Origin_ORIGIN_HUMAN, Author: w.author, ChangedAt: w.now().UTC().Format(time.RFC3339)}
}

// prune drops single Text fields left empty, which forms add as blanks, so
// files don't fill up with empty text: {} lines.
func prune(m protoreflect.Message) {
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if f.Kind() != protoreflect.MessageKind || f.IsMap() {
			return true
		}
		if f.IsList() {
			list := v.List()
			for i := range list.Len() {
				prune(list.Get(i).Message())
			}
			return true
		}
		if f.Message().FullName() == textName && v.Message().Interface().(*worldpb.Text).GetValue() == "" {
			m.Clear(f)
			return true
		}
		prune(v.Message())
		return true
	})
}

// claim finds an entry of list equal to m that isn't used yet and marks it
// used, so each old entry matches at most one new one.
func claim(list protoreflect.List, used []bool, m protoreflect.Message) bool {
	for i := range list.Len() {
		if !used[i] && proto.Equal(list.Get(i).Message().Interface(), m.Interface()) {
			used[i] = true
			return true
		}
	}
	return false
}

var textName = (&worldpb.Text{}).ProtoReflect().Descriptor().FullName()

// stamp marks every Text in next whose value differs from the Text at the
// same place in prev as written by a human now. Lists pair up by index.
func stamp(prev, next protoreflect.Message, p *worldpb.Provenance) {
	if next.Descriptor().FullName() == textName {
		t := next.Interface().(*worldpb.Text)
		var before string
		if prev != nil && prev.IsValid() {
			before = prev.Interface().(*worldpb.Text).GetValue()
		}
		if t.GetValue() != before {
			t.Provenance = proto.Clone(p).(*worldpb.Provenance)
		}
		return
	}
	next.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if f.Kind() != protoreflect.MessageKind {
			return true
		}
		switch {
		case f.IsList():
			var old protoreflect.List
			if prev != nil && prev.IsValid() && prev.Has(f) {
				old = prev.Get(f).List()
			}
			list := v.List()
			// An entry kept as it was, perhaps at a new position, is not an
			// edit, whatever now sits at its old index. Old entries match one
			// new entry each, entries left in place first, so an edit that
			// duplicates another line is still an edit.
			var used []bool
			kept := make([]bool, list.Len())
			if old != nil {
				used = make([]bool, old.Len())
				for i := range min(list.Len(), old.Len()) {
					if proto.Equal(list.Get(i).Message().Interface(), old.Get(i).Message().Interface()) {
						used[i], kept[i] = true, true
					}
				}
			}
			for i := range list.Len() {
				item := list.Get(i).Message()
				if kept[i] || old != nil && claim(old, used, item) {
					continue
				}
				var o protoreflect.Message
				if old != nil && i < old.Len() {
					o = old.Get(i).Message()
				}
				stamp(o, item, p)
			}
		case !f.IsMap():
			var o protoreflect.Message
			if prev != nil && prev.IsValid() && prev.Has(f) {
				o = prev.Get(f).Message()
			}
			stamp(o, v.Message(), p)
		}
		return true
	})
}
