// Package world loads immutable authored content from a directory, never executable code.
package world

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hotel-bellweather/internal/dialogue"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/world/worldpb"
)

// The types below are the engine's view of a world. Load builds them from the
// typed textproto files described by proto/bellweather/world/v1/world.proto.
type Exit struct {
	To       string
	Sound    bool
	Requires string
}
type Addition struct {
	When string
	Text string
}
type Room struct {
	Name        string
	Description string
	Exits       map[string]Exit
	Additions   []Addition
}
type Effect struct {
	Room string
	Text string
}
type Action struct {
	Result      string
	Observation string
	Flag        string
	Repeat      string
	Effect      *Effect
}
type Item struct {
	Name        string
	Room        string
	Description string
	Takeable    bool
	Actions     map[string]Action
}
type NPC struct {
	Name     string
	Room     string
	Dialogue string
	dialogue *npcDialogue
}
type Area struct {
	Rooms map[string]Room
	Items map[string]Item
	NPCs  map[string]NPC
}
type Clock struct {
	Room string
	Near string
	Far  string
}
type Manifest struct {
	Name    string
	Car     string
	Hotel   string
	Entry   string
	Arrival []string
	Clock   Clock
}
type World struct {
	Manifest
	Area
	Fingerprint string
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

func Keys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Load reads and validates a world. NPC dialogue matches authored phrasing
// patterns only; use LoadWith to match examples by meaning as well.
func Load(directory string) (*World, error) {
	return LoadWith(directory, nil)
}

// LoadWith is Load with an embedding model for dialogue examples; nil means
// patterns only.
func LoadWith(directory string, embedder dialogue.Embedder) (*World, error) {
	root, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	readFile := func(file string) ([]byte, error) {
		path, err := filepath.EvalSymlinks(filepath.Join(root, file))
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("world file escapes directory: %s", file)
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular world file: %s", file)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		const limit = 2 << 20
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return nil, err
		}
		if len(data) > limit {
			return nil, fmt.Errorf("world file exceeds %d bytes: %s", limit, file)
		}
		return data, nil
	}
	digest := sha256.New()
	read := func(file string, into proto.Message) error {
		data, err := readFile(file)
		if err != nil {
			return err
		}
		if err := decodeWorldFile(file, data, into); err != nil {
			return err
		}
		// The fingerprint covers every file's content in load order.
		encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(into)
		if err != nil {
			return err
		}
		fmt.Fprintf(digest, "%s\x00%d\x00", file, len(encoded))
		digest.Write(encoded)
		return nil
	}
	manifest := &worldpb.World{}
	if err := read(manifestFile, manifest); err != nil {
		return nil, err
	}
	w := &World{Manifest: Manifest{
		Name: manifest.GetName(), Car: manifest.GetCar(), Hotel: manifest.GetHotel(), Entry: manifest.GetEntry(),
		Clock: Clock{Room: manifest.GetClock().GetRoom(), Near: text(manifest.GetClock().GetNear()), Far: text(manifest.GetClock().GetFar())},
	}}
	for _, line := range manifest.GetArrival() {
		w.Arrival = append(w.Arrival, text(line))
	}
	var areas [2]Area
	for i, file := range []string{w.Car, w.Hotel} {
		if !filepath.IsLocal(file) {
			return nil, fmt.Errorf("%s: area files must be relative paths within the world: %q", manifestFile, file)
		}
		area := &worldpb.Area{}
		if err := read(file, area); err != nil {
			return nil, err
		}
		if areas[i], err = convertArea(file, area); err != nil {
			return nil, err
		}
	}
	car, hotel := areas[0], areas[1]
	if len(car.Rooms) != 1 || car.Rooms["car"].Name == "" || hotel.Rooms["car"].Name != "" {
		return nil, fmt.Errorf("car content must define only the car room; hotel cannot redefine it")
	}
	w.Area = Area{Rooms: map[string]Room{}, Items: map[string]Item{}, NPCs: map[string]NPC{}}
	for _, area := range []Area{car, hotel} {
		for id, v := range area.Rooms {
			if _, ok := w.Rooms[id]; ok {
				return nil, fmt.Errorf("duplicate room %s", id)
			}
			w.Rooms[id] = v
		}
		for id, v := range area.Items {
			if _, ok := w.Items[id]; ok {
				return nil, fmt.Errorf("duplicate item %s", id)
			}
			w.Items[id] = v
		}
		for id, v := range area.NPCs {
			if _, ok := w.NPCs[id]; ok {
				return nil, fmt.Errorf("duplicate npc %s", id)
			}
			w.NPCs[id] = v
		}
	}
	flags := map[string]bool{}
	if err := w.validate(flags); err != nil {
		return nil, err
	}
	if err := w.loadDialogue(read, flags, embedder); err != nil {
		return nil, err
	}
	w.Fingerprint = hex.EncodeToString(digest.Sum(nil))
	return w, nil
}

// manifestFile is the root file of every world directory.
const manifestFile = "world.textproto"

