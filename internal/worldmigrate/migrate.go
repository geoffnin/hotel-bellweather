// Package worldmigrate converts world directories from schema v1 to v2.
package worldmigrate

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/world"
	v1 "hotel-bellweather/internal/world/worldpb"
	v2 "hotel-bellweather/internal/world/worldpbv2"
)

const root = "world.textproto"

// File is one converted world file.
type File struct {
	Path string
	// Data is the new content; nil means the file is removed.
	Data []byte
}

// V1ToV2 reads a v1 world directory and returns the v2 files that replace
// its world, area, dialogue and dialogue test files, plus notes on any
// change of meaning the conversion made.
//
// Each area file becomes a zone, named after the file, and its rooms, exits
// and things join every other entity in world.textproto; the area file is
// removed (a File with nil Data). Exits that lead both ways between two rooms with
// the same sound become one exit entity. When only one side had a flag
// requirement, the requirement now applies from both sides, and a note says
// so.
func V1ToV2(dir string) (files []File, notes []string, err error) {
	read := func(file string, into proto.Message) error {
		if err := confined(dir, file); err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return err
		}
		if err := prototext.Unmarshal(data, into); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		return nil
	}
	if data, err := os.ReadFile(filepath.Join(dir, root)); err == nil && isV2Header(data) {
		return nil, nil, fmt.Errorf("%s is already a v2 world", dir)
	}
	manifest := &v1.World{}
	if err := read(root, manifest); err != nil {
		return nil, nil, err
	}
	start := manifest.GetStartingRoom()
	if start == "" {
		start = "car"
	}
	areaFiles := []string{manifest.GetHotel()}
	if manifest.GetCar() != "" {
		areaFiles = []string{manifest.GetCar(), manifest.GetHotel()}
	}
	areas := make([]*v1.Area, len(areaFiles))
	// v1 ids were unique only within a kind; v2 ids are unique across the
	// whole world, so a room and an item sharing an id can't be converted.
	taken := map[string]bool{}
	claim := func(id string) error {
		if taken[id] {
			return fmt.Errorf("id %q is used by more than one room, item or NPC; rename one before converting (v2 ids are unique across the world)", id)
		}
		taken[id] = true
		return nil
	}
	for i, file := range areaFiles {
		areas[i] = &v1.Area{}
		if err := read(file, areas[i]); err != nil {
			return nil, nil, err
		}
		for _, r := range areas[i].GetRooms() {
			if err := claim(r.GetId()); err != nil {
				return nil, nil, err
			}
		}
		for _, it := range areas[i].GetItems() {
			if err := claim(it.GetId()); err != nil {
				return nil, nil, err
			}
		}
		for _, n := range areas[i].GetNpcs() {
			if err := claim(n.GetId()); err != nil {
				return nil, nil, err
			}
		}
	}
	unique := func(id string) string {
		for base, n := id, 2; taken[id]; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		taken[id] = true
		return id
	}

	world := &v2.Entity{
		Id: unique("world"), Name: convertText(&v1.Text{Value: manifest.GetName()}),
		World: &v2.World{}, Intro: &v2.Intro{}, Spawn: &v2.Spawn{Start: start, Entry: manifest.GetEntry()},
	}
	for _, line := range manifest.GetArrival() {
		world.Intro.Lines = append(world.Intro.Lines, convertText(line))
	}
	rootFile := &v2.Collection{Entities: []*v2.Entity{world}}

	// Every room's exits, to pair them up across files.
	exitsFrom := map[string][]*v1.Exit{}
	for _, a := range areas {
		for _, r := range a.GetRooms() {
			exitsFrom[r.GetId()] = r.GetExits()
		}
	}
	used := map[*v1.Exit]bool{}
	clockRoom := manifest.GetClock().GetRoom()

	for i, a := range areas {
		file := areaFiles[i]
		base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		zoneID := identifierFrom(base)
		if taken[zoneID] {
			zoneID += "-zone"
		}
		zoneID = unique(zoneID)
		// A v2 world keeps every entity in world.textproto, so each area
		// file's entities join the root and the area file is removed.
		out := rootFile
		out.Entities = append(out.Entities, &v2.Entity{
			Id: zoneID, Name: convertText(&v1.Text{Value: title(base)}), Zone: &v2.Zone{},
		})
		var exits []*v2.Entity
		for _, r := range a.GetRooms() {
			e := &v2.Entity{
				Id: r.GetId(), Name: convertText(r.GetName()), Room: &v2.Room{},
				Location:    &v2.Location{In: zoneID},
				Description: &v2.Description{Text: convertText(r.GetDescription())},
			}
			for _, add := range r.GetAdditions() {
				e.Description.Additions = append(e.Description.Additions, &v2.Addition{When: add.GetWhen(), Text: convertText(add.GetText())})
			}
			if r.GetId() == clockRoom {
				e.Clock = &v2.Clock{Near: convertText(manifest.GetClock().GetNear()), Far: convertText(manifest.GetClock().GetFar())}
			}
			out.Entities = append(out.Entities, e)
			for _, x := range r.GetExits() {
				if used[x] {
					continue
				}
				used[x] = true
				exit := &v2.Exit{From: r.GetId(), Direction: x.GetDirection(), To: x.GetTo(), Sound: x.GetSound(), Requires: x.GetRequires()}
				for _, y := range exitsFrom[x.GetTo()] {
					if used[y] || y.GetTo() != r.GetId() || y.GetSound() != x.GetSound() {
						continue
					}
					if x.GetRequires() != y.GetRequires() && x.GetRequires() != "" && y.GetRequires() != "" {
						continue
					}
					used[y] = true
					exit.Back = y.GetDirection()
					if exit.Requires == "" {
						exit.Requires = y.GetRequires()
					}
					if x.GetRequires() != y.GetRequires() {
						notes = append(notes, fmt.Sprintf("exit %s %s / %s %s: requires %q now applies from both sides",
							r.GetId(), x.GetDirection(), x.GetTo(), y.GetDirection(), exit.Requires))
					}
					break
				}
				exits = append(exits, &v2.Entity{Id: unique(r.GetId() + "-" + x.GetDirection()), Exit: exit})
			}
		}
		out.Entities = append(out.Entities, exits...)
		for _, it := range a.GetItems() {
			e := &v2.Entity{
				Id: it.GetId(), Name: convertText(it.GetName()),
				Location:    &v2.Location{In: it.GetRoom()},
				Description: &v2.Description{Text: convertText(it.GetDescription())},
			}
			if it.GetTakeable() {
				e.Portable = &v2.Portable{}
			}
			if len(it.GetActions()) > 0 {
				e.Usable = &v2.Usable{}
				for _, act := range it.GetActions() {
					var converted v2.Action
					if err := recode(act, &converted); err != nil {
						return nil, nil, err
					}
					e.Usable.Actions = append(e.Usable.Actions, &converted)
				}
			}
			out.Entities = append(out.Entities, e)
		}
		for _, n := range a.GetNpcs() {
			out.Entities = append(out.Entities, &v2.Entity{
				Id: n.GetId(), Name: convertText(n.GetName()),
				Location: &v2.Location{In: n.GetRoom()},
				Speech:   &v2.Speech{Dialogue: n.GetDialogue()},
			})
		}
		files = append(files, File{Path: file})
	}
	data, err := Marshal(rootFile)
	if err != nil {
		return nil, nil, err
	}
	files = append([]File{{root, data}}, files...)

	// Dialogue and dialogue test files keep their shape; only the package
	// version in their header changes.
	converted := map[string]bool{}
	for _, a := range areas {
		for _, n := range a.GetNpcs() {
			// Two NPCs may share one dialogue file; convert it once.
			if path := filepath.Clean(n.GetDialogue()); !converted[path] {
				converted[path] = true
				f, err := convertFile(dir, n.GetDialogue(), &v1.Dialogue{}, &v2.Dialogue{})
				if err != nil {
					return nil, nil, err
				}
				files = append(files, f)
			}
			tests := filepath.Join("tests", n.GetId()+".textproto")
			if _, err := os.Stat(filepath.Join(dir, tests)); err == nil {
				f, err := convertFile(dir, tests, &v1.DialogueTests{}, &v2.DialogueTests{})
				if err != nil {
					return nil, nil, err
				}
				files = append(files, f)
			} else if !os.IsNotExist(err) {
				return nil, nil, err
			}
		}
	}
	return files, notes, nil
}

