// Package editor is the local world editor: a working copy of a world's
// entity table that a browser UI edits through a small JSON API. The world
// loader is the only validator, and nothing reaches disk until the whole
// world loads.
package editor

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// maxFile matches the loader's limit on a world file.
const maxFile = world.MaxFileSize

// Workspace is the working copy of one world directory: its entity table,
// world.textproto, and the dialogue files opened for editing. Its methods
// are safe for concurrent use.
type Workspace struct {
	mu     sync.Mutex
	root   *os.Root
	author string
	now    func() time.Time
	table  *worldpb.Collection
	// disk is the hash of world.textproto when it was read or last saved,
	// so a save never overwrites a change made outside the editor.
	disk  [sha256.Size]byte
	dirty bool
	// problem is the loader's error for the working copy, or "".
	problem  string
	revision int
	// talk holds the dialogue files read for editing, by path. Files not
	// in it are read from disk.
	talk map[string]*talkCopy
}

// talkCopy is the working copy of one dialogue file.
type talkCopy struct {
	msg *worldpb.Dialogue
	// disk is the file's hash when read or last saved.
	disk  [sha256.Size]byte
	dirty bool
	// fresh marks a file made in the editor and not saved yet: Save
	// creates it, and only if nothing has appeared at its path meanwhile.
	fresh bool
}

// Open reads the world's entity table.
func Open(dir, author string) (*Workspace, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	w := &Workspace{root: root, author: author, now: time.Now}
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

// load reads the entity table from disk, dropping unsaved edits.
func (w *Workspace) load() error {
	data, err := w.readDisk(world.ManifestFile)
	if err != nil {
		return err
	}
	c := &worldpb.Collection{}
	if err := world.DecodeFile(world.ManifestFile, data, c); err != nil {
		return err
	}
	w.table, w.disk, w.dirty = c, sha256.Sum256(data), false
	w.talk = map[string]*talkCopy{}
	w.check()
	return nil
}

// check loads the working copy with the real loader and records its error.
func (w *Workspace) check() {
	w.revision++
	_, err := w.loadCopy()
	w.problem = ""
	if err != nil {
		w.problem = err.Error()
	}
}

// loadCopy loads the working copy, unsaved edits included, with the real
// loader. Call with w.mu held.
func (w *Workspace) loadCopy() (*world.World, error) {
	return world.LoadFrom(func(file string) ([]byte, error) {
		if file == world.ManifestFile {
			data, err := world.MarshalFile(w.table)
			if err == nil && len(data) > maxFile {
				err = fmt.Errorf("world file exceeds %d bytes: %s", maxFile, file)
			}
			return data, err
		}
		if t := w.talk[path.Clean(file)]; t != nil {
			return world.MarshalFile(t.msg)
		}
		return w.readDisk(file)
	}, nil)
}

// Playable loads the working copy as a world a game can play, unsaved
// edits included, and the revision it was loaded at.
func (w *Workspace) Playable() (*world.World, int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pw, err := w.loadCopy()
	if err != nil {
		return nil, w.revision, err
	}
	pw.ID = filepath.Base(w.root.Name())
	if abs, err := filepath.Abs(w.root.Name()); err == nil {
		pw.ID = filepath.Base(abs)
	}
	return pw, w.revision, nil
}

// playableWith loads the working copy with a change it doesn't keep: a
// dialogue file's new version, entities added, and words added to
// entities' aliases. AI help tries its proposals this way.
func (w *Workspace) playableWith(file string, d *worldpb.Dialogue, add []*worldpb.Entity, aliases map[string][]string) (*world.World, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	table := proto.Clone(w.table).(*worldpb.Collection)
	for _, e := range add {
		table.Entities = append(table.Entities, proto.Clone(e).(*worldpb.Entity))
	}
	for _, e := range table.Entities {
		if words := aliases[e.GetId()]; len(words) > 0 {
			if e.Aliases == nil {
				e.Aliases = &worldpb.Aliases{}
			}
			e.Aliases.Words = append(e.Aliases.Words, words...)
		}
	}
	file = path.Clean(file)
	return world.LoadFrom(func(f string) ([]byte, error) {
		switch {
		case f == world.ManifestFile:
			return world.MarshalFile(table)
		case path.Clean(f) == file:
			return world.MarshalFile(d)
		}
		if t := w.talk[path.Clean(f)]; t != nil {
			return world.MarshalFile(t.msg)
		}
		return w.readDisk(f)
	}, nil)
}

// has reports whether the working copy has an entity.
func (w *Workspace) has(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.find(id) >= 0
}

// find returns the index of an entity, or -1.
func (w *Workspace) find(id string) int {
	return slices.IndexFunc(w.table.GetEntities(), func(e *worldpb.Entity) bool { return e.GetId() == id })
}

// ErrStale refuses a change made from an out-of-date view of the world,
// such as a second tab's.
var ErrStale = errors.New("the world changed in another tab or window since this one last loaded it; this view is now up to date, so make the change again")

// Revision counts changes to the working copy.
func (w *Workspace) Revision() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.revision
}