// decodeWorldFile parses one textproto file. Its first line must name the
// file's message type, as the world editor writes it.
func decodeWorldFile(file string, data []byte, into proto.Message) error {
	want := "# proto-message: " + string(into.ProtoReflect().Descriptor().FullName())
	first, _, _ := bytes.Cut(data, []byte("\n"))
	if got := strings.TrimSpace(string(first)); got != want {
		return fmt.Errorf("%s: first line must be %q, found %q", file, want, got)
	}
	if err := prototext.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func text(t *worldpb.Text) string { return t.GetValue() }

func convertArea(file string, in *worldpb.Area) (Area, error) {
	out := Area{Rooms: map[string]Room{}, Items: map[string]Item{}, NPCs: map[string]NPC{}}
	for _, r := range in.GetRooms() {
		if _, dup := out.Rooms[r.GetId()]; dup {
			return out, fmt.Errorf("%s: duplicate room %s", file, r.GetId())
		}
		room := Room{Name: text(r.GetName()), Description: text(r.GetDescription()), Exits: map[string]Exit{}}
		for _, e := range r.GetExits() {
			if _, dup := room.Exits[e.GetDirection()]; dup {
				return out, fmt.Errorf("%s: room %s has two %s exits", file, r.GetId(), e.GetDirection())
			}
			room.Exits[e.GetDirection()] = Exit{To: e.GetTo(), Sound: e.GetSound(), Requires: e.GetRequires()}
		}
		for _, a := range r.GetAdditions() {
			room.Additions = append(room.Additions, Addition{When: a.GetWhen(), Text: text(a.GetText())})
		}
		out.Rooms[r.GetId()] = room
	}
	for _, it := range in.GetItems() {
		if _, dup := out.Items[it.GetId()]; dup {
			return out, fmt.Errorf("%s: duplicate item %s", file, it.GetId())
		}
		item := Item{Name: text(it.GetName()), Room: it.GetRoom(), Description: text(it.GetDescription()), Takeable: it.GetTakeable()}
		for _, a := range it.GetActions() {
			verb := map[worldpb.Verb]string{worldpb.Verb_VERB_OPEN: "open", worldpb.Verb_VERB_USE: "use"}[a.GetVerb()]
			if verb == "" {
				return out, fmt.Errorf("%s: item %s has an action without a verb", file, it.GetId())
			}
			if item.Actions == nil {
				item.Actions = map[string]Action{}
			}
			if _, dup := item.Actions[verb]; dup {
				return out, fmt.Errorf("%s: item %s has two %s actions", file, it.GetId(), verb)
			}
			action := Action{Result: text(a.GetResult()), Observation: text(a.GetObservation()), Flag: a.GetFlag(), Repeat: text(a.GetRepeat())}
			if e := a.GetEffect(); e != nil {
				action.Effect = &Effect{Room: e.GetRoom(), Text: text(e.GetText())}
			}
			item.Actions[verb] = action
		}
		out.Items[it.GetId()] = item
	}
	for _, n := range in.GetNpcs() {
		if _, dup := out.NPCs[n.GetId()]; dup {
			return out, fmt.Errorf("%s: duplicate npc %s", file, n.GetId())
		}
		out.NPCs[n.GetId()] = NPC{Name: text(n.GetName()), Room: n.GetRoom(), Dialogue: n.GetDialogue()}
	}
	return out, nil
}

func (w *World) validate(flags map[string]bool) error {
	if strings.TrimSpace(w.Name) == "" || len(w.Arrival) == 0 || w.Rooms[w.Entry].Name == "" || w.Entry == "car" || w.Clock.Room == "car" || w.Rooms[w.Clock.Room].Name == "" || w.Clock.Near == "" || w.Clock.Far == "" {
		return fmt.Errorf("invalid world name, arrival, entry, or clock")
	}
	for _, line := range w.Arrival {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty arrival line")
		}
	}
	for id, item := range w.Items {
		if !identifier.MatchString(id) || item.Name == "" || item.Description == "" || w.Rooms[item.Room].Name == "" {
			return fmt.Errorf("invalid item %s", id)
		}
		for verb, a := range item.Actions {
			if (verb != "open" && verb != "use") || a.Result == "" || a.Observation == "" {
				return fmt.Errorf("invalid action %s/%s", id, verb)
			}
			if a.Flag != "" {
				if !identifier.MatchString(a.Flag) || a.Repeat == "" {
					return fmt.Errorf("flagged action needs a valid flag and repeat text")
				}
				flags[a.Flag] = true
			}
			if a.Effect != nil && (a.Flag == "" || w.Rooms[a.Effect.Room].Name == "" || a.Effect.Text == "") {
				return fmt.Errorf("invalid effect on %s", id)
			}
		}
	}
	for id, room := range w.Rooms {
		if !identifier.MatchString(id) || room.Name == "" || room.Description == "" {
			return fmt.Errorf("invalid room %s", id)
		}
		for dir, e := range room.Exits {
			if !identifier.MatchString(dir) || w.Rooms[e.To].Name == "" {
				return fmt.Errorf("unknown exit target or invalid direction: %s/%s", id, dir)
			}
			if id == "car" || e.To == "car" {
				return fmt.Errorf("car travel is controlled by start")
			}
			if e.Requires != "" && !flags[e.Requires] {
				return fmt.Errorf("unknown flag %s", e.Requires)
			}
		}
		for _, a := range room.Additions {
			if !flags[a.When] || a.Text == "" {
				return fmt.Errorf("invalid room addition %s", id)
			}
		}
	}
	for id, npc := range w.NPCs {
		if !identifier.MatchString(id) || w.Rooms[npc.Room].Name == "" || strings.TrimSpace(npc.Name) == "" {
			return fmt.Errorf("invalid npc %s", id)
		}
		if !filepath.IsLocal(npc.Dialogue) {
			return fmt.Errorf("npc %s: dialogue must be a relative file within the world: %q", id, npc.Dialogue)
		}
	}
	return nil
}