// testHookBeforeReplace lets tests break a replacement rename.
var testHookBeforeReplace func(staged string)

// restore puts an original back from its backup link. If the replacement
// never happened, path and backup are still the same file, and renaming one
// onto the other would do nothing; the backup link is simply removed.
func restore(root *os.Root, path, backup string) error {
	if a, err := root.Lstat(path); err == nil {
		if b, err := root.Lstat(backup); err == nil && os.SameFile(a, b) {
			return root.Remove(backup)
		}
	}
	return root.Rename(backup, path)
}

// confined checks that a world file stays inside the world directory, after
// resolving symlinks, so the converter never reads or rewrites anything else.
func confined(dir, file string) error {
	if !filepath.IsLocal(file) {
		return fmt.Errorf("%s: world files must be relative paths within the world", file)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(dir, file))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%s: world file escapes the world directory", file)
	}
	return nil
}

// Write replaces a world directory's files with converted ones, and removes
// those with nil Data. It writes
// every file beside its target first and only then renames them into place,
// so a failed write leaves the original v1 world untouched.
func Write(dir string, files []File) error {
	// Every operation goes through os.Root, which refuses any path that
	// leaves dir, including through a symlinked parent directory.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	staged := make([]string, 0, len(files))
	cleanup := func() {
		for _, tmp := range staged {
			if tmp != "" {
				_ = root.Remove(tmp)
			}
		}
	}
	for _, f := range files {
		if !filepath.IsLocal(f.Path) {
			cleanup()
			return fmt.Errorf("%s: not a path within the world; nothing was changed", f.Path)
		}
		if f.Data == nil {
			staged = append(staged, "")
			continue
		}
		if err := root.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
			cleanup()
			return fmt.Errorf("nothing was changed: %w", err)
		}
		// O_EXCL refuses an existing file or symlink at the staging path.
		tmp := f.Path + ".v2-tmp"
		out, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(0o644))
		if err != nil {
			cleanup()
			return fmt.Errorf("nothing was changed: %w", err)
		}
		staged = append(staged, tmp)
		_, err = out.Write(f.Data)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			cleanup()
			return fmt.Errorf("nothing was changed: %w", err)
		}
	}
	// Move each original aside before putting its replacement in place, so
	// a failed rename can put every original back.
	type swap struct{ path, backup string }
	var done []swap
	// rollback returns an error naming any original it could not restore,
	// and the backup that still holds it.
	rollback := func() error {
		var failed []error
		for i := len(done) - 1; i >= 0; i-- {
			var err error
			if done[i].backup != "" {
				err = restore(root, done[i].path, done[i].backup)
			} else {
				err = root.Remove(done[i].path)
			}
			if err != nil {
				failed = append(failed, fmt.Errorf("%s: restore it from %s: %w", done[i].path, done[i].backup, err))
			}
		}
		cleanup()
		return errors.Join(failed...)
	}
	fail := func(err error) error {
		if rerr := rollback(); rerr != nil {
			return fmt.Errorf("%w; restoring the originals also failed: %w", err, rerr)
		}
		return fmt.Errorf("%w; the original files were restored", err)
	}
	for i, f := range files {
		s := swap{path: f.Path}
		_, err := root.Lstat(f.Path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			// Only a file that is really missing needs no backup.
			return fail(fmt.Errorf("%s: %w", f.Path, err))
		}
		if err == nil {
			// A hard link keeps the original under a backup name. Unlike a
			// rename, creating a link never replaces an existing file, so a
			// backup name already taken is an error rather than a loss.
			if err := root.Link(f.Path, f.Path+".v1-bak"); err != nil {
				if errors.Is(err, fs.ErrExist) {
					err = fmt.Errorf("%s.v1-bak already exists; move it away and run again", f.Path)
				}
				return fail(fmt.Errorf("%s: could not set the original aside: %w", f.Path, err))
			}
			s.backup = f.Path + ".v1-bak"
		}
		if f.Data == nil {
			if s.backup == "" {
				continue // already gone
			}
			// The backup link keeps the original until every file is done.
			done = append(done, s)
			if err := root.Remove(f.Path); err != nil {
				return fail(fmt.Errorf("%s not removed: %w", f.Path, err))
			}
			continue
		}
		done = append(done, s)
		if testHookBeforeReplace != nil {
			testHookBeforeReplace(staged[i])
		}
		if err := root.Rename(staged[i], f.Path); err != nil {
			return fail(fmt.Errorf("%s not replaced: %w", f.Path, err))
		}
	}
	for _, s := range done {
		if s.backup != "" {
			_ = root.Remove(s.backup)
		}
	}
	return nil
}