// ErrNotFound means no entity has the id.
var ErrNotFound = errors.New("no such entity")

// Update replaces entities, all or none. Their ids can't change here: other
// entities refer to them by id. Text whose wording changed is stamped as
// written by the author now.
func (w *Workspace) Update(es ...*worldpb.Entity) error {
	return w.replace(es, true)
}

// Restore puts back earlier versions of entities exactly, provenance
// included, for undo and redo.
func (w *Workspace) Restore(es ...*worldpb.Entity) error {
	return w.replace(es, false)
}

func (w *Workspace) replace(es []*worldpb.Entity, edit bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := make([]int, len(es))
	seen := map[string]bool{}
	for n, e := range es {
		if seen[e.GetId()] {
			return fmt.Errorf("%s is listed twice", e.GetId())
		}
		seen[e.GetId()] = true
		if at[n] = w.find(e.GetId()); at[n] < 0 {
			return fmt.Errorf("%w: %s (changing an entity's id is not supported yet)", ErrNotFound, e.GetId())
		}
	}
	changed := false
	for n, e := range es {
		old := w.table.Entities[at[n]]
		if edit {
			// Forms add blank text; restores put back exactly what was there.
			prune(e.ProtoReflect())
		}
		if proto.Equal(old, e) {
			continue
		}
		if edit {
			stamp(old.ProtoReflect(), e.ProtoReflect(), w.provenance())
		}
		w.table.Entities[at[n]] = e
		changed = true
	}
	if changed {
		w.dirty = true
		w.check()
	}
	return nil
}

// Removed is a deleted entity and where it was, so it can be put back.
type Removed struct {
	Index  int
	Entity *worldpb.Entity
}

// Insert puts deleted entities back, all or none, in the order given; each
// index is clamped (-1 appends). To undo a Delete, pass its result reversed.
func (w *Workspace) Insert(rs ...Removed) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	seen := map[string]bool{}
	for _, r := range rs {
		id := r.Entity.GetId()
		switch {
		case id == "":
			return fmt.Errorf("an entity needs an id")
		case seen[id] || w.find(id) >= 0:
			return fmt.Errorf("an entity named %s already exists", id)
		}
		seen[id] = true
	}
	for _, r := range rs {
		index := r.Index
		if index < 0 || index > len(w.table.Entities) {
			index = len(w.table.Entities)
		}
		w.table.Entities = slices.Insert(w.table.Entities, index, r.Entity)
	}
	if len(rs) > 0 {
		// Load the world once for the whole batch.
		w.dirty = true
		w.check()
	}
	return nil
}

// Delete removes entities, all or none. The result lists them in the order
// they were taken out, each with its index at that moment. Anything that
// refers to them will fail to load until it is pointed elsewhere.
func (w *Workspace) Delete(ids ...string) ([]Removed, error) {
	return w.DeleteIf(nil, ids...)
}

// DeleteIf is Delete, but first shows accept what would be removed; if
// accept returns an error, nothing changes and that error is returned.
func (w *Workspace) DeleteIf(accept func([]Removed) error, ids ...string) ([]Removed, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || w.find(id) < 0 {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		seen[id] = true
	}
	// Work on a copy so a refusal leaves the table as it was.
	rest := slices.Clone(w.table.Entities)
	out := make([]Removed, 0, len(ids))
	for _, id := range ids {
		i := slices.IndexFunc(rest, func(e *worldpb.Entity) bool { return e.GetId() == id })
		out = append(out, Removed{Index: i, Entity: rest[i]})
		rest = slices.Delete(rest, i, i+1)
	}
	if accept != nil {
		if err := accept(out); err != nil {
			return nil, err
		}
	}
	w.table.Entities = rest
	if len(ids) > 0 {
		w.dirty = true
		w.check()
	}
	return out, nil
}