func convertFile(dir, file string, from, to proto.Message) (File, error) {
	if err := confined(dir, file); err != nil {
		return File{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return File{}, err
	}
	if err := prototext.Unmarshal(data, from); err != nil {
		return File{}, fmt.Errorf("%s: %w", file, err)
	}
	if err := recode(from, to); err != nil {
		return File{}, fmt.Errorf("%s: %w", file, err)
	}
	// Keep the author's layout: only the header line changes.
	header := fmt.Sprintf("# proto-message: %s", from.ProtoReflect().Descriptor().FullName())
	first, rest, _ := bytes.Cut(data, []byte("\n"))
	if strings.TrimSpace(string(first)) != header {
		return File{}, fmt.Errorf("%s: first line must be %q", file, header)
	}
	out := fmt.Appendf(nil, "# proto-message: %s\n", to.ProtoReflect().Descriptor().FullName())
	return File{file, append(out, rest...)}, nil
}

// recode copies a message into its v2 twin. The shared messages keep their
// field numbers, so the binary encoding carries over unchanged.
func recode(from, to proto.Message) error {
	b, err := proto.Marshal(from)
	if err != nil {
		return err
	}
	return proto.UnmarshalOptions{DiscardUnknown: false}.Unmarshal(b, to)
}

func convertText(t *v1.Text) *v2.Text {
	if t == nil {
		return nil
	}
	var out v2.Text
	if err := recode(t, &out); err != nil {
		panic(err) // Text has the same fields in both versions.
	}
	return &out
}

// identifierFrom turns a file name into a valid entity id: lowercase, with
// runs of other characters replaced by a dash, starting with a letter.
func identifierFrom(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	id := strings.TrimRight(b.String(), "-")
	if id == "" || id[0] < 'a' || id[0] > 'z' {
		id = "zone-" + id
	}
	return strings.TrimRight(id, "-")
}

// isV2Header reports whether a file's first line names a v2 message type.
func isV2Header(data []byte) bool {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	return strings.HasPrefix(strings.TrimSpace(string(first)), "# proto-message: bellweather.world.v2.")
}

func title(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		r, size := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[size:]
	}
	return strings.Join(words, " ")
}

// Marshal writes a world file the way the editor does, and refuses one the
// loader would not read, so a migration never removes the files it merged
// into a world that can't load.
func Marshal(m proto.Message) ([]byte, error) {
	data, err := world.MarshalFile(m)
	if err != nil {
		return nil, err
	}
	if len(data) > world.MaxFileSize {
		return nil, fmt.Errorf("the converted world.textproto would be %d bytes, over the loader's %d-byte limit; nothing was changed", len(data), world.MaxFileSize)
	}
	return data, nil
}

// Place gives every unplotted room in a v2 world a plot from its exits (see
// world.Place) and returns the new world.textproto and the rooms it placed.
// It returns no files when every room already has a plot.
func Place(dir string) (files []File, placed []string, err error) {
	data, err := os.ReadFile(filepath.Join(dir, root))
	if err != nil {
		return nil, nil, err
	}
	if !isV2Header(data) {
		return nil, nil, fmt.Errorf("%s is not a v2 world; convert it first", dir)
	}
	c := &v2.Collection{}
	if err := prototext.Unmarshal(data, c); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", root, err)
	}
	if _, err := world.Resolve(c.GetEntities()); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", root, err)
	}
	if placed = world.Place(c); len(placed) == 0 {
		return nil, nil, nil
	}
	out, err := Marshal(c)
	if err != nil {
		return nil, nil, err
	}
	return []File{{Path: root, Data: out}}, placed, nil
}