// NewEntity is a request for a new entity built from a template.
type NewEntity struct {
	Template string `json:"template"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	// In is the entity the new one goes in; for an exit, the room it leads
	// from. Empty leaves it offstage where the template allows.
	In string `json:"in"`
	// Plot places a new room on its map, as when drawn on the Map.
	Plot *Cell `json:"plot,omitempty"`
	// Exit fills in a new exit drawn on the Map: where it leads and the
	// words typed each way.
	Exit *NewExit `json:"exit,omitempty"`
}

// NewExit is the rest of an exit drawn from one room to another.
type NewExit struct {
	To        string `json:"to"`
	Direction string `json:"direction"`
	Back      string `json:"back"`
}

// Create adds an entity built from a template and returns it.
func (w *Workspace) Create(n NewEntity) (*worldpb.Entity, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := templateNamed(n.Template)
	if !ok {
		return nil, fmt.Errorf("there is no %q template", n.Template)
	}
	e := t.build(n.In, w.dialogues())
	e.Id = n.ID
	if n.Plot != nil {
		if e.GetRoom() == nil {
			return nil, fmt.Errorf("only a room can be placed on the map")
		}
		e.Plot = &worldpb.Plot{X: n.Plot.X, Y: n.Plot.Y}
	}
	if n.Exit != nil {
		if e.GetExit() == nil {
			return nil, fmt.Errorf("only an exit can lead somewhere")
		}
		e.Exit.To, e.Exit.Direction, e.Exit.Back = n.Exit.To, n.Exit.Direction, n.Exit.Back
	}
	if f := e.GetFloor(); f != nil && f.GetLabel() == "" {
		f.Label, f.Order = w.nextFloor(n.In)
	}
	if n.Name != "" {
		e.Name = &worldpb.Text{Value: n.Name, Provenance: w.provenance()}
	}
	switch {
	case e.GetId() == "":
		return nil, fmt.Errorf("an entity needs an id")
	case w.find(e.GetId()) >= 0:
		return nil, fmt.Errorf("an entity named %s already exists", e.GetId())
	}
	w.table.Entities = append(w.table.Entities, e)
	w.dirty = true
	w.check()
	return e, nil
}

// nextFloor gives a new floor in a zone the first unused number as its
// label, and an order after the zone's other floors, so it is listed last.
func (w *Workspace) nextFloor(zone string) (string, int32) {
	labels, order := map[string]bool{}, int32(-1)
	for _, e := range w.table.GetEntities() {
		if f := e.GetFloor(); f != nil && e.GetLocation().GetIn() == zone {
			labels[f.GetLabel()] = true
			order = max(order, f.GetOrder())
		}
	}
	n := 1
	for labels[strconv.Itoa(n)] {
		n++
	}
	return strconv.Itoa(n), order + 1
}

// unsaved reports whether anything differs from disk.
func (w *Workspace) unsaved() bool {
	if w.dirty {
		return true
	}
	for _, t := range w.talk {
		if t.dirty {
			return true
		}
	}
	return false
}

// write is one file Save replaces.
type write struct {
	file string
	data []byte
	// disk is the hash the file must still have on disk.
	disk [sha256.Size]byte
	tmp  string
}

// Save writes world.textproto and every edited dialogue file, but only when
// the whole world loads and none of them changed on disk since it was read.
func (w *Workspace) Save() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	unchanged := func(file string, want [sha256.Size]byte) error {
		if t := w.talk[file]; t != nil && t.fresh {
			if _, err := w.root.Stat(file); !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s appeared on disk since the editor made it, so nothing was saved; revert to load it", file)
			}
			return nil
		}
		current, err := w.readDisk(file)
		if err != nil {
			return fmt.Errorf("reading %s again failed, so nothing was saved: %w", file, err)
		}
		if sha256.Sum256(current) != want {
			return fmt.Errorf("%s changed on disk since the editor read it; revert to load it, then redo your edits", file)
		}
		return nil
	}
	if err := unchanged(world.ManifestFile, w.disk); err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(w.talk)) {
		if t := w.talk[file]; t.dirty {
			if err := unchanged(file, t.disk); err != nil {
				return err
			}
		}
	}
	// Check again now: files the editor hasn't opened may have changed
	// since the last edit.
	w.check()
	if w.problem != "" {
		return fmt.Errorf("the world doesn't load, so nothing was saved: %s", w.problem)
	}
	if !w.unsaved() {
		return nil
	}
	var writes []*write
	if w.dirty {
		data, err := world.MarshalFile(w.table)
		if err != nil {
			return err
		}
		writes = append(writes, &write{file: world.ManifestFile, data: data, disk: w.disk})
	}
	for _, file := range slices.Sorted(maps.Keys(w.talk)) {
		if t := w.talk[file]; t.dirty {
			data, err := world.MarshalFile(t.msg)
			if err != nil {
				return err
			}
			writes = append(writes, &write{file: file, data: data, disk: t.disk})
		}
	}
	// Write beside each file, then rename over it, so each file is always
	// either the old version or the new one.
	discard := func() {
		for _, x := range writes {
			if x.tmp != "" {
				_ = w.root.Remove(x.tmp)
			}
		}
	}
	for _, x := range writes {
		tmp, err := w.stage(x.file, x.data)
		if err != nil {
			discard()
			return err
		}
		x.tmp = tmp
	}
	if testHookStaged != nil {
		testHookStaged()
	}
	// Look again right before replacing: the load and the writes above take
	// time, and another program (or editor) may have saved meanwhile.
	for _, x := range writes {
		if err := unchanged(x.file, x.disk); err != nil {
			discard()
			return err
		}
	}
	for _, x := range writes {
		if err := w.root.Rename(x.tmp, x.file); err != nil {
			discard()
			return fmt.Errorf("saving %s failed, so it and the files after it were not saved: %w", x.file, err)
		}
		x.tmp = ""
		w.saved(x.file, x.data)
	}
	w.revision++
	return nil
}

// saved records that file now holds data on disk.
func (w *Workspace) saved(file string, data []byte) {
	if file == world.ManifestFile {
		w.disk, w.dirty = sha256.Sum256(data), false
		return
	}
	if t := w.talk[file]; t != nil {
		t.disk, t.dirty, t.fresh = sha256.Sum256(data), false, false
	}
}

// testHookStaged runs after the new file is staged, before it replaces the
// old one.
var testHookStaged func()

// stage writes data to a new temporary file next to file and returns its
// name. The name is random, so a leftover from a crash never blocks a save.
func (w *Workspace) stage(file string, data []byte) (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.%x.edit-tmp", file, buf)
	if dir := path.Dir(file); dir != "." {
		if err := w.root.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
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

// Text returns entities as they are written in world.textproto, in table
// order.
func (w *Workspace) Text(ids ...string) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	part := &worldpb.Collection{}
	for _, e := range w.table.GetEntities() {
		if slices.Contains(ids, e.GetId()) {
			part.Entities = append(part.Entities, e)
		}
	}
	if len(part.Entities) == 0 {
		return nil, ErrNotFound
	}
	data, err := world.MarshalFile(part)
	if err != nil {
		return nil, err
	}
	// Drop the header and blank line: this is an excerpt, not a file.
	_, body, _ := bytes.Cut(data, []byte("\n\n"))
	return body, nil
}

// Cell is a plot position.
type Cell struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// Placement suggests a plot for every unplotted room, from its exits (see
// world.Place), without changing anything, so the editor can apply it as
// one undoable edit.
func (w *Workspace) Placement() map[string]Cell {
	w.mu.Lock()
	table := proto.Clone(w.table).(*worldpb.Collection)
	w.mu.Unlock()
	byID := map[string]*worldpb.Entity{}
	for _, e := range table.GetEntities() {
		byID[e.GetId()] = e
	}
	out := map[string]Cell{}
	for _, id := range world.Place(table) {
		p := byID[id].GetPlot()
		out[id] = Cell{X: p.GetX(), Y: p.GetY()}
	}
	return out
}

// dialogues lists every dialogue file in the world: any .textproto whose
// header names the Dialogue message, which is what the loader accepts for a
// speech component, wherever it sits.
func (w *Workspace) dialogues() []string {
	// The loader compares the first line with spaces trimmed, so CRLF and
	// trailing blanks pass there and must pass here.
	header := "# proto-message: " + string((&worldpb.Dialogue{}).ProtoReflect().Descriptor().FullName())
	var out []string
	_ = fs.WalkDir(w.root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil // skip what can't be read
		case d.IsDir():
			if path != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
		case strings.HasSuffix(path, ".textproto") && d.Type().IsRegular():
			if first, err := w.firstLine(path); err == nil && strings.TrimSpace(first) == header {
				out = append(out, path)
			}
		}
		return nil
	})
	for file, t := range w.talk {
		if t.fresh {
			out = append(out, file)
		}
	}
	sort.Strings(out)
	return out
}

// firstLine reads the first line of a file, through the newline or the end
// of the file, within the loader's file size limit.
func (w *Workspace) firstLine(path string) (string, error) {
	f, err := w.root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxFile+1)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if len(line) > maxFile {
		return "", fmt.Errorf("%s exceeds %d bytes", path, maxFile)
	}
	return line, nil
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
